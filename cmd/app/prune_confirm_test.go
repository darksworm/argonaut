package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

const pruneConfirmResources = `"resources":[
	{"kind":"Service","namespace":"demo","name":"old-api","requiresPruning":true},
	{"kind":"ConfigMap","namespace":"demo","name":"orphan-config","requiresPruning":true,"requiresDeletionConfirmation":true},
	{"kind":"Deployment","namespace":"demo","name":"web"},
	{"kind":"Namespace","name":"legacy","requiresPruning":true,"requiresDeletionConfirmation":true}],`

func pruneConfirmWaitingApp(name, namespace string) string {
	app := fakeRunningApp(name, namespace, pruneWaitMessage)
	app = strings.Replace(app, `"status":{"sync":{"status":"OutOfSync"}`, `"status":{`+pruneConfirmResources+`"sync":{"status":"OutOfSync","revision":"a1b2c3d"}`, 1)
	return strings.Replace(app, `"operation":{`, `"syncResult":{"revision":"a1b2c3d"},"operation":{"initiatedBy":{"username":"alice"},`, 1)
}

func pruneConfirmApps() []string {
	apps := pruneWaitApps()
	return []string{apps[0], pruneConfirmWaitingApp("legacy-jobs", "argocd"), pruneConfirmWaitingApp("shop", "argocd"), apps[3]}
}

func pruneConfirmModelWith(t *testing.T, apps ...string) (*Model, *fakeArgoCDApps) {
	t.Helper()
	m, reads, server := pruneWaitListedModel(t, [2]int{100, 30}, apps...)
	pruneWaitDeliver(m, reads)
	m.now = func() time.Time { return time.Date(2026, 12, 22, 9, 3, 0, 0, time.UTC) }
	server.forgetRequests()
	return m, server
}

func (f *fakeArgoCDApps) forgetRequests() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

func pruneConfirmShopUnderTheCursor(t *testing.T) (*Model, *fakeArgoCDApps) {
	t.Helper()
	m, server := pruneConfirmModelWith(t, pruneConfirmApps()...)
	m.state.Navigation.SelectedIdx = pruneWaitShopRow
	return m, server
}

func pruneConfirmPress(m *Model, keys ...string) tea.Cmd {
	var last tea.Cmd
	for _, key := range keys {
		m.state.Navigation.LastEscPressed = 0
		_, last = m.Update(charKey(key))
	}
	return last
}

func pruneConfirmDeliver(t *testing.T, m *Model, cmd tea.Cmd) tea.Cmd {
	t.Helper()
	if cmd == nil {
		t.Fatal("no request was sent")
	}
	_, next := m.Update(charRunWithTimeout(t, cmd))
	return next
}

func pruneConfirmReady(t *testing.T) (*Model, *fakeArgoCDApps) {
	t.Helper()
	m, server := pruneConfirmShopUnderTheCursor(t)
	pruneConfirmDeliver(t, m, pruneConfirmPress(m, "c"))
	pruneConfirmRequireStep(t, m, model.PruneDialogReady)
	return m, server
}

func pruneConfirmRequireStep(t *testing.T, m *Model, want model.PruneDialogStep) *model.PruneConfirmState {
	t.Helper()
	st := m.state.Modals.PruneConfirm
	if st == nil || m.state.Mode != model.ModeConfirmPrune {
		t.Fatalf("no prune dialog, mode %q, want the step %q", m.state.Mode, want)
	}
	if st.Step != want {
		t.Fatalf("step = %q, want %q (failure %+v)", st.Step, want, st.Failure)
	}
	return st
}

func pruneConfirmRequireClosed(t *testing.T, m *Model) {
	t.Helper()
	if m.state.Modals.PruneConfirm != nil || m.state.Mode != model.ModeNormal {
		t.Errorf("mode %q, dialog %+v, want it closed", m.state.Mode, m.state.Modals.PruneConfirm)
	}
}

func pruneConfirmRequirePatches(t *testing.T, server *fakeArgoCDApps, want int) []string {
	t.Helper()
	got := server.patches()
	if len(got) != want {
		t.Fatalf("%d PATCH requests, want %d: %q", len(got), want, got)
	}
	return got
}

func pruneConfirmOpenPane(m *Model, app string, details *model.SyncStatusDetails) {
	m.state.Navigation.View = model.ViewTree
	m.Update(model.ResourceTreeLoadedMsg{AppName: app, AppNamespace: "argocd", Health: "Healthy", Sync: "OutOfSync", TreeJSON: []byte(pruneWaitTree)})
	if details != nil {
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: app, AppNamespace: "argocd"}, Details: details}
	}
}

func TestPruneConfirm_CDoesNothingForAnAppThatDoesNotWait(t *testing.T) {
	places := map[string]func(m *Model){
		"list, finished sync":            func(m *Model) { m.state.Navigation.SelectedIdx = 0 },
		"list, sync waits for health":    func(m *Model) { m.state.Navigation.SelectedIdx = 3 },
		"list, cursor behind the rows":   func(m *Model) { m.state.Navigation.SelectedIdx = 9 },
		"clusters view":                  func(m *Model) { m.state.Navigation.View = model.ViewClusters },
		"tree, sync waits for health":    func(m *Model) { pruneConfirmOpenPane(m, "web", nil) },
		"pane says the wait has ended":   func(m *Model) { pruneConfirmOpenPane(m, "shop", &model.SyncStatusDetails{Phase: "Succeeded"}) },
		"tree of an app not in the list": func(m *Model) { pruneConfirmOpenPane(m, "unknown", nil) },
	}
	for name, goTo := range places {
		t.Run(name, func(t *testing.T) {
			m, server := pruneConfirmModelWith(t, pruneConfirmApps()...)
			goTo(m)

			cmd := pruneConfirmPress(m, "c")

			pruneConfirmRequireClosed(t, m)
			if cmd != nil || len(server.seen()) != 0 {
				t.Errorf("command set %t, requests %q, want none", cmd != nil, server.seen())
			}
		})
	}
}

func TestPruneConfirm_COpensTheDialogForTheWaitingAppAndReadsItAgain(t *testing.T) {
	places := map[string]func(m *Model){
		"list": func(m *Model) {},
		"list with 3 other apps checked": func(m *Model) {
			for _, i := range []int{0, 1, 3} {
				m.state.Selections.SelectedApps[m.state.Apps[i].CheckKey()] = true
			}
		},
		"tree": func(m *Model) { pruneConfirmOpenPane(m, "shop", nil) },
		"pane": func(m *Model) { pruneConfirmOpenPane(m, "shop", pruneWaitPaneDetails()) },
		"pane, no list mark yet": func(m *Model) {
			pruneConfirmOpenPane(m, "shop", pruneWaitPaneDetails())
			m.state.Apps[pruneWaitShopRow].SyncOp = nil
		},
	}
	for name, goTo := range places {
		t.Run(name, func(t *testing.T) {
			m, server := pruneConfirmShopUnderTheCursor(t)
			goTo(m)

			cmd := pruneConfirmPress(m, "c")

			st := pruneConfirmRequireStep(t, m, model.PruneDialogLoading)
			if st.Target.AppName != "shop" || appNamespaceOrEmpty(st.Target.AppNamespace) != "argocd" {
				t.Errorf("target = %+v, want argocd/shop", st.Target)
			}
			pruneConfirmDeliver(t, m, cmd)
			if want := []string{"GET /api/v1/applications/shop?appNamespace=argocd"}; !slices.Equal(server.seen(), want) {
				t.Errorf("requests = %q, want %q", server.seen(), want)
			}
			if st = pruneConfirmRequireStep(t, m, model.PruneDialogReady); len(st.Review.Resources) != 3 || st.DeleteFocused {
				t.Errorf("dialog = %+v, want 3 resources and the focus on Cancel", st)
			}
		})
	}
}

func TestPruneConfirm_KeysTypedWhileLoadingAreDropped(t *testing.T) {
	m, server := pruneConfirmShopUnderTheCursor(t)
	read := pruneConfirmPress(m, "c")

	for _, key := range []string{"enter", "h", "left", "tab", "y", "c", "j", "enter"} {
		if cmd := pruneConfirmPress(m, key); cmd != nil {
			t.Errorf("%s returned a command while the dialog loads", key)
		}
	}

	pruneConfirmDeliver(t, m, read)
	if st := pruneConfirmRequireStep(t, m, model.PruneDialogReady); st.DeleteFocused || st.Scroll != 0 {
		t.Errorf("dialog = %+v, want the focus on Cancel and no scroll", st)
	}
	pruneConfirmRequirePatches(t, server, 0)
}

func TestPruneConfirm_KeysThatCloseTheDialogSendNothing(t *testing.T) {
	for _, keys := range [][]string{{"enter"}, {"esc"}, {"q"}, {"h", "l", "enter"}, {"left", "right", "enter"}, {"tab", "tab", "enter"}, {"h", "esc"}, {"h", "q"}} {
		t.Run(strings.Join(keys, " "), func(t *testing.T) {
			m, server := pruneConfirmReady(t)

			if cmd := pruneConfirmPress(m, keys...); cmd != nil {
				t.Error("the last key returned a command")
			}

			pruneConfirmRequireClosed(t, m)
			pruneConfirmRequirePatches(t, server, 0)
		})
	}
}

func TestPruneConfirm_EscClosesTheLoadingDialog(t *testing.T) {
	for _, key := range []string{"esc", "q"} {
		m, _ := pruneConfirmShopUnderTheCursor(t)
		pruneConfirmPress(m, "c", key)
		pruneConfirmRequireClosed(t, m)
	}
}

func TestPruneConfirm_YDoesNothing(t *testing.T) {
	for _, before := range [][]string{nil, {"h"}} {
		m, server := pruneConfirmReady(t)
		pruneConfirmPress(m, before...)

		for _, key := range []string{"y", "Y", "c", "space", "d"} {
			if cmd := pruneConfirmPress(m, key); cmd != nil {
				t.Errorf("%s returned a command", key)
			}
		}

		if st := pruneConfirmRequireStep(t, m, model.PruneDialogReady); st.DeleteFocused != (before != nil) {
			t.Errorf("focus on delete = %t after %q", st.DeleteFocused, before)
		}
		pruneConfirmRequirePatches(t, server, 0)
	}
}

func TestPruneConfirm_CtrlCQuitsAndSendsNothing(t *testing.T) {
	m, server := pruneConfirmReady(t)
	cmd := pruneConfirmPress(m, "h", "ctrl+c")
	if _, quits := charRunWithTimeout(t, cmd).(model.QuitMsg); !quits {
		t.Error("ctrl+c does not quit")
	}
	pruneConfirmRequirePatches(t, server, 0)
}

func TestPruneConfirm_DeleteThenEnterApprovesTheReviewedSyncOnce(t *testing.T) {
	for _, key := range []string{"h", "left", "tab"} {
		t.Run(key, func(t *testing.T) {
			m, server := pruneConfirmReady(t)

			confirm := pruneConfirmPress(m, key, "enter")
			pruneConfirmRequireStep(t, m, model.PruneDialogConfirming)
			for _, again := range []string{"enter", "h", "enter", "y", "tab", "enter"} {
				if cmd := pruneConfirmPress(m, again); cmd != nil {
					t.Errorf("%s returned a command while the request is in flight", again)
				}
			}
			pruneConfirmDeliver(t, m, confirm)

			pruneConfirmRequireClosed(t, m)
			patch := pruneConfirmRequirePatches(t, server, 1)[0]
			var body map[string]string
			if err := json.Unmarshal([]byte(patch), &body); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"name": "shop", "appNamespace": "argocd", "patchType": "merge",
				"patch": `{"metadata":{"annotations":{"argocd.argoproj.io/deletion-approved":"2026-12-22T09:00:00Z"}}}`}
			if fmt.Sprint(body) != fmt.Sprint(want) {
				t.Errorf("body\n got %v\nwant %v", body, want)
			}
			if got := m.state.UI.FooterNotice; got != "Prune confirmed for argocd/shop" {
				t.Errorf("status line = %q", got)
			}
			if got := m.statusService.GetCurrentStatus(); got != "Prune confirmed for argocd/shop" {
				t.Errorf("status = %q", got)
			}
		})
	}
}

func TestPruneConfirm_AppsWithTheSameNameAreReadAndApprovedInTheirOwnNamespace(t *testing.T) {
	for row, namespace := range []string{"team-a", "team-b"} {
		for _, view := range []model.View{model.ViewApps, model.ViewTree} {
			t.Run(fmt.Sprintf("%s in %s", namespace, view), func(t *testing.T) {
				m, server := pruneConfirmModelWith(t, pruneConfirmWaitingApp("payments", "team-a"), pruneConfirmWaitingApp("payments", "team-b"))
				m.state.Navigation.SelectedIdx = row
				if view == model.ViewTree {
					m.state.UI.TreeApp = &model.TreeAppInfo{Name: "payments", AppNamespace: &namespace}
					m.state.Navigation.View = model.ViewTree
					m.Update(model.ResourceTreeLoadedMsg{AppName: "payments", AppNamespace: namespace, TreeJSON: []byte(pruneWaitTree)})
				}

				pruneConfirmDeliver(t, m, pruneConfirmPress(m, "c"))
				pruneConfirmDeliver(t, m, pruneConfirmPress(m, "h", "enter"))

				read := "GET /api/v1/applications/payments?appNamespace=" + namespace
				if want := []string{read, read, "PATCH /api/v1/applications/payments"}; !slices.Equal(server.seen(), want) {
					t.Errorf("requests\n got %q\nwant %q", server.seen(), want)
				}
				if patch := pruneConfirmRequirePatches(t, server, 1)[0]; !strings.Contains(patch, `"appNamespace":"`+namespace+`"`) {
					t.Errorf("patch %s does not name %s", patch, namespace)
				}
				if want := "Prune confirmed for " + namespace + "/payments"; m.state.UI.FooterNotice != want {
					t.Errorf("status line = %q, want %q", m.state.UI.FooterNotice, want)
				}
			})
		}
	}
}

func TestPruneConfirm_OnlyTheSameNameAppThatWaitsOpensTheDialog(t *testing.T) {
	waits, runs := pruneConfirmWaitingApp("payments", "team-a"), fakeRunningApp("payments", "team-b", "waiting for healthy state of apps/Deployment/web")
	for name, apps := range map[string][]string{"waiting app first": {waits, runs}, "waiting app last": {runs, waits}} {
		t.Run(name, func(t *testing.T) {
			for row, app := range apps {
				m, _ := pruneConfirmModelWith(t, apps...)
				m.state.Navigation.SelectedIdx = slices.IndexFunc(m.state.Apps, func(a model.App) bool {
					return strings.Contains(app, *a.AppNamespace)
				})

				pruneConfirmPress(m, "c")

				if opened := m.state.Modals.PruneConfirm != nil; opened != (app == waits) {
					t.Errorf("row %d: dialog open = %t", row, opened)
				}
			}
		})
	}
}

func TestPruneConfirm_InTheListTheKeyMeansTheCursorNotALeftoverPane(t *testing.T) {
	m, _ := pruneConfirmShopUnderTheCursor(t)
	m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "legacy-jobs", AppNamespace: "argocd"}, Details: pruneWaitPaneDetails()}

	pruneConfirmPress(m, "c")

	if st := pruneConfirmRequireStep(t, m, model.PruneDialogLoading); st.Target.AppName != "shop" {
		t.Errorf("target = %+v, want the app under the cursor", st.Target)
	}
}

func pruneConfirmEditShop(server *fakeArgoCDApps, edit func(metadata, opState map[string]any)) {
	shop := server.find("shop", "argocd")
	edit(shop["metadata"].(map[string]any), shop["status"].(map[string]any)["operationState"].(map[string]any))
}

func pruneConfirmApprove(metadata, _ map[string]any) {
	metadata["annotations"] = map[string]any{"argocd.argoproj.io/deletion-approved": "2026-12-22T09:00:00Z"}
}

func pruneConfirmEnd(_, opState map[string]any) { opState["phase"] = "Succeeded" }

func TestPruneConfirm_AWaitThatIsOverOnOpenClosesTheDialogAndSaysWhy(t *testing.T) {
	cases := map[string]struct {
		edit func(metadata, opState map[string]any)
		want string
	}{
		"approved": {pruneConfirmApprove, "Prune already confirmed for argocd/shop"},
		"ended":    {pruneConfirmEnd, "argocd/shop no longer waits on prune confirmation"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, server := pruneConfirmShopUnderTheCursor(t)
			pruneConfirmEditShop(server, tc.edit)

			pruneConfirmDeliver(t, m, pruneConfirmPress(m, "c"))

			pruneConfirmRequireClosed(t, m)
			if m.state.UI.FooterNotice != tc.want {
				t.Errorf("status line = %q, want %q", m.state.UI.FooterNotice, tc.want)
			}
			pruneConfirmRequirePatches(t, server, 0)
		})
	}
}

func TestPruneConfirm_AChangedSyncSendsNothingAndTheDialogSaysWhy(t *testing.T) {
	m, server := pruneConfirmReady(t)
	pruneConfirmEditShop(server, func(_, opState map[string]any) { opState["startedAt"] = "2026-12-22T09:02:00Z" })

	pruneConfirmDeliver(t, m, pruneConfirmPress(m, "h", "enter"))

	st := pruneConfirmRequireStep(t, m, model.PruneDialogStopped)
	if !strings.Contains(st.Failure.Reason, "The sync changed while this dialog was open.") || !strings.Contains(st.Failure.Advice, "Nothing was confirmed.") {
		t.Errorf("failure = %+v", st.Failure)
	}
	for _, key := range []string{"h", "tab", "y"} {
		pruneConfirmPress(m, key)
	}
	if cmd := pruneConfirmPress(m, "enter"); cmd != nil {
		t.Error("enter on Close returned a command")
	}
	pruneConfirmRequireClosed(t, m)
	pruneConfirmRequirePatches(t, server, 0)
}

func TestPruneConfirm_ARefusedPatchStaysInTheDialogWithTheFocusOnCancel(t *testing.T) {
	m, server := pruneConfirmReady(t)
	server.patchFails = http.StatusForbidden

	if cmd := pruneConfirmDeliver(t, m, pruneConfirmPress(m, "h", "enter")); cmd != nil {
		t.Error("an error reloads nothing and shows no notice behind the dialog")
	}

	st := pruneConfirmRequireStep(t, m, model.PruneDialogReady)
	want := model.PruneFailure{Reason: "Not confirmed. Argo CD refused: permission denied.", Advice: `You need the right "applications, update".`}
	if st.Failure != want || st.DeleteFocused {
		t.Errorf("dialog = %+v, want %+v and the focus on Cancel", st, want)
	}
	server.patchFails = 0
	pruneConfirmDeliver(t, m, pruneConfirmPress(m, "h", "enter"))
	pruneConfirmRequireClosed(t, m)
	pruneConfirmRequirePatches(t, server, 2)
}

func TestPruneConfirm_AnErrorGoesAwayWhileTheNextRequestRuns(t *testing.T) {
	m, server := pruneConfirmReady(t)
	server.patchFails = http.StatusForbidden
	pruneConfirmDeliver(t, m, pruneConfirmPress(m, "h", "enter"))

	pruneConfirmPress(m, "h", "enter")

	if st := pruneConfirmRequireStep(t, m, model.PruneDialogConfirming); st.Failure != (model.PruneFailure{}) {
		t.Errorf("failure = %+v", st.Failure)
	}
}

func TestPruneConfirmFailure_SaysWhatHappenedToTheConfirmation(t *testing.T) {
	const maybeSaved = "The confirmation may have been saved. It is safe to try again."
	write := func(err error) error { return &api.PruneApprovalWriteError{Err: fmt.Errorf("failed: %w", err)} }
	cases := map[string]struct {
		err  error
		want model.PruneFailure
	}{
		"no right to update": {write(apperrors.New(apperrors.ErrorPermission, "FORBIDDEN", "permission denied")),
			model.PruneFailure{Reason: "Not confirmed. Argo CD refused: permission denied.", Advice: `You need the right "applications, update".`}},
		"other refusal": {write(apperrors.New(apperrors.ErrorAPI, "API_ERROR", "bad patch.")),
			model.PruneFailure{Reason: "Not confirmed. Argo CD refused: bad patch."}},
		"timeout of the write": {write(apperrors.TimeoutError("REQUEST_TIMEOUT", "Request timed out after 10s")),
			model.PruneFailure{Reason: "Request timed out after 10s.", Advice: maybeSaved}},
		"connection lost during the write": {write(apperrors.New(apperrors.ErrorNetwork, "HTTP_REQUEST_FAILED", "EOF")),
			model.PruneFailure{Reason: "EOF.", Advice: maybeSaved}},
		"gateway error": {write(apperrors.New(apperrors.ErrorAPI, "SERVER_ERROR", "ArgoCD server error")),
			model.PruneFailure{Reason: "ArgoCD server error.", Advice: maybeSaved}},
		"timeout of the read": {fmt.Errorf("failed: %w", apperrors.TimeoutError("REQUEST_TIMEOUT", "Request timed out after 10s")),
			model.PruneFailure{Reason: "Not confirmed: Request timed out after 10s."}},
		"no right to read": {fmt.Errorf("failed: %w", apperrors.New(apperrors.ErrorPermission, "FORBIDDEN", "permission denied")),
			model.PruneFailure{Reason: "Not confirmed: permission denied."}},
		"plain error": {errors.New("the sync has no start time"),
			model.PruneFailure{Reason: "Not confirmed: the sync has no start time."}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := pruneConfirmFailure(tc.err); got != tc.want {
				t.Errorf("failure\n got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestPruneConfirm_AFailedFirstReadOffersOnlyClose(t *testing.T) {
	cases := map[string]struct {
		breakIt func(m *Model, server *fakeArgoCDApps)
		want    string
	}{
		"read refused": {func(_ *Model, server *fakeArgoCDApps) { server.failReads = true }, "Argonaut could not read the app: permission denied."},
		"no server":    {func(m *Model, _ *fakeArgoCDApps) { m.state.Server = nil }, "Argonaut could not read the app: No server configured."},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, server := pruneConfirmShopUnderTheCursor(t)
			m.switchEpoch = 3
			tc.breakIt(m, server)

			pruneConfirmDeliver(t, m, pruneConfirmPress(m, "c"))

			want := model.PruneFailure{Reason: tc.want, Advice: "Nothing was confirmed."}
			if st := pruneConfirmRequireStep(t, m, model.PruneDialogStopped); st.Failure != want {
				t.Errorf("failure = %+v, want %+v", st.Failure, want)
			}
			if cmd := pruneConfirmPress(m, "h", "enter"); cmd != nil {
				t.Error("enter returned a command")
			}
			pruneConfirmRequireClosed(t, m)
			pruneConfirmRequirePatches(t, server, 0)
		})
	}
}

func TestPruneConfirm_LateReviewsChangeNothing(t *testing.T) {
	cases := map[string]func(m *Model) *Model{
		"after esc": func(m *Model) *Model { pruneConfirmPress(m, "esc"); return m },
		"after esc and a new dialog for the same app": func(m *Model) *Model {
			pruneConfirmPress(m, "esc", "c")
			return m
		},
		"after esc and a dialog for another app": func(m *Model) *Model {
			pruneConfirmPress(m, "esc")
			m.state.Navigation.SelectedIdx = 1
			pruneConfirmPress(m, "c")
			return m
		},
		"from the old context":        func(m *Model) *Model { m.switchEpoch++; return m },
		"while another mode is shown": func(m *Model) *Model { m.state.Mode = model.ModeError; return m },
	}
	for name, meanwhile := range cases {
		t.Run(name, func(t *testing.T) {
			m, _ := pruneConfirmShopUnderTheCursor(t)
			late := charRunWithTimeout(t, pruneConfirmPress(m, "c"))
			m = meanwhile(m)

			pruneConfirmRequireUnchangedBy(t, m, late)
		})
	}
}

func pruneConfirmRequireUnchangedBy(t *testing.T, m *Model, late tea.Msg) {
	t.Helper()
	before, status := charDump(m), m.statusService.GetCurrentStatus()
	_, cmd := m.Update(late)
	if cmd != nil {
		t.Error("the late reply returned a command")
	}
	if after := charDump(m); after != before {
		t.Errorf("the late reply changed the model:\n%s", charDiff(before, after))
	}
	if got := m.statusService.GetCurrentStatus(); got != status {
		t.Errorf("the late reply set the status %q", got)
	}
}

func TestPruneConfirm_AReviewOfTheSameNameInAnotherNamespaceChangesNothing(t *testing.T) {
	m, _ := pruneConfirmShopUnderTheCursor(t)
	msg := charRunWithTimeout(t, pruneConfirmPress(m, "c")).(model.PruneReviewedMsg)
	other := "team-b"
	msg.Target.AppNamespace = &other

	pruneConfirmRequireUnchangedBy(t, m, msg)
}

func TestPruneConfirm_AnAnswerFromTheOldContextChangesNothing(t *testing.T) {
	m, _ := pruneConfirmReady(t)
	late := charRunWithTimeout(t, pruneConfirmPress(m, "h", "enter"))
	m.switchEpoch++

	pruneConfirmRequireUnchangedBy(t, m, late)
}

func TestPruneConfirm_AnAnswerAfterEscReachesOnlyTheStatusLine(t *testing.T) {
	cases := map[string]struct {
		prepare func(server *fakeArgoCDApps)
		want    string
	}{
		"confirmed": {func(*fakeArgoCDApps) {}, "Prune confirmed for argocd/shop"},
		"refused":   {func(server *fakeArgoCDApps) { server.patchFails = http.StatusForbidden }, `argocd/shop: Not confirmed. Argo CD refused: permission denied. You need the right "applications, update".`},
		"sync changed": {func(server *fakeArgoCDApps) { pruneConfirmEditShop(server, pruneConfirmEnd) },
			"argocd/shop: The sync changed while this dialog was open. Nothing was confirmed. Check the app and press c again."},
	}
	for name, tc := range cases {
		for _, reopen := range []int{-1, 1, pruneWaitShopRow} {
			t.Run(fmt.Sprintf("%s, new dialog on row %d", name, reopen), func(t *testing.T) {
				m, server := pruneConfirmReady(t)
				tc.prepare(server)
				late := charRunWithTimeout(t, pruneConfirmPress(m, "h", "enter"))
				pruneConfirmPress(m, "esc")
				if reopen >= 0 {
					m.state.Navigation.SelectedIdx = reopen
					pruneConfirmDeliver(t, m, pruneConfirmPress(m, "c"))
					pruneConfirmPress(m, "h")
				}
				dialog := charDumpValue("dialog", m.state.Modals.PruneConfirm)
				mode := m.state.Mode

				m.Update(late)

				if m.state.UI.FooterNotice != tc.want {
					t.Errorf("status line = %q, want %q", m.state.UI.FooterNotice, tc.want)
				}
				if after := charDumpValue("dialog", m.state.Modals.PruneConfirm); after != dialog || m.state.Mode != mode {
					t.Errorf("the answer changed the dialog:\n%s", charDiff(dialog, after))
				}
			})
		}
	}
}

func TestPruneConfirm_SuccessReloadsThePaneOnlyWhenItShowsThisApp(t *testing.T) {
	for namespace, wantReload := range map[string]bool{"argocd": true, "team-b": false} {
		t.Run("pane on shop in "+namespace, func(t *testing.T) {
			m, server := pruneConfirmReady(t)
			answer := charRunWithTimeout(t, pruneConfirmPress(m, "h", "enter"))
			m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "shop", AppNamespace: namespace}, Notice: "no events"}
			server.forgetRequests()

			_, cmd := m.Update(answer)

			go pruneWaitRunTogether(cmd)
			want := "GET /api/v1/applications/shop?appNamespace=argocd"
			deadline := time.Now().Add(5 * time.Second)
			for wantReload && !slices.Contains(server.seen(), want) {
				if time.Now().After(deadline) {
					t.Fatalf("the pane was not reloaded, requests %q", server.seen())
				}
				time.Sleep(time.Millisecond)
			}
			if !wantReload {
				if batch, isBatch := charRunWithTimeoutOrNil(cmd).(tea.BatchMsg); isBatch {
					t.Errorf("%d commands, want only the timer of the status line", len(batch))
				}
			}
		})
	}
}

func charRunWithTimeoutOrNil(cmd tea.Cmd) tea.Msg {
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		return msg
	case <-time.After(50 * time.Millisecond):
		return nil
	}
}

func TestPruneConfirm_ScrollStaysInsideTheList(t *testing.T) {
	m, _ := pruneConfirmReady(t)
	m.state.Terminal.Cols, m.state.Terminal.Rows = 40, 18
	st := m.state.Modals.PruneConfirm
	st.Review.Resources = pruneConfirmLongNames(8)

	pruneConfirmPress(m, "k")
	if st.Scroll != 0 {
		t.Errorf("scroll = %d after k on the first line", st.Scroll)
	}
	for range 200 {
		pruneConfirmPress(m, "down")
	}
	end := st.Scroll
	pruneConfirmPress(m, "j")
	if end == 0 || st.Scroll != end {
		t.Errorf("scroll = %d then %d, want it to stop at the end", end, st.Scroll)
	}
	pruneConfirmPress(m, "up")
	if st.Scroll >= end {
		t.Errorf("scroll = %d after up from %d", st.Scroll, end)
	}
}

func TestPruneConfirm_AFailedReadBeforeThePatchDoesNotClaimAMissingUpdateRight(t *testing.T) {
	m, server := pruneConfirmReady(t)
	server.failReads = true

	pruneConfirmDeliver(t, m, pruneConfirmPress(m, "h", "enter"))

	if st := pruneConfirmRequireStep(t, m, model.PruneDialogReady); st.Failure.Advice != "" || st.Failure.Reason == "" {
		t.Errorf("failure = %+v", st.Failure)
	}
	pruneConfirmRequirePatches(t, server, 0)
}
