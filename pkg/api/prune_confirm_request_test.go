package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

const waitingShopJSON = `{"metadata":{"name":"shop","namespace":"team-a"},"spec":{},"status":{
	"resources":[
		{"kind":"ConfigMap","namespace":"demo","name":"orphan-config","requiresPruning":true,"requiresDeletionConfirmation":true},
		{"kind":"Service","namespace":"demo","name":"old-api","requiresPruning":true}],
	"sync":{"status":"OutOfSync","revision":"a1b2c3d"},
	"operationState":{"phase":"Running","startedAt":"2026-12-22T09:00:00Z","message":"waiting for pruning confirmation of /ConfigMap/orphan-config",
		"operation":{"sync":{"prune":true},"initiatedBy":{"username":"alice"}},"syncResult":{"revision":"a1b2c3d"}}}}`

type pruneConfirmServer struct {
	mu          sync.Mutex
	app         string
	patchStatus int
	patchBody   string
	requests    []string
	patches     []string
}

func startPruneConfirmServer(t *testing.T) (*pruneConfirmServer, *ApplicationService) {
	t.Helper()
	s := &pruneConfirmServer{app: waitingShopJSON, patchStatus: http.StatusOK, patchBody: "{}"}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	return s, NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "t"})
}

func (s *pruneConfirmServer) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	if r.Method == http.MethodPatch {
		body, _ := io.ReadAll(r.Body)
		s.patches = append(s.patches, string(body))
		w.WriteHeader(s.patchStatus)
		_, _ = io.WriteString(w, s.patchBody)
		return
	}
	_, _ = io.WriteString(w, s.app)
}

func shopIn(namespace string) model.AppActionTarget {
	target := model.AppActionTarget{AppName: "shop"}
	if namespace != "" {
		target.AppNamespace = &namespace
	}
	return target
}

func reviewedShop(t *testing.T, service *ApplicationService, namespace string) model.PruneApproval {
	t.Helper()
	review, err := service.ReviewPrune(context.Background(), shopIn(namespace))
	if err != nil {
		t.Fatal(err)
	}
	return model.PruneApproval{Target: shopIn(namespace), Review: review}
}

func (s *pruneConfirmServer) requirePatches(t *testing.T, want int) {
	t.Helper()
	if len(s.patches) != want {
		t.Fatalf("%d PATCH requests, want %d: %q", len(s.patches), want, s.requests)
	}
}

func TestReviewPrune_ReadsTheAppInItsNamespace(t *testing.T) {
	server, service := startPruneConfirmServer(t)

	review := reviewedShop(t, service, "team-a").Review

	if want := []string{"GET /api/v1/applications/shop?appNamespace=team-a"}; !slices.Equal(server.requests, want) {
		t.Errorf("requests = %q, want %q", server.requests, want)
	}
	if review.InitiatedBy != "alice" || !review.SyncStartedAt.Equal(pruneConfirmationSyncStart) || len(review.Resources) != 2 {
		t.Errorf("review = %+v", review)
	}
}

func TestConfirmPrune_ApprovesWithTheStartOfTheReviewedSync(t *testing.T) {
	for namespace, wantNamespace := range map[string]any{"team-a": "team-a", "": nil} {
		t.Run(fmt.Sprintf("namespace %q", namespace), func(t *testing.T) {
			server, service := startPruneConfirmServer(t)
			server.app = strings.Replace(waitingShopJSON, "2026-12-22T09:00:00Z", "2026-12-22T11:00:00+02:00", 1)

			outcome, err := service.ConfirmPrune(context.Background(), reviewedShop(t, service, namespace))

			if err != nil || outcome != model.PruneConfirmed {
				t.Fatalf("outcome = %q, err = %v, want confirmed", outcome, err)
			}
			server.requirePatches(t, 1)
			if got := server.requests[len(server.requests)-1]; got != "PATCH /api/v1/applications/shop" {
				t.Errorf("last request = %q", got)
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(server.patches[0]), &body); err != nil {
				t.Fatal(err)
			}
			if body["name"] != "shop" || body["patchType"] != "merge" || body["appNamespace"] != wantNamespace {
				t.Errorf("body = %v, want app namespace %v", body, wantNamespace)
			}
			if want := `{"metadata":{"annotations":{"argocd.argoproj.io/deletion-approved":"2026-12-22T09:00:00Z"}}}`; body["patch"] != want {
				t.Errorf("patch\n got %v\nwant %s", body["patch"], want)
			}
		})
	}
}

func TestConfirmPrune_SendsNothingWhenTheReviewNoLongerHolds(t *testing.T) {
	replaceAll := func(old, new string) func(string) string {
		return func(app string) string { return strings.Replace(app, old, new, 1) }
	}
	cases := []struct {
		name string
		edit func(app string) string
	}{
		{"new sync", replaceAll("2026-12-22T09:00:00Z", "2026-12-22T09:00:01Z")},
		{"sync ended", replaceAll(`"Running"`, `"Failed"`)},
		{"sync being terminated", replaceAll(`"Running"`, `"Terminating"`)},
		{"sync went on to another wait", replaceAll("pruning confirmation of", "healthy state of")},
		{"one more resource", replaceAll(`"resources":[`, `"resources":[{"kind":"Secret","namespace":"demo","name":"new","requiresPruning":true},`)},
		{"one resource less", replaceAll(`"old-api","requiresPruning":true`, `"old-api"`)},
		{"same name in another namespace", replaceAll(`"demo","name":"old-api"`, `"prod","name":"old-api"`)},
		{"same name in another group", replaceAll(`{"kind":"Service"`, `{"group":"serving.knative.dev","kind":"Service"`)},
		{"retry at a new revision with the same list", func(app string) string { return strings.ReplaceAll(app, "a1b2c3d", "ccccccc") }},
		{"comparison moved to another revision", replaceAll(`"OutOfSync","revision":"a1b2c3d"`, `"OutOfSync","revision":"fffffff"`)},
		{"new sync that is already approved", func(app string) string {
			app = strings.Replace(app, "2026-12-22T09:00:00Z", "2026-12-22T09:00:01Z", 1)
			return strings.Replace(app, `"namespace":"team-a"}`, `"namespace":"team-a","annotations":{"argocd.argoproj.io/deletion-approved":"2026-12-22T10:00:00Z"}}`, 1)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, service := startPruneConfirmServer(t)
			approval := reviewedShop(t, service, "team-a")
			if server.app = tc.edit(waitingShopJSON); server.app == waitingShopJSON {
				t.Fatal("the case changes nothing")
			}

			outcome, err := service.ConfirmPrune(context.Background(), approval)

			if err != nil || outcome != model.PruneSyncChanged {
				t.Errorf("outcome = %q, err = %v, want a changed sync", outcome, err)
			}
			server.requirePatches(t, 0)
		})
	}
}

func TestConfirmPrune_WithoutAListAChangedMessageOrRevisionSendsNothing(t *testing.T) {
	unlisted := strings.Replace(waitingShopJSON, `"OutOfSync","revision":"a1b2c3d"`, `"OutOfSync","revision":"fffffff"`, 1)
	cases := []struct {
		name, app   string
		want        model.PruneOutcome
		wantPatches int
	}{
		{"same message", unlisted, model.PruneConfirmed, 1},
		{"more resources in the message", strings.Replace(unlisted, "/orphan-config\"", "/orphan-config and 5 more resources\"", 1), model.PruneSyncChanged, 0},
		{"the list became available", waitingShopJSON, model.PruneSyncChanged, 0},
		{"retry at a new revision", strings.Replace(unlisted, `"syncResult":{"revision":"a1b2c3d"}`, `"syncResult":{"revision":"ccccccc"}`, 1), model.PruneSyncChanged, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, service := startPruneConfirmServer(t)
			server.app = unlisted
			approval := reviewedShop(t, service, "team-a")
			if approval.Review.Resources != nil {
				t.Fatal("want a review without a list")
			}
			server.app = tc.app

			outcome, err := service.ConfirmPrune(context.Background(), approval)

			if err != nil || outcome != tc.want {
				t.Errorf("outcome = %q, err = %v, want %q", outcome, err, tc.want)
			}
			server.requirePatches(t, tc.wantPatches)
		})
	}
}

func TestConfirmPrune_TheOrderOfTheResourcesDoesNotMatter(t *testing.T) {
	server, service := startPruneConfirmServer(t)
	approval := reviewedShop(t, service, "team-a")
	slices.Reverse(approval.Review.Resources)

	outcome, err := service.ConfirmPrune(context.Background(), approval)

	if err != nil || outcome != model.PruneConfirmed {
		t.Errorf("outcome = %q, err = %v, want confirmed", outcome, err)
	}
	server.requirePatches(t, 1)
}

func TestConfirmPrune_AnApprovalThatCoversTheReviewedSyncIsASuccessWithoutAWrite(t *testing.T) {
	for _, phase := range []string{"Running", "Succeeded"} {
		t.Run(phase, func(t *testing.T) {
			server, service := startPruneConfirmServer(t)
			approval := reviewedShop(t, service, "team-a")
			server.app = strings.Replace(waitingShopJSON, `"namespace":"team-a"}`, `"namespace":"team-a","annotations":{"argocd.argoproj.io/deletion-approved":"2026-12-22T09:00:00Z"}}`, 1)
			server.app = strings.Replace(server.app, `"Running"`, `"`+phase+`"`, 1)

			outcome, err := service.ConfirmPrune(context.Background(), approval)

			if err != nil || outcome != model.PruneConfirmed {
				t.Errorf("outcome = %q, err = %v, want confirmed", outcome, err)
			}
			server.requirePatches(t, 0)
		})
	}
}

func TestConfirmPrune_RefusesASyncWithoutAStartTime(t *testing.T) {
	server, service := startPruneConfirmServer(t)
	server.app = strings.Replace(waitingShopJSON, `"startedAt":"2026-12-22T09:00:00Z",`, "", 1)
	approval := reviewedShop(t, service, "team-a")
	if !approval.Review.SyncStartedAt.IsZero() {
		t.Fatal("want a review without a start time")
	}

	outcome, err := service.ConfirmPrune(context.Background(), approval)

	if err == nil || outcome == model.PruneConfirmed {
		t.Errorf("outcome = %q, err = %v, want a refusal", outcome, err)
	}
	server.requirePatches(t, 0)
}

func TestConfirmPrune_ARefusedWriteKeepsTheReasonOfArgoCD(t *testing.T) {
	server, service := startPruneConfirmServer(t)
	approval := reviewedShop(t, service, "team-a")
	server.patchStatus, server.patchBody = http.StatusForbidden, `{"error":"permission denied","code":7,"message":"permission denied: applications, update, default/shop"}`

	outcome, err := service.ConfirmPrune(context.Background(), approval)

	var write *PruneApprovalWriteError
	var argo *apperrors.ArgonautError
	if outcome == model.PruneConfirmed || !errors.As(err, &write) || !errors.As(err, &argo) {
		t.Fatalf("outcome = %q, err = %v, want a failed write with the error of Argo CD", outcome, err)
	}
	if !argo.IsCategory(apperrors.ErrorPermission) || argo.Message != "permission denied: applications, update, default/shop" {
		t.Errorf("error = %+v", argo)
	}
	server.requirePatches(t, 1)
}

func TestConfirmPrune_AFailedReadIsNoFailedWrite(t *testing.T) {
	server, service := startPruneConfirmServer(t)
	approval := reviewedShop(t, service, "team-a")
	server.app = "not json"

	_, err := service.ConfirmPrune(context.Background(), approval)

	var write *PruneApprovalWriteError
	if err == nil || errors.As(err, &write) {
		t.Errorf("err = %v, want an error of the read", err)
	}
	server.requirePatches(t, 0)
}
