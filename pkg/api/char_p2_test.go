package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

// Characterization tests for slice P2: ListApplicationsWithMeta,
// WatchApplicationsWithOptions and WatchResourceTree, pinned before the refactor.

const p2BaseURL = "http://p2.invalid"

type p2RoundTrip func(*http.Request) (*http.Response, error)

func (f p2RoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// p2Step is one Read of a scripted stream body. then runs after the read, so a
// test can cancel the context at an exact point of the stream.
type p2Step struct {
	data string
	err  error
	then func()
}

// p2Body plays its steps one per Read, then its tail, then io.EOF. A read after
// Close fails, so a body closed too early shows up in the result.
type p2Body struct {
	steps  []p2Step
	tail   io.Reader
	reads  int
	closed bool
}

func (b *p2Body) Read(p []byte) (int, error) {
	if b.closed {
		return 0, errors.New("p2 body read after close")
	}
	b.reads++
	if len(b.steps) > 0 {
		s := b.steps[0]
		b.steps = b.steps[1:]
		if len(s.data) > len(p) {
			panic("p2Body: step larger than the read buffer")
		}
		n := copy(p, s.data)
		if s.then != nil {
			s.then()
		}
		return n, s.err
	}
	if b.tail != nil {
		return b.tail.Read(p)
	}
	return 0, io.EOF
}

func (b *p2Body) Close() error {
	b.closed = true
	return nil
}

// p2Fill is an endless reader of one byte value.
type p2Fill byte

func (f p2Fill) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(f)
	}
	return len(p), nil
}

// p2Wire is a fake server behind the stream transport: it records each request
// and answers with the body.
type p2Wire struct {
	body     *p2Body
	requests []string
}

func p2StreamService(w *p2Wire) *ApplicationService {
	svc := NewApplicationService(&model.Server{BaseURL: p2BaseURL, Token: "p2-token"})
	svc.client.streamHTTPClient.Transport = p2RoundTrip(func(r *http.Request) (*http.Response, error) {
		w.requests = append(w.requests, r.Method+" "+r.URL.RequestURI())
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: w.body, Request: r}, nil
	})
	return svc
}

var p2ANSI = regexp.MustCompile("\x1b\\[[0-9;]*m")

func p2CaptureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := cblog.Default()
	buf := &bytes.Buffer{}
	cblog.SetDefault(cblog.NewWithOptions(buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return buf
}

// p2Logs returns the captured log lines of the functions under test. Lines of
// the HTTP client layer (op=..., the parsed API error) belong to slice P1 and
// are left out.
func p2Logs(buf *bytes.Buffer, serverURL string) string {
	var b strings.Builder
	for _, line := range strings.Split(p2ANSI.ReplaceAllString(buf.String(), ""), "\n") {
		if line == "" || strings.Contains(line, " op=") || strings.Contains(line, "Parsed ArgoCD error") {
			continue
		}
		if serverURL != "" {
			line = strings.ReplaceAll(line, serverURL, "SERVER")
		}
		b.WriteString("  " + line + "\n")
	}
	return b.String()
}

func p2Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p2_"+name+".golden")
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

func p2Err(err error) string {
	if err == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%q (canceled=%v)", err.Error(), errors.Is(err, context.Canceled))
}

func p2Str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// p2App is an application JSON object; status is "<sync>/<health>". Tests use
// two that share the name guestbook in different namespaces.
func p2App(name, ns, status string) string {
	sync, health, _ := strings.Cut(status, "/")
	return fmt.Sprintf(`{"metadata":{"name":%q,"namespace":%q},"spec":{"project":"default","destination":{"namespace":"web"}},"status":{"sync":{"status":%q},"health":{"status":%q}}}`, name, ns, sync, health)
}

func p2AppEvent(typ, appJSON string) string {
	return fmt.Sprintf(`data: {"result":{"type":%q,"application":%s}}`, typ, appJSON)
}

func p2TreeEvent(nodes ...string) string {
	var parts []string
	for _, n := range nodes {
		kind, name, _ := strings.Cut(n, "/")
		parts = append(parts, fmt.Sprintf(`{"kind":%q,"name":%q,"namespace":"web","version":"v1","group":"apps","uid":"u-%s"}`, kind, name, name))
	}
	return `data: {"result":{"nodes":[` + strings.Join(parts, ",") + `]}}`
}

// --- ListApplicationsWithMeta ---------------------------------------------

func p2ListServer(t *testing.T, status int, body string) (*httptest.Server, *[]string) {
	t.Helper()
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

// p2ListErr shows our wrapper text and the type of the wrapped error. The
// encoding/json wording itself differs between Go versions, so it is left out.
func p2ListErr(err error) string {
	if err == nil {
		return "<nil>"
	}
	prefix, _, _ := strings.Cut(err.Error(), ": ")
	return fmt.Sprintf("%q wraps %T", prefix, errors.Unwrap(err))
}

func p2RenderList(res *ListApplicationsResult, err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "err: %s\n", p2ListErr(err))
	if res == nil {
		b.WriteString("result: <nil>\n")
		return b.String()
	}
	fmt.Fprintf(&b, "resourceVersion: %q\napps: %d (nil=%v)\n", res.ResourceVersion, len(res.Apps), res.Apps == nil)
	for _, a := range res.Apps {
		fmt.Fprintf(&b, "  app name=%q appNamespace=%s sync=%q health=%q\n", a.Name, p2Str(a.AppNamespace), a.Sync, a.Health)
	}
	return b.String()
}

func TestChar_P2_ListApplicationsWithMeta_RequestURI(t *testing.T) {
	srv, reqs := p2ListServer(t, http.StatusOK, "null")
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	if _, err := svc.ListApplicationsWithMeta(context.Background()); err != nil {
		t.Fatal(err)
	}

	old := AppListFields
	AppListFields = nil
	t.Cleanup(func() { AppListFields = old })
	if _, err := svc.ListApplicationsWithMeta(context.Background()); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"GET /api/v1/applications?fields=metadata.resourceVersion%2Citems.metadata.name%2Citems.metadata.namespace%2Citems.metadata.ownerReferences%2Citems.spec%2Citems.status.sync.status%2Citems.status.health%2Citems.status.operationState.phase%2Citems.status.operationState.finishedAt%2Citems.status.operationState.startedAt",
		"GET /api/v1/applications",
	}
	if strings.Join(*reqs, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests\n got: %q\nwant: %q", *reqs, want)
	}
}

// p2ListItems are the items of the main list fixture.
func p2ListItems() []string {
	return []string{
		p2App("guestbook", "argocd", "Synced/Healthy"),
		"123",
		"null",
		p2App("guestbook", "team-b", "OutOfSync/Degraded"),
		`{"metadata":{"name":"no-status","namespace":"argocd"}}`,
		p2App("explicit-unknown", "argocd", "Unknown/Unknown"),
		// The typed decode matches keys case-insensitively, so the later SYNC
		// wins there; the raw-map fallback reads only the exact key "sync".
		`{"metadata":{"name":"case-sync"},"status":{"sync":{"status":"Synced"},"SYNC":{"status":""},"health":{"status":"Healthy"}}}`,
		`{"metadata":{"name":"case-health"},"status":{"sync":{"status":"Synced"},"health":{"status":"Progressing"},"HEALTH":{"status":""}}}`,
		`{"metadata":{"name":"case-both"},"status":{"sync":{"status":"OutOfSync"},"SYNC":{"status":""},"health":{"status":"Missing"},"HEALTH":{"status":""}}}`,
		`{"metadata":{"name":"raw-empty"},"status":{"sync":{"status":""},"health":{"status":""}}}`,
		`{"metadata":{"name":"raw-no-sync-map"},"status":{"health":{"status":"Healthy"}}}`,
		`{"metadata":{"name":"raw-no-health-map"},"status":{"sync":{"status":"Synced"}}}`,
		`{"metadata":{"name":"raw-status-null"},"status":null}`,
	}
}

func TestChar_P2_ListApplicationsWithMeta_Bodies(t *testing.T) {
	cases := []struct{ name, body string }{
		{"items_and_version", `{"metadata":{"resourceVersion":"101"},"items":[` + strings.Join(p2ListItems(), ",") + `]}`},
		{"null_body", "null"},
		{"bare_array", "[" + p2App("guestbook", "argocd", "Synced/Healthy") + "]"},
		{"empty_items", `{"metadata":{"resourceVersion":"7"},"items":[]}`},
		{"no_items", `{"metadata":{"resourceVersion":"7"}}`},
		{"null_items", `{"metadata":{"resourceVersion":"7"},"items":null}`},
		{"items_not_array", `{"items":{}}`},
		{"not_json", "not json"},
		{"only_malformed_items", `{"metadata":{"resourceVersion":"9"},"items":[1,"x"]}`},
	}
	var b strings.Builder
	for _, tc := range cases {
		srv, _ := p2ListServer(t, http.StatusOK, tc.body)
		svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})
		res, err := svc.ListApplicationsWithMeta(context.Background())
		fmt.Fprintf(&b, "== %s\n%s", tc.name, p2RenderList(res, err))
	}
	p2Golden(t, "list_bodies", b.String())
}

func TestChar_P2_ListApplicationsWithMeta_GetFails(t *testing.T) {
	srv, reqs := p2ListServer(t, http.StatusForbidden, `{"error":"denied","code":7,"message":"denied"}`)
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	res, err := svc.ListApplicationsWithMeta(context.Background())

	if res != nil {
		t.Errorf("result = %+v, want nil", res)
	}
	if err == nil || !strings.HasPrefix(err.Error(), "failed to list applications: ") {
		t.Fatalf("err = %v, want the prefix 'failed to list applications: '", err)
	}
	if errors.Unwrap(err) == nil {
		t.Errorf("err %v does not wrap the client error", err)
	}
	if len(*reqs) != 1 {
		t.Errorf("requests = %q, want 1 (a 403 is not retried)", *reqs)
	}
}

// --- WatchApplicationsWithOptions -----------------------------------------

type p2AppRun struct {
	events []ApplicationWatchEvent
	err    error
}

// p2AppWatchCall is one call of WatchApplicationsWithOptions.
type p2AppWatchCall struct {
	opts *WatchOptions
	ch   chan ApplicationWatchEvent
}

func p2RunAppWatch(ctx context.Context, svc *ApplicationService, call p2AppWatchCall) p2AppRun {
	ch := call.ch
	err := svc.WatchApplicationsWithOptions(ctx, ch, call.opts)
	close(ch)
	run := p2AppRun{err: err}
	for ev := range ch {
		run.events = append(run.events, ev)
	}
	return run
}

func (r p2AppRun) String() string {
	var b strings.Builder
	for _, ev := range r.events {
		a := ev.Application
		fmt.Fprintf(&b, "event type=%q app=%s/%s sync=%q health=%q\n", ev.Type, a.Metadata.Namespace, a.Metadata.Name, a.Status.Sync.Status, a.Status.Health.Status)
	}
	fmt.Fprintf(&b, "return: %s\n", p2Err(r.err))
	return b.String()
}

func TestChar_P2_WatchApps_Query(t *testing.T) {
	cases := []struct {
		name string
		opts *WatchOptions
	}{
		{"nil", nil},
		{"empty", &WatchOptions{}},
		{"resource_version", &WatchOptions{ResourceVersion: "42"}},
		{"fields", &WatchOptions{Fields: []string{"a.b", "c"}}},
		{"projects", &WatchOptions{Projects: []string{"p1", "p 2&x"}}},
		{"all", &WatchOptions{ResourceVersion: "7", Fields: []string{"f"}, Projects: []string{"z", "a"}}},
	}
	var b strings.Builder
	for _, tc := range cases {
		logs := p2CaptureLogs(t)
		w := &p2Wire{body: &p2Body{}}
		run := p2RunAppWatch(context.Background(), p2StreamService(w), p2AppWatchCall{tc.opts, make(chan ApplicationWatchEvent, 4)})
		fmt.Fprintf(&b, "== %s\nrequests: %q\n%sclosed: %v\nlogs:\n%s", tc.name, w.requests, run, w.body.closed, p2Logs(logs, ""))
	}
	p2Golden(t, "watch_apps_query", b.String())
}

// p2FlushingServer writes and flushes each chunk, then ends the response.
func p2FlushingServer(t *testing.T, chunks []string, requests *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests = append(*requests, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			_, _ = io.WriteString(w, c)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func p2AppChunks() []string {
	modified := p2AppEvent("MODIFIED", p2App("guestbook", "team-b", "Synced/Progressing"))
	return []string{
		// a keep-alive comment event, then a bare ":" line
		": ping\n\n",
		":\n\n",
		p2AppEvent("ADDED", p2App("guestbook", "argocd", "Synced/Healthy")) + "\n\n",
		// same name, other namespace
		p2AppEvent("ADDED", p2App("guestbook", "team-b", "OutOfSync/Degraded")) + "\n\n",
		// one event split across two writes
		modified[:40],
		modified[40:] + "\n\n",
		// two events in one write, with padding, an event: line and an id: line
		"event: message\n  " + p2AppEvent("DELETED", p2App("guestbook", "argocd", "Synced/Healthy")) + "  \n\n" +
			"id: 5\n" + p2AppEvent("ADDED", p2App("billing", "argocd", "Synced/Healthy")) + "\n\n",
		// malformed JSON, a data: line without the space, a comment line, then two data lines in one event
		"data: {not json}\ndata:{\"result\":{}}\n: comment\n" +
			p2AppEvent("MODIFIED", p2App("billing", "argocd", "OutOfSync/Healthy")) + "\n" +
			p2AppEvent("MODIFIED", p2App("billing", "argocd", "Synced/Healthy")) + "\n\n",
		// a whitespace-only line and a bare ":" line between two data lines of one event
		p2AppEvent("MODIFIED", p2App("billing", "argocd", "Unknown/Missing")) + "\n \t \n:\n" +
			p2AppEvent("MODIFIED", p2App("billing", "argocd", "Synced/Missing")) + "\n\n",
		// a data line with an empty object, then a last event without the closing blank line
		"data: {}\n\n",
		p2AppEvent("ADDED", p2App("last", "argocd", "Synced/Healthy")),
	}
}

func TestChar_P2_WatchApps_EventSequence(t *testing.T) {
	logs := p2CaptureLogs(t)
	var requests []string
	srv := p2FlushingServer(t, p2AppChunks(), &requests)
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	run := p2RunAppWatch(context.Background(), svc, p2AppWatchCall{&WatchOptions{ResourceVersion: "101", Projects: []string{"default"}}, make(chan ApplicationWatchEvent, 64)})

	got := fmt.Sprintf("requests: %q\n%slogs:\n%s", requests, run, p2Logs(logs, srv.URL))
	p2Golden(t, "watch_apps_sequence", got)
}

type p2Ending struct {
	name  string
	chans int
	body  func(cancel context.CancelFunc) *p2Body
}

// p2Endings are the ways a stream ends after one event ev.
func p2Endings(ev string) []p2Ending {
	return []p2Ending{
		{"cut_mid_chunk", 8, func(context.CancelFunc) *p2Body {
			return &p2Body{steps: []p2Step{{data: ev}, {err: fmt.Errorf("p2 cut: %w", io.ErrUnexpectedEOF)}}}
		}},
		{"plain_eof", 8, func(context.CancelFunc) *p2Body {
			return &p2Body{steps: []p2Step{{data: ev}, {err: io.EOF}}}
		}},
		{"read_error", 8, func(context.CancelFunc) *p2Body {
			return &p2Body{steps: []p2Step{{data: ev}, {err: errors.New("p2 boom")}}}
		}},
		{"too_large", 8, func(context.CancelFunc) *p2Body {
			return &p2Body{steps: []p2Step{{data: ev}, {data: "data: "}}, tail: p2Fill('x')}
		}},
		// The context ends while a keep-alive is read: the loop stops before the next read.
		{"cancel_between_events", 8, func(cancel context.CancelFunc) *p2Body {
			return &p2Body{steps: []p2Step{{data: ev}, {data: ": ping\n\n", then: cancel}, {data: ev}}}
		}},
		// Nobody reads the channel and the context ends: the send gives up.
		{"cancel_during_send", 0, func(cancel context.CancelFunc) *p2Body {
			return &p2Body{steps: []p2Step{{data: ev, then: cancel}, {data: ev}}}
		}},
	}
}

func TestChar_P2_WatchApps_Endings(t *testing.T) {
	var b strings.Builder
	for _, tc := range p2Endings(p2AppEvent("ADDED", p2App("guestbook", "argocd", "Synced/Healthy")) + "\n\n") {
		t.Run(tc.name, func(t *testing.T) {
			logs := p2CaptureLogs(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &p2Wire{body: tc.body(cancel)}
			run := p2RunAppWatch(ctx, p2StreamService(w), p2AppWatchCall{nil, make(chan ApplicationWatchEvent, tc.chans)})
			fmt.Fprintf(&b, "== %s\nrequests: %q\n%sbody reads: %d closed: %v\nlogs:\n%s", tc.name, w.requests, run, w.body.reads, w.body.closed, p2Logs(logs, ""))
		})
	}
	p2Golden(t, "watch_apps_endings", b.String())
}

func TestChar_P2_WatchApps_StreamFails(t *testing.T) {
	logs := p2CaptureLogs(t)
	srv, reqs := p2ListServer(t, http.StatusForbidden, `{"error":"denied","code":7,"message":"denied"}`)
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	run := p2RunAppWatch(context.Background(), svc, p2AppWatchCall{&WatchOptions{ResourceVersion: "5"}, make(chan ApplicationWatchEvent, 4)})

	if run.err == nil || !strings.HasPrefix(run.err.Error(), "failed to start watch stream: ") || errors.Unwrap(run.err) == nil {
		t.Fatalf("err = %v, want a wrapped error with the prefix 'failed to start watch stream: '", run.err)
	}
	if len(run.events) != 0 || len(*reqs) != 1 {
		t.Errorf("events = %d, requests = %q; want 0 and 1", len(run.events), *reqs)
	}
	got := p2Logs(logs, srv.URL)
	want := regexp.MustCompile(`(?s)^  INFO WatchApplications: attempting to establish stream component=api endpoint="/api/v1/stream/applications\?resourceVersion=5"\n  ERRO WatchApplications: failed to establish stream component=api error=.*\n$`)
	if !want.MatchString(got) {
		t.Errorf("logs:\n%s\nwant to match %s", got, want)
	}
	if strings.Contains(got, "stream established successfully") {
		t.Errorf("logged success after a failed stream:\n%s", got)
	}
}

// --- WatchResourceTree ----------------------------------------------------

type p2TreeRun struct {
	trees []ResourceTree
	err   error
}

func (r p2TreeRun) String() string {
	var b strings.Builder
	for _, tr := range r.trees {
		var nodes []string
		for _, n := range tr.Nodes {
			nodes = append(nodes, fmt.Sprintf("%s/%s/%s", n.Kind, p2Str(n.Namespace), n.Name))
		}
		fmt.Fprintf(&b, "tree nodes=%d %v (nil=%v)\n", len(tr.Nodes), nodes, tr.Nodes == nil)
	}
	fmt.Fprintf(&b, "return: %s\n", p2Err(r.err))
	return b.String()
}

// p2TreeWatchCall is one call of WatchResourceTree.
type p2TreeWatchCall struct {
	name, ns string
	out      chan ResourceTree
}

func p2RunTreeWatch(ctx context.Context, svc *ApplicationService, call p2TreeWatchCall) p2TreeRun {
	out := call.out
	err := svc.WatchResourceTree(ctx, call.name, call.ns, out)
	close(out)
	run := p2TreeRun{err: err}
	for tr := range out {
		run.trees = append(run.trees, tr)
	}
	return run
}

func TestChar_P2_WatchTree_Path(t *testing.T) {
	cases := []struct{ name, app, ns string }{
		{"empty_name", "", "argocd"},
		{"plain", "guestbook", ""},
		{"same_name_first_namespace", "guestbook", "argocd"},
		{"same_name_second_namespace", "guestbook", "team-b"},
		{"escaped", "my app/1", "argo cd&x"},
	}
	var b strings.Builder
	for _, tc := range cases {
		logs := p2CaptureLogs(t)
		w := &p2Wire{body: &p2Body{}}
		run := p2RunTreeWatch(context.Background(), p2StreamService(w), p2TreeWatchCall{tc.app, tc.ns, make(chan ResourceTree, 4)})
		fmt.Fprintf(&b, "== %s\nrequests: %q\n%sclosed: %v\nlogs:\n%s", tc.name, w.requests, run, w.body.closed, p2Logs(logs, ""))
	}
	p2Golden(t, "watch_tree_path", b.String())
}

func TestChar_P2_WatchTree_EventSequence(t *testing.T) {
	logs := p2CaptureLogs(t)
	first := p2TreeEvent("Deployment/web", "Service/web")
	chunks := []string{
		": ping\n\n",
		":\n\n",
		first + "\n\n",
		// one event split across two writes
		first[:30],
		first[30:] + "\n\n",
		// two events in one write, padded, with an event: line and an id: line
		"event: message\n  " + p2TreeEvent("ReplicaSet/web-1") + "  \n\n" + "id: 9\n" + p2TreeEvent() + "\n\n",
		// malformed JSON, data: without the space, a comment, then two data lines in one event
		"data: {not json}\ndata:{\"result\":{}}\n: comment\n" + p2TreeEvent("Pod/web-1-a") + "\n" + p2TreeEvent("Pod/web-1-b") + "\n\n",
		// a whitespace-only line and a bare ":" line between two data lines of one event
		p2TreeEvent("Pod/web-1-c") + "\n \t \n:\n" + p2TreeEvent("Pod/web-1-d") + "\n\n",
		"data: {}\n\n",
		p2TreeEvent("ConfigMap/last"),
	}
	var requests []string
	srv := p2FlushingServer(t, chunks, &requests)
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	run := p2RunTreeWatch(context.Background(), svc, p2TreeWatchCall{"guestbook", "team-b", make(chan ResourceTree, 64)})

	got := fmt.Sprintf("requests: %q\n%slogs:\n%s", requests, run, p2Logs(logs, srv.URL))
	p2Golden(t, "watch_tree_sequence", got)
}

func TestChar_P2_WatchTree_Endings(t *testing.T) {
	var b strings.Builder
	for _, tc := range p2Endings(p2TreeEvent("Deployment/web") + "\n\n") {
		t.Run(tc.name, func(t *testing.T) {
			logs := p2CaptureLogs(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &p2Wire{body: tc.body(cancel)}
			run := p2RunTreeWatch(ctx, p2StreamService(w), p2TreeWatchCall{"guestbook", "argocd", make(chan ResourceTree, tc.chans)})
			fmt.Fprintf(&b, "== %s\nrequests: %q\n%sbody reads: %d closed: %v\nlogs:\n%s", tc.name, w.requests, run, w.body.reads, w.body.closed, p2Logs(logs, ""))
		})
	}
	p2Golden(t, "watch_tree_endings", b.String())
}

func TestChar_P2_WatchTree_StreamFails(t *testing.T) {
	logs := p2CaptureLogs(t)
	srv, reqs := p2ListServer(t, http.StatusNotFound, `{"error":"not found","code":5,"message":"not found"}`)
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	run := p2RunTreeWatch(context.Background(), svc, p2TreeWatchCall{"guestbook", "argocd", make(chan ResourceTree, 4)})

	if run.err == nil || !strings.HasPrefix(run.err.Error(), "failed to start resource tree watch: ") || errors.Unwrap(run.err) == nil {
		t.Fatalf("err = %v, want a wrapped error with the prefix 'failed to start resource tree watch: '", run.err)
	}
	if len(run.trees) != 0 || len(*reqs) != 1 {
		t.Errorf("trees = %d, requests = %q; want 0 and 1", len(run.trees), *reqs)
	}
	got := p2Logs(logs, srv.URL)
	want := regexp.MustCompile(`(?s)^  DEBU Starting resource tree watch component=api app=guestbook path="/api/v1/stream/applications/guestbook/resource-tree\?appNamespace=argocd"\n  ERRO Failed to start resource tree watch component=api err=.* app=guestbook\n$`)
	if !want.MatchString(got) {
		t.Errorf("logs:\n%s\nwant to match %s", got, want)
	}
}
