package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

// p3Server answers every request with one status and body, and records each
// request as it came over the wire: method, raw request URI and raw body.
type p3Server struct {
	srv    *httptest.Server
	mu     sync.Mutex
	wire   []string
	status int
	reply  string
}

func p3NewServer(t *testing.T, status int, reply string) *p3Server {
	t.Helper()
	s := &p3Server{status: status, reply: reply}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *p3Server) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.wire = append(s.wire, fmt.Sprintf("%s %s\n  body: %s", r.Method, r.RequestURI, body))
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(s.status)
	_, _ = w.Write([]byte(s.reply))
}

func (s *p3Server) service() *ApplicationService {
	return NewApplicationService(&model.Server{BaseURL: s.srv.URL, Token: "p3-token"})
}

// requests returns the recorded requests, or "(none)" when nothing was sent.
func (s *p3Server) requests() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.wire) == 0 {
		return "request: (none)\n"
	}
	var b strings.Builder
	for _, w := range s.wire {
		b.WriteString("request: " + w + "\n")
	}
	return b.String()
}

// p3Err renders an error with the server URL masked. The wording of an
// encoding/json error differs between Go versions, so only its type is kept.
// chain names the typed errors that errors.As still reaches through the wraps.
func p3Err(err error, serverURL string) string {
	if err == nil {
		return "error: <nil>\n"
	}
	text := strings.ReplaceAll(err.Error(), serverURL, "SERVER")
	var chain []string
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		text = strings.TrimSuffix(text, syn.Error()) + "<json.SyntaxError>"
	}
	var ute *json.UnmarshalTypeError
	if errors.As(err, &ute) {
		text = strings.TrimSuffix(text, ute.Error()) + "<json.UnmarshalTypeError>"
		chain = append(chain, "UnmarshalTypeError into "+ute.Type.String())
	}
	var ae *apperrors.ArgonautError
	if errors.As(err, &ae) {
		chain = append(chain, fmt.Sprintf("ArgonautError %s/%s", ae.Category, ae.Code))
	}
	return fmt.Sprintf("error: %q\n  chain: %s\n", text, strings.Join(chain, "; "))
}

func p3Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p3_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden %s: %v (create it with UPDATE_GOLDEN=1)", path, err)
	}
	if string(want) != got {
		t.Errorf("%s differs\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

func p3Ptr(s string) *string { return &s }

// p3Reply is the server answer of an operation case.
type p3Reply struct {
	status int
	body   string
}

var (
	p3OK          = p3Reply{http.StatusOK, "{}"}
	p3Forbidden   = p3Reply{http.StatusForbidden, `{"error":"permission denied","code":7,"message":"permission denied: applications, delete, default/guestbook"}`}
	p3NotFound    = p3Reply{http.StatusNotFound, `{"error":"not found","code":5,"message":"applications.argoproj.io \"guestbook\" not found"}`}
	p3Conflict    = p3Reply{http.StatusConflict, `{"error":"another operation is already in progress","code":9,"message":"another operation is already in progress"}`}
	p3ServerError = p3Reply{http.StatusBadRequest, "plain text failure"}
)

// p3OpCase is one call of an operation against a fresh server.
type p3OpCase struct {
	name  string
	reply p3Reply
	call  func(ctx context.Context, svc *ApplicationService) string
}

// p3RunOps runs each case against its own server and returns the transcript.
func p3RunOps(t *testing.T, cases []p3OpCase) string {
	t.Helper()
	var b strings.Builder
	for _, tc := range cases {
		srv := p3NewServer(t, tc.reply.status, tc.reply.body)
		out := tc.call(context.Background(), srv.service())
		b.WriteString("== " + tc.name + "\n")
		b.WriteString(srv.requests())
		b.WriteString(strings.ReplaceAll(out, srv.srv.URL, "SERVER"))
	}
	return b.String()
}

func p3Sync(name string, opts *SyncOptions) func(context.Context, *ApplicationService) string {
	return func(ctx context.Context, svc *ApplicationService) string {
		return p3Err(svc.SyncApplication(ctx, name, opts), svc.client.baseURL)
	}
}

var p3SyncCases = []p3OpCase{
	{"nil options", p3OK, p3Sync("guestbook", nil)},
	{"empty options", p3OK, p3Sync("guestbook", &SyncOptions{})},
	{"guestbook in argocd", p3OK, p3Sync("guestbook", &SyncOptions{AppNamespace: "argocd"})},
	{"guestbook in team-b", p3OK, p3Sync("guestbook", &SyncOptions{AppNamespace: "team-b"})},
	{"prune and dry run", p3OK, p3Sync("guestbook", &SyncOptions{Prune: true, DryRun: true})},
	{"prune only", p3OK, p3Sync("guestbook", &SyncOptions{Prune: true})},
	{"dry run only", p3OK, p3Sync("guestbook", &SyncOptions{DryRun: true})},
	{"force only", p3OK, p3Sync("guestbook", &SyncOptions{Force: true})},
	{"empty resources slice", p3OK, p3Sync("guestbook", &SyncOptions{Resources: []SyncResourceTarget{}})},
	{"every option", p3OK, p3Sync("guestbook", &SyncOptions{
		Prune: true, DryRun: true, Force: true, AppNamespace: "team b/x&y",
		Resources: []SyncResourceTarget{
			{Group: "apps", Kind: "Deployment", Name: "web", Namespace: "prod"},
			{Kind: "ConfigMap", Name: "cfg"},
		},
	})},
	{"name with path characters", p3OK, p3Sync("a/b c?d#e%f", &SyncOptions{AppNamespace: "ns?x=1"})},
	{"server conflict", p3Conflict, p3Sync("guestbook", &SyncOptions{AppNamespace: "team-b"})},
	{"server plain-text failure", p3ServerError, p3Sync("guestbook", nil)},
}

func TestChar_P3_SyncApplication(t *testing.T) {
	p3Golden(t, "sync", p3RunOps(t, p3SyncCases))
}

func p3DeleteApp(req DeleteRequest) func(context.Context, *ApplicationService) string {
	return func(ctx context.Context, svc *ApplicationService) string {
		return p3Err(svc.DeleteApplication(ctx, req), svc.client.baseURL)
	}
}

var p3DeleteAppCases = []p3OpCase{
	{"empty name with every other field", p3OK, p3DeleteApp(DeleteRequest{AppNamespace: p3Ptr("argocd"), Cascade: true, PropagationPolicy: "foreground"})},
	{"name only", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook"})},
	{"cascade", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook", Cascade: true})},
	{"propagation policy", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook", PropagationPolicy: "background"})},
	{"guestbook in argocd", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook", AppNamespace: p3Ptr("argocd"), Cascade: true})},
	{"guestbook in team-b", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook", AppNamespace: p3Ptr("team-b"), Cascade: true})},
	{"empty app namespace pointer", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook", AppNamespace: p3Ptr("")})},
	{"every field", p3OK, p3DeleteApp(DeleteRequest{AppName: "guestbook", AppNamespace: p3Ptr("team b&x"), Cascade: true, PropagationPolicy: "fore ground"})},
	{"name with path characters", p3OK, p3DeleteApp(DeleteRequest{AppName: "a/b c?d#e%f"})},
	{"server not found", p3NotFound, p3DeleteApp(DeleteRequest{AppName: "guestbook", Cascade: true})},
	{"server plain-text failure", p3ServerError, p3DeleteApp(DeleteRequest{AppName: "guestbook"})},
}

func TestChar_P3_DeleteApplication(t *testing.T) {
	p3Golden(t, "delete_app", p3RunOps(t, p3DeleteAppCases))
}

func p3DeleteRes(req DeleteResourceRequest) func(context.Context, *ApplicationService) string {
	return func(ctx context.Context, svc *ApplicationService) string {
		return p3Err(svc.DeleteResource(ctx, req), svc.client.baseURL)
	}
}

var p3DeleteResCases = []p3OpCase{
	{"nothing set", p3OK, p3DeleteRes(DeleteResourceRequest{})},
	{"no app name, no kind", p3OK, p3DeleteRes(DeleteResourceRequest{ResourceName: "web"})},
	{"no kind", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", ResourceName: "web"})},
	{"no resource name", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod"})},
	{"minimal", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0"})},
	{"namespace", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0", Namespace: "prod"})},
	{"version", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0", Version: "v1"})},
	{"group", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Deployment", ResourceName: "web", Group: "apps"})},
	{"orphan", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0", Orphan: true})},
	{"force", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0", Force: true})},
	{"guestbook in argocd", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", AppNamespace: p3Ptr("argocd"), Kind: "Pod", ResourceName: "web-0"})},
	{"guestbook in team-b", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", AppNamespace: p3Ptr("team-b"), Kind: "Pod", ResourceName: "web-0"})},
	{"empty app namespace pointer", p3OK, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", AppNamespace: p3Ptr(""), Kind: "Pod", ResourceName: "web-0"})},
	{"every field", p3OK, p3DeleteRes(DeleteResourceRequest{
		AppName: "a/b c", AppNamespace: p3Ptr("team b"), ResourceName: "web&x=1", Kind: "Deploy ment",
		Namespace: "prod ns", Version: "v1 beta", Group: "apps/x", Orphan: true, Force: true,
	})},
	{"server forbidden", p3Forbidden, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0"})},
	{"server plain-text failure", p3ServerError, p3DeleteRes(DeleteResourceRequest{AppName: "guestbook", Kind: "Pod", ResourceName: "web-0"})},
}

func TestChar_P3_DeleteResource(t *testing.T) {
	p3Golden(t, "delete_resource", p3RunOps(t, p3DeleteResCases))
}

func p3RunAction(req ResourceActionRequest) func(context.Context, *ApplicationService) string {
	return func(ctx context.Context, svc *ApplicationService) string {
		return p3Err(svc.RunResourceAction(ctx, req), svc.client.baseURL)
	}
}

var p3RunActionCases = []p3OpCase{
	{"nothing set", p3OK, p3RunAction(ResourceActionRequest{})},
	{"only app name", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook"})},
	{"no resource name", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", Kind: "Rollout", Action: "restart"})},
	{"no kind", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Action: "restart"})},
	{"no action", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout"})},
	{"minimal", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Action: "restart"})},
	{"namespace", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Action: "promote", Namespace: "prod"})},
	{"group", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Action: "abort", Group: "argoproj.io"})},
	{"version", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Action: "pause", Version: "v1alpha1"})},
	{"guestbook in argocd", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", AppNamespace: p3Ptr("argocd"), ResourceName: "web", Kind: "Rollout", Action: "restart"})},
	{"guestbook in team-b", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", AppNamespace: p3Ptr("team-b"), ResourceName: "web", Kind: "Rollout", Action: "restart"})},
	{"empty app namespace pointer", p3OK, p3RunAction(ResourceActionRequest{AppName: "guestbook", AppNamespace: p3Ptr(""), ResourceName: "web", Kind: "Rollout", Action: "restart"})},
	{"every field", p3OK, p3RunAction(ResourceActionRequest{
		AppName: "a/b c?d", AppNamespace: p3Ptr("team b"), ResourceName: "web<1>", Namespace: "prod",
		Kind: "Rollout", Group: "argoproj.io", Version: "v1alpha1", Action: "resume & go",
	})},
	{"server forbidden", p3Forbidden, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Action: "restart"})},
	{"server plain-text failure", p3ServerError, p3RunAction(ResourceActionRequest{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Action: "restart"})},
}

func TestChar_P3_RunResourceAction(t *testing.T) {
	p3Golden(t, "run_action", p3RunOps(t, p3RunActionCases))
}

func p3ListActions(params ListResourceActionsParams) func(context.Context, *ApplicationService) string {
	return func(ctx context.Context, svc *ApplicationService) string {
		actions, err := svc.ListResourceActions(ctx, params)
		return fmt.Sprintf("actions: %#v\n", actions) + p3Err(err, svc.client.baseURL)
	}
}

var (
	p3ListMinimal = ListResourceActionsParams{AppName: "guestbook", ResourceName: "web", Kind: "Rollout"}
	p3ActionsBody = `{"actions":[{"name":"restart"},{"name":"pause","disabled":true},{"name":"resume","disabled":false},{"name":"","disabled":false}]}`
)

var p3ListActionsCases = []p3OpCase{
	{"nothing set", p3OK, p3ListActions(ListResourceActionsParams{})},
	{"only app name", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook"})},
	{"no resource name", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", Kind: "Rollout"})},
	{"no kind", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", ResourceName: "web"})},
	{"minimal, mixed actions", p3Reply{http.StatusOK, p3ActionsBody}, p3ListActions(p3ListMinimal)},
	{"every action disabled", p3Reply{http.StatusOK, `{"actions":[{"name":"pause","disabled":true}]}`}, p3ListActions(p3ListMinimal)},
	{"empty actions", p3Reply{http.StatusOK, `{"actions":[]}`}, p3ListActions(p3ListMinimal)},
	{"no actions key", p3OK, p3ListActions(p3ListMinimal)},
	{"null body", p3Reply{http.StatusOK, "null"}, p3ListActions(p3ListMinimal)},
	{"array body", p3Reply{http.StatusOK, "[]"}, p3ListActions(p3ListMinimal)},
	{"not JSON", p3Reply{http.StatusOK, "not json"}, p3ListActions(p3ListMinimal)},
	{"namespace", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Namespace: "prod"})},
	{"group", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Group: "argoproj.io"})},
	{"version", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", ResourceName: "web", Kind: "Rollout", Version: "v1alpha1"})},
	{"guestbook in argocd", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", AppNamespace: p3Ptr("argocd"), ResourceName: "web", Kind: "Rollout"})},
	{"guestbook in team-b", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", AppNamespace: p3Ptr("team-b"), ResourceName: "web", Kind: "Rollout"})},
	{"empty app namespace pointer", p3OK, p3ListActions(ListResourceActionsParams{AppName: "guestbook", AppNamespace: p3Ptr(""), ResourceName: "web", Kind: "Rollout"})},
	{"every field", p3Reply{http.StatusOK, p3ActionsBody}, p3ListActions(ListResourceActionsParams{
		AppName: "a/b c?d", AppNamespace: p3Ptr("team b"), ResourceName: "web&x=1", Namespace: "prod ns",
		Kind: "Roll out", Group: "argoproj.io/x", Version: "v1 alpha1",
	})},
	{"server forbidden", p3Forbidden, p3ListActions(p3ListMinimal)},
}

func TestChar_P3_ListResourceActions(t *testing.T) {
	p3Golden(t, "list_actions", p3RunOps(t, p3ListActionsCases))
}

// p3Fixture is one Argo CD application as the API sends it.
type p3Fixture struct {
	name string
	json string
}

func p3Decode(t *testing.T, fx p3Fixture) ArgoApplication {
	t.Helper()
	var app ArgoApplication
	if err := json.Unmarshal([]byte(fx.json), &app); err != nil {
		t.Fatalf("fixture %q: %v", fx.name, err)
	}
	return app
}

func p3S(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%q", *p)
}

func p3Time(t time.Time) string {
	if t.IsZero() {
		return "zero"
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func p3RenderSyncOp(op *model.SyncOpSummary) string {
	if op == nil {
		return "  syncOp: <nil>\n"
	}
	return fmt.Sprintf("  syncOp: phase=%q started=%s finished=%s revision=%q initiatedBy=%q automated=%v\n",
		op.Phase, p3Time(op.StartedAt), p3Time(op.FinishedAt), op.Revision, op.InitiatedBy, op.Automated)
}

// p3RenderApp prints every field of a converted app. ClusterID and
// ClusterLabel must stay 2 separate strings, so a write to one cannot change
// the other.
func p3RenderApp(app model.App) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  name=%q sync=%q health=%q\n", app.Name, app.Sync, app.Health)
	fmt.Fprintf(&b, "  project=%s appNamespace=%s namespace=%s applicationSet=%s\n",
		p3S(app.Project), p3S(app.AppNamespace), p3S(app.Namespace), p3S(app.ApplicationSet))
	fmt.Fprintf(&b, "  clusterID=%s clusterLabel=%s sharedPointer=%v\n",
		p3S(app.ClusterID), p3S(app.ClusterLabel), app.ClusterID != nil && app.ClusterID == app.ClusterLabel)
	fmt.Fprintf(&b, "  autoSync enabled=%v prune=%v selfHeal=%v\n", app.AutoSyncEnabled, app.AutoSyncPrune, app.AutoSyncSelfHeal)
	b.WriteString(p3RenderSyncOp(app.SyncOp))
	return b.String()
}

var p3AppFixtures = []p3Fixture{
	{"bare", `{"metadata":{"name":"bare"}}`},
	{"guestbook in argocd", `{
		"metadata":{"name":"guestbook","namespace":"argocd","ownerReferences":[
			{"kind":"Deployment","name":"not-a-set"},{"kind":"ApplicationSet","name":"set-a"},{"kind":"ApplicationSet","name":"set-b"}]},
		"spec":{"project":"default","destination":{"name":"prod-cluster","server":"https://10.0.0.1:6443","namespace":"web"},
			"syncPolicy":{"automated":{"prune":true}}},
		"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"},
			"operationState":{"phase":"Succeeded","startedAt":"2026-12-01T10:00:00Z","finishedAt":"2026-12-01T10:01:30Z",
				"operation":{"sync":{"revision":"requested"},"initiatedBy":{"username":"alice"}},
				"syncResult":{"revision":"synced"}}}}`},
	{"guestbook in team-b", `{
		"metadata":{"name":"guestbook","namespace":"team-b","ownerReferences":[{"kind":"ApplicationSet","name":"team-set"}]},
		"spec":{"project":"team","destination":{"server":"https://kubernetes.default.svc","namespace":"web"},
			"syncPolicy":{"automated":{"enabled":false,"selfHeal":true}}},
		"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"},
			"operationState":{"phase":"Running","startedAt":"2026-12-01T11:00:00Z",
				"operation":{"sync":{"revision":"abc123"},"initiatedBy":{"automated":true}}}}}`},
	{"destination name only", `{"metadata":{"name":"n"},"spec":{"destination":{"name":"edge"}}}`},
	{"in-cluster server with a trailing slash", `{"metadata":{"name":"a"},"spec":{"destination":{"server":"https://kubernetes.default.svc/"}}}`},
	{"server with host, port and path", `{"metadata":{"name":"b"},"spec":{"destination":{"server":"https://user:pw@api.example.com:6443/k8s/clusters/c-1"}}}`},
	{"server without a scheme", `{"metadata":{"name":"c"},"spec":{"destination":{"server":"cluster.local:6443"}}}`},
	{"server that does not parse", `{"metadata":{"name":"d"},"spec":{"destination":{"server":"http://[::1"}}}`},
	{"server that is a bare word", `{"metadata":{"name":"e"},"spec":{"destination":{"server":"remote"}}}`},
	{"destination namespace only", `{"metadata":{"name":"f"},"spec":{"destination":{"namespace":"web"}}}`},
	{"phase empty with timestamps", `{"metadata":{"name":"g"},"status":{"operationState":{"startedAt":"2026-12-01T10:00:00Z","operation":{"initiatedBy":{"username":"bob"}}}}}`},
	{"phase without any operation", `{"metadata":{"name":"h"},"status":{"operationState":{"phase":"Error"}}}`},
	{"lower-case applicationset owner", `{"metadata":{"name":"i","ownerReferences":[{"kind":"applicationset","name":"lower"}]}}`},
	{"health only", `{"metadata":{"name":"j"},"status":{"health":{"status":"Progressing"}}}`},
	{"sync only", `{"metadata":{"name":"k"},"status":{"sync":{"status":"Synced"}}}`},
	{"automated block empty", `{"metadata":{"name":"l"},"spec":{"syncPolicy":{"automated":{}}}}`},
	{"sync policy without automated", `{"metadata":{"name":"m"},"spec":{"syncPolicy":{}}}`},
}

// TestChar_P3_ConvertToApp converts each fixture with a nil service: the
// method does not use its receiver.
func TestChar_P3_ConvertToApp(t *testing.T) {
	var svc *ApplicationService
	var b strings.Builder
	for _, fx := range p3AppFixtures {
		b.WriteString("== " + fx.name + "\n")
		b.WriteString(p3RenderApp(svc.ConvertToApp(p3Decode(t, fx))))
	}
	p3Golden(t, "convert_app", b.String())
}

// TestChar_P3_ConvertToApp_DoesNotAliasInput checks that the returned
// pointers do not point into the caller's application.
func TestChar_P3_ConvertToApp_DoesNotAliasInput(t *testing.T) {
	in := p3Decode(t, p3AppFixtures[1])
	app := (&ApplicationService{}).ConvertToApp(in)
	*app.Project, *app.AppNamespace, *app.Namespace = "x", "x", "x"
	*app.ClusterID, *app.ApplicationSet = "x", "x"
	if in.Spec.Project != "default" || in.Metadata.Namespace != "argocd" || in.Spec.Destination.Namespace != "web" {
		t.Errorf("writing the result changed the input: %+v", in)
	}
	if in.Metadata.OwnerReferences[1].Name != "set-a" || *app.ClusterLabel != "prod-cluster" {
		t.Errorf("owner %q, cluster label %q", in.Metadata.OwnerReferences[1].Name, *app.ClusterLabel)
	}
}

func p3RenderDetails(d *model.SyncStatusDetails) string {
	if d == nil {
		return "  <nil>\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  operation=%q note=%q awaitingPruneConfirmation=%v\n", d.Operation, d.OperationNote, d.AwaitingPruneConfirmation)
	fmt.Fprintf(&b, "  phase=%q message=%q\n", d.Phase, d.Message)
	fmt.Fprintf(&b, "  started=%s finished=%s revision=%q initiatedBy=%q automated=%v\n",
		p3Time(d.StartedAt), p3Time(d.FinishedAt), d.Revision, d.InitiatedBy, d.Automated)
	if d.Resources == nil {
		b.WriteString("  resources: nil\n")
	}
	for _, r := range d.Resources {
		fmt.Fprintf(&b, "  resource: %s %q/%q status=%q message=%q\n", r.Kind, r.Namespace, r.Name, r.Status, r.Message)
	}
	return b.String()
}

var p3OpFixtures = []p3Fixture{
	{"never synced", `{"metadata":{"name":"a"},"status":{"operationState":{"message":"ignored","startedAt":"2026-12-01T10:00:00Z"}}}`},
	{"phase only", `{"metadata":{"name":"b"},"status":{"operationState":{"phase":"Error"}}}`},
	{"sync result without rows", `{"metadata":{"name":"c"},"status":{"operationState":{"phase":"Succeeded","syncResult":{"revision":"r1","resources":[]}}}}`},
	{"guestbook in argocd, hook rows", `{"metadata":{"name":"guestbook","namespace":"argocd"},"status":{"operationState":{
		"phase":"Failed","message":"one or more objects failed:\n  sha 0123456789abcdef0123456789abcdef01234567\tend",
		"startedAt":"2026-12-01T10:00:00Z","finishedAt":"2026-12-01T10:02:00.5Z",
		"operation":{"sync":{"revision":"requested"},"initiatedBy":{"username":"alice","automated":true}},
		"syncResult":{"revision":"synced","resources":[
			{"kind":"Job","namespace":"web","name":"pre","status":"Synced","hookType":"PreSync","hookPhase":"Succeeded","message":"job\ncompleted"},
			{"kind":"Job","namespace":"web","name":"pending","status":"Synced","hookType":"PostSync","message":"waiting"},
			{"kind":"Pod","namespace":"web","name":"phase-no-type","status":"SyncFailed","hookPhase":"Running","message":"rev 0123456789abcdef0123456789abcdef01234567"},
			{"kind":"Deployment","namespace":"web","name":"web","status":"Synced","message":""}]}}}}`},
	{"guestbook in team-b, running", `{"metadata":{"name":"guestbook","namespace":"team-b"},"status":{"operationState":{
		"phase":"Running","startedAt":"2026-12-01T11:00:00Z","operation":{"sync":{"revision":"abc"}}}}}`},
	{"being deleted", `{"metadata":{"name":"d","deletionTimestamp":"2026-12-01T12:00:00Z"},"status":{"operationState":{
		"phase":"Running","operation":{"sync":{"dryRun":true,"prune":true}}}}}`},
	{"dry run of a subset", `{"metadata":{"name":"e"},"status":{"operationState":{"phase":"Succeeded",
		"operation":{"sync":{"dryRun":true,"resources":[{"kind":"Pod","name":"x"}]}}}}}`},
	{"dry run", `{"metadata":{"name":"f"},"status":{"operationState":{"phase":"Succeeded","operation":{"sync":{"dryRun":true}}}}}`},
	{"subset", `{"metadata":{"name":"g"},"status":{"operationState":{"phase":"Succeeded","operation":{"sync":{"resources":[{"kind":"Pod","name":"x"}]}}}}}`},
	{"waiting on prune confirmation", `{"metadata":{"name":"h"},"status":{
		"resources":[{"kind":"Pod","name":"old","requiresPruning":true,"requiresDeletionConfirmation":true}],
		"operationState":{"phase":"Running","operation":{"sync":{"prune":true}}}}}`},
}

func TestChar_P3_ConvertOperationState(t *testing.T) {
	var b strings.Builder
	for _, fx := range p3OpFixtures {
		b.WriteString("== " + fx.name + "\n")
		b.WriteString(p3RenderDetails(ConvertOperationState(p3Decode(t, fx))))
	}
	p3Golden(t, "convert_op", b.String())
}

// TestChar_P3_ConvertOperationState_NilVersusEmpty pins the nil Resources the
// pane relies on, which a printed golden alone shows only as text.
func TestChar_P3_ConvertOperationState_NilVersusEmpty(t *testing.T) {
	for _, fx := range p3OpFixtures[1:3] {
		d := ConvertOperationState(p3Decode(t, fx))
		if d.Resources != nil || !reflect.DeepEqual(d.Resources, []model.SyncResourceResult(nil)) {
			t.Errorf("%s: resources %#v, want nil", fx.name, d.Resources)
		}
	}
}
