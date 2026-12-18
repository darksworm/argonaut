package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/retry"
)

const p7Token = "p7-token"

type p7Request struct {
	method string
	uri    string
	auth   string
	body   string
}

type p7API struct {
	mu   sync.Mutex
	reqs []p7Request
	hits chan struct{}
	srv  *httptest.Server
}

func p7NewAPI(t *testing.T, h http.HandlerFunc) *p7API {
	t.Helper()
	a := &p7API{hits: make(chan struct{}, 1000)}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.reqs = append(a.reqs, p7Request{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), string(body)})
		a.mu.Unlock()
		a.hits <- struct{}{}
		h(w, r)
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *p7API) server() *model.Server {
	return &model.Server{BaseURL: a.srv.URL, Token: p7Token}
}

func (a *p7API) requests() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var b strings.Builder
	for _, r := range a.reqs {
		fmt.Fprintf(&b, "request: %s %s auth=%q body=%q\n", r.method, r.uri, r.auth, r.body)
	}
	return b.String()
}

func (a *p7API) waitHits(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-a.hits:
		case <-time.After(10 * time.Second):
			t.Fatalf("request %d never reached the fake API", i+1)
		}
	}
}

func (a *p7API) clean(s string) string {
	s = strings.ReplaceAll(s, a.srv.URL, "<srv>")
	return strings.ReplaceAll(s, a.srv.Listener.Addr().String(), "<addr>")
}

func p7Golden(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", "snapshots", "char_p7_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if string(want) != got {
		t.Errorf("golden %s differs\n--- got:\n%s\n--- want:\n%s", file, got, want)
	}
}

func p7Reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func p7Hang(w http.ResponseWriter, r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(3 * time.Second):
		_, _ = io.WriteString(w, "{\"Version\":\"p7-too-late\"}")
	}
}

func p7FastRetry(t *testing.T) {
	network, apiCfg := retry.NetworkConfig, retry.APIConfig
	retry.NetworkConfig.MaxAttempts = 2
	retry.NetworkConfig.InitialDelay = 10 * time.Millisecond
	retry.APIConfig.MaxAttempts = 2
	retry.APIConfig.InitialDelay = 10 * time.Millisecond
	t.Cleanup(func() { retry.NetworkConfig, retry.APIConfig = network, apiCfg })
}

func p7RetryEverything(t *testing.T) {
	old := retry.APIConfig.ShouldRetry
	retry.APIConfig.ShouldRetry = func(*apperrors.ArgonautError) bool { return true }
	t.Cleanup(func() { retry.APIConfig.ShouldRetry = old })
}

func p7ShortTimeouts(t *testing.T) {
	old := appcontext.DefaultTimeouts
	appcontext.DefaultTimeouts.Resource = 100 * time.Millisecond
	appcontext.DefaultTimeouts.Sync = 100 * time.Millisecond
	t.Cleanup(func() { appcontext.DefaultTimeouts = old })
}

func p7Describe(err error) string {
	if err == nil {
		return "<nil>"
	}
	var parts []string
	for e := err; e != nil; e = errors.Unwrap(e) {
		parts = append(parts, p7DescribeOne(e))
	}
	return strings.Join(parts, "\n  caused by: ")
}

func p7DescribeOne(e error) string {
	ae, ok := e.(*apperrors.ArgonautError)
	if !ok {
		return fmt.Sprintf("%T %q", e, e.Error())
	}
	return fmt.Sprintf("argonaut cat=%s sev=%s code=%s msg=%q details=%q recoverable=%v action=%q ctx=%v ts=%v",
		ae.Category, ae.Severity, ae.Code, ae.Message, ae.Details, ae.Recoverable, ae.UserAction,
		ae.Context, !ae.Timestamp.IsZero())
}

func p7JSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "marshal error: " + err.Error()
	}
	return string(b)
}

func p7Ptr(s string) *string { return &s }

type p7Case struct {
	name     string
	handler  http.HandlerFunc
	setup    func(t *testing.T)
	deadline bool
	prebuilt bool
}

type p7Call func(ctx context.Context, svc *ArgoApiServiceImpl, srv *model.Server) string

const p7OtherURL = "http://p7-other.invalid"

func p7Run(t *testing.T, c p7Case, call p7Call) string {
	t.Helper()
	var got string
	t.Run(c.name, func(t *testing.T) {
		if c.setup != nil {
			c.setup(t)
		}
		a := p7NewAPI(t, c.handler)
		ctx := context.Background()
		if c.deadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
			defer cancel()
		}
		svc, srv := &ArgoApiServiceImpl{}, a.server()
		if c.prebuilt {
			svc = NewArgoApiService(a.server()).(*ArgoApiServiceImpl)
			srv = &model.Server{BaseURL: p7OtherURL, Token: "other-token"}
		}
		result := call(ctx, svc, srv)
		got = a.clean("== " + c.name + "\n" + a.requests() + result + "\n\n")
	})
	return got
}

func p7RunAll(t *testing.T, cases []p7Case, call p7Call) string {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		b.WriteString(p7Run(t, c, call))
	}
	return b.String()
}

const p7ArgoAuthBody = `{"error":"token is expired","code":16,"message":"token is expired"}`

func p7ErrorCases(timeout p7Case) []p7Case {
	return []p7Case{
		{name: "401 with argocd error body", handler: p7Reply(401, p7ArgoAuthBody)},
		{name: "403 plain body", handler: p7Reply(403, "permission denied")},
		{name: "404 empty body", handler: p7Reply(404, "")},
		{name: "500 plain body", handler: p7Reply(500, "boom")},
		timeout,
		{name: "broken json", handler: p7Reply(200, "{\"items\": [")},
		{name: "retry policy that retries every error", handler: p7Reply(404, ""), setup: p7RetryEverything},
		{name: "service built for another server", handler: p7Reply(404, ""), prebuilt: true},
	}
}

var p7OwnTimeout = p7Case{name: "own timeout", handler: p7Hang, setup: p7ShortTimeouts}

var p7CallerDeadline = p7Case{name: "caller deadline", handler: p7Hang, deadline: true}

const p7AppList = `{"metadata":{"resourceVersion":"4242"},"items":[` +
	`{"metadata":{"name":"payments","namespace":"argocd"},"spec":{"project":"shop","destination":{"server":"https://kubernetes.default.svc","namespace":"pay"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}},` +
	`{"metadata":{"name":"payments","namespace":"team-b"},"spec":{"project":"team-b","destination":{"name":"east","namespace":"pay"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"}}}` +
	`]}`

func TestChar_P7_ListApplicationsWithMeta(t *testing.T) {
	p7FastRetry(t)
	call := func(ctx context.Context, svc *ArgoApiServiceImpl, srv *model.Server) string {
		res, err := svc.ListApplicationsWithMeta(ctx, srv)
		return "result: " + p7JSON(res) + "\nerror: " + p7Describe(err)
	}
	var b strings.Builder
	b.WriteString("== nil server\n" + call(context.Background(), &ArgoApiServiceImpl{}, nil) + "\n\n")
	cases := append([]p7Case{{name: "success with 2 same-name apps", handler: p7Reply(200, p7AppList)}}, p7ErrorCases(p7OwnTimeout)...)
	b.WriteString(p7RunAll(t, cases, call))
	p7Golden(t, "list_applications_with_meta", b.String())
}

func TestChar_P7_ListApplications(t *testing.T) {
	p7FastRetry(t)
	a := p7NewAPI(t, p7Reply(200, p7AppList))
	apps, err := NewArgoApiService(a.server()).ListApplications(context.Background(), a.server())
	got := "apps: " + p7JSON(apps) + "\nerror: " + p7Describe(err) + "\n"
	apps, err = (&ArgoApiServiceImpl{}).ListApplications(context.Background(), nil)
	got += "nil server apps: " + p7JSON(apps) + "\nerror: " + p7Describe(err) + "\n"
	p7Golden(t, "list_applications", a.clean(got))
}

func p7SyncCall(name string, ns *string, opts api.SyncOptions) p7Call {
	return func(ctx context.Context, svc *ArgoApiServiceImpl, srv *model.Server) string {
		err := svc.SyncApplication(ctx, srv, name, ns, opts)
		return fmt.Sprintf("call: name=%q ns=%s opts=%+v\nerror: %s", name, p7JSON(ns), opts, p7Describe(err))
	}
}

func TestChar_P7_SyncApplicationOptions(t *testing.T) {
	p7FastRetry(t)
	combos := []api.SyncOptions{
		{},
		{Prune: true},
		{Force: true},
		{DryRun: true},
		{Prune: true, Force: true},
		{Prune: true, Force: true, DryRun: true},
	}
	var b strings.Builder
	for i, opts := range combos {
		for _, ns := range []*string{nil, p7Ptr("team-b")} {
			c := p7Case{name: fmt.Sprintf("combo %d ns=%s", i, p7JSON(ns)), handler: p7Reply(200, "{}")}
			b.WriteString(p7Run(t, c, p7SyncCall("payments", ns, opts)))
		}
	}
	preset := api.SyncOptions{AppNamespace: "preset", Prune: true}
	b.WriteString(p7Run(t, p7Case{name: "preset namespace, nil ns", handler: p7Reply(200, "{}")}, p7SyncCall("payments", nil, preset)))
	b.WriteString(p7Run(t, p7Case{name: "preset namespace, ns team-b", handler: p7Reply(200, "{}")}, p7SyncCall("payments", p7Ptr("team-b"), preset)))
	b.WriteString(p7Run(t, p7Case{name: "app name needs escaping", handler: p7Reply(200, "{}")}, p7SyncCall("a b/c", p7Ptr("x y"), api.SyncOptions{})))
	p7Golden(t, "sync_application_options", b.String())
}

func TestChar_P7_SyncApplicationErrors(t *testing.T) {
	p7FastRetry(t)
	call := p7SyncCall("payments", p7Ptr("team-b"), api.SyncOptions{Prune: true, Force: true})
	var b strings.Builder
	b.WriteString("== nil server\n" + call(context.Background(), &ArgoApiServiceImpl{}, nil) + "\n\n")
	b.WriteString(p7Run(t, p7Case{name: "empty app name", handler: p7Reply(200, "{}")}, p7SyncCall("", nil, api.SyncOptions{})))
	b.WriteString(p7RunAll(t, p7ErrorCases(p7OwnTimeout), call))
	b.WriteString(p7Run(t, p7Case{name: "no flags in error context", handler: p7Reply(500, "boom")}, p7SyncCall("payments", nil, api.SyncOptions{})))
	p7Golden(t, "sync_application_errors", b.String())
}

const p7DiffItems = `{"items":[{"group":"apps","kind":"Deployment","namespace":"pay","name":"web","targetState":"t1","liveState":"l1","diff":"d1","hook":true,"normalizedLiveState":"n1","predictedLiveState":"p1"},{"kind":"Service","namespace":"pay","name":"web-svc","targetState":"t2"}]}`

const p7DiffArray = `[{"group":"batch","kind":"Job","namespace":"pay","name":"migrate","liveState":"l3","hook":true}]`

func p7DiffCall(name string, ns *string) p7Call {
	return func(ctx context.Context, svc *ArgoApiServiceImpl, srv *model.Server) string {
		diffs, err := svc.GetResourceDiffs(ctx, srv, name, ns)
		return fmt.Sprintf("call: name=%q ns=%s\nresult: %s\nerror: %s", name, p7JSON(ns), p7JSON(diffs), p7Describe(err))
	}
}

func TestChar_P7_GetResourceDiffs(t *testing.T) {
	p7FastRetry(t)
	call := p7DiffCall("payments", p7Ptr("team-b"))
	var b strings.Builder
	b.WriteString("== nil server\n" + call(context.Background(), &ArgoApiServiceImpl{}, nil) + "\n\n")
	b.WriteString(p7Run(t, p7Case{name: "empty app name", handler: p7Reply(200, "{}")}, p7DiffCall("", nil)))
	b.WriteString(p7Run(t, p7Case{name: "items with ns", handler: p7Reply(200, p7DiffItems)}, call))
	b.WriteString(p7Run(t, p7Case{name: "bare array with nil ns", handler: p7Reply(200, p7DiffArray)}, p7DiffCall("payments", nil)))
	b.WriteString(p7Run(t, p7Case{name: "empty object", handler: p7Reply(200, "{}")}, call))
	b.WriteString(p7RunAll(t, p7ErrorCases(p7CallerDeadline), call))
	p7Golden(t, "get_resource_diffs", b.String())
}

func TestChar_P7_GetAPIVersion(t *testing.T) {
	p7FastRetry(t)
	call := func(ctx context.Context, svc *ArgoApiServiceImpl, srv *model.Server) string {
		v, err := svc.GetAPIVersion(ctx, srv)
		return fmt.Sprintf("result: %q\nerror: %s", v, p7Describe(err))
	}
	var b strings.Builder
	b.WriteString("== nil server\n" + call(context.Background(), &ArgoApiServiceImpl{}, nil) + "\n\n")
	bodies := []p7Case{
		{name: "Version key", handler: p7Reply(200, `{"Version":"v2.9.3+6eba5be","version":"v-lower"}`)},
		{name: "version key only", handler: p7Reply(200, `{"version":"v3.0.1"}`)},
		{name: "empty Version falls back to version", handler: p7Reply(200, `{"Version":"","version":"v3.1.0"}`)},
		{name: "both empty returns raw body", handler: p7Reply(200, `{"Version":"","version":""}`)},
		{name: "number Version returns raw body", handler: p7Reply(200, `{"Version":5}`)},
		{name: "array returns raw body", handler: p7Reply(200, `["v1"]`)},
		{name: "plain text returns raw body", handler: p7Reply(200, "v2.10.0")},
	}
	b.WriteString(p7RunAll(t, bodies, call))
	cases := p7ErrorCases(p7CallerDeadline)
	b.WriteString(p7RunAll(t, cases[:len(cases)-1], call))
	p7Golden(t, "get_api_version", b.String())
}

const p7Tree = `{"nodes":[{"kind":"Deployment","name":"web","namespace":"pay","version":"v1","group":"apps","uid":"u1","status":"Synced","resourceRef":{"kind":"Deployment","name":"web","namespace":"pay","version":"v1","group":"apps","uid":"u1"}}]}`

func p7TreeCall(name, ns string) p7Call {
	return func(ctx context.Context, svc *ArgoApiServiceImpl, srv *model.Server) string {
		tree, err := svc.GetResourceTree(ctx, srv, name, ns)
		return fmt.Sprintf("call: name=%q ns=%q\nresult: %s\nerror: %s", name, ns, p7JSON(tree), p7Describe(err))
	}
}

func TestChar_P7_GetResourceTree(t *testing.T) {
	p7FastRetry(t)
	call := p7TreeCall("payments", "team-b")
	var b strings.Builder
	b.WriteString("== nil server\n" + call(context.Background(), &ArgoApiServiceImpl{}, nil) + "\n\n")
	b.WriteString(p7Run(t, p7Case{name: "empty app name", handler: p7Reply(200, p7Tree)}, p7TreeCall("", "team-b")))
	b.WriteString(p7Run(t, p7Case{name: "success with ns", handler: p7Reply(200, p7Tree)}, call))
	b.WriteString(p7Run(t, p7Case{name: "success without ns", handler: p7Reply(200, p7Tree)}, p7TreeCall("payments", "")))
	b.WriteString(p7RunAll(t, p7ErrorCases(p7OwnTimeout), call))
	p7Golden(t, "get_resource_tree", b.String())
}

type p7LogBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *p7LogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *p7LogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func p7Logs(t *testing.T) *p7LogBuf {
	t.Helper()
	buf := &p7LogBuf{}
	prev := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(buf, cblog.Options{Level: cblog.DebugLevel, Formatter: cblog.JSONFormatter}))
	t.Cleanup(func() { cblog.SetDefault(prev) })
	return buf
}

func (l *p7LogBuf) waitFor(t *testing.T, needle string, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(l.String(), needle) < n {
		if time.Now().After(deadline) {
			t.Fatalf("log never held %d x %q:\n%s", n, needle, l.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (l *p7LogBuf) services(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(l.String()), "\n") {
		var m map[string]any
		if line == "" {
			continue
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if m["component"] == "services" {
			out = append(out, p7LogLine(m))
		}
	}
	sort.Strings(out)
	return out
}

func p7LogLine(m map[string]any) string {
	parts := []string{fmt.Sprint(m["level"]), fmt.Sprint(m["msg"])}
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "level" && k != "msg" && k != "component" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, m[k]))
	}
	return strings.Join(parts, " ")
}

func p7SSE(events ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		for _, ev := range events {
			_, _ = io.WriteString(w, ev)
			w.(http.Flusher).Flush()
		}
	}
}

func p7Feed(feed <-chan string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case ev, ok := <-feed:
				if !ok {
					return
				}
				_, _ = io.WriteString(w, ev)
				w.(http.Flusher).Flush()
			}
		}
	}
}

func p7CutStream(event string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
		_, _ = fmt.Fprintf(rw, "%x\r\n%s\r\n", len(event), event)
		_, _ = rw.WriteString("40\r\npartial")
		_ = rw.Flush()
	}
}

func p7AppEvent(typ, name, ns, sync string) string {
	return fmt.Sprintf("data: {\"result\":{\"type\":%q,\"application\":{\"metadata\":{\"name\":%q,\"namespace\":%q},"+
		"\"spec\":{\"project\":\"shop\",\"destination\":{\"server\":\"https://kubernetes.default.svc\",\"namespace\":\"pay\"}},"+
		"\"status\":{\"sync\":{\"status\":%q},\"health\":{\"status\":\"Healthy\"},"+
		"\"resources\":[{\"kind\":\"Deployment\",\"name\":\"web\",\"namespace\":\"pay\",\"status\":%q}]}}}}\n\n",
		typ, name, ns, sync, sync)
}

func p7FormatEvent(ev ArgoApiEvent) string {
	ns := "<nil>"
	if ev.AppNamespace != nil {
		ns = *ev.AppNamespace
	}
	return fmt.Sprintf("event type=%s appName=%q appNamespace=%s status=%q apps=%s app=%s resources=%s\n  error: %s",
		ev.Type, ev.AppName, ns, ev.Status, p7JSON(ev.Apps), p7JSON(ev.App), p7JSON(ev.Resources), p7Describe(ev.Error))
}

func p7DrainEvents(t *testing.T, ch <-chan ArgoApiEvent) []ArgoApiEvent {
	t.Helper()
	var out []ArgoApiEvent
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-timeout:
			t.Fatalf("event channel never closed after %d events", len(out))
		}
	}
}

func p7EventsText(evs []ArgoApiEvent) string {
	var b strings.Builder
	for _, ev := range evs {
		b.WriteString(p7FormatEvent(ev) + "\n")
	}
	b.WriteString("channel closed\n")
	return b.String()
}

func p7Cancelled(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return ctx
}

func p7WatchCase(t *testing.T, name string, h http.HandlerFunc, opts *api.WatchOptions) string {
	t.Helper()
	var got string
	t.Run(name, func(t *testing.T) {
		logs := p7Logs(t)
		a := p7NewAPI(t, h)
		svc := &ArgoApiServiceImpl{}
		ch, cleanup, err := svc.WatchApplicationsWithOptions(p7Cancelled(t), a.server(), opts)
		if err != nil {
			t.Fatalf("watch start: %v", err)
		}
		evs := p7DrainEvents(t, ch)
		cleanup()
		cleanup()
		got = a.clean("== " + name + "\n" + a.requests() + p7EventsText(evs) +
			"logs:\n  " + strings.Join(logs.services(t), "\n  ") + "\n\n")
	})
	return got
}

func TestChar_P7_WatchApplicationsNilServer(t *testing.T) {
	ch, cleanup, err := (&ArgoApiServiceImpl{}).WatchApplicationsWithOptions(context.Background(), nil, nil)
	got := fmt.Sprintf("chan nil=%v cleanup nil=%v\nerror: %s\n", ch == nil, cleanup == nil, p7Describe(err))
	p7Golden(t, "watch_applications_nil_server", got)
}

func TestChar_P7_WatchApplicationsStreams(t *testing.T) {
	opts := &api.WatchOptions{ResourceVersion: "4242", Fields: []string{"result.type", "result.application.metadata"}, Projects: []string{"shop", "team b"}}
	sequence := p7SSE(
		p7AppEvent("ADDED", "payments", "argocd", "Synced"),
		": keep-alive\n\n",
		p7AppEvent("MODIFIED", "payments", "team-b", "OutOfSync"),
		p7AppEvent("DELETED", "payments", "team-b", "OutOfSync"),
		p7AppEvent("DELETED", "orphan", "", "Synced"),
		p7AppEvent("MODIFIED", "", "argocd", "Synced"),
		"data: {not json\n\n",
	)
	var b strings.Builder
	b.WriteString(p7WatchCase(t, "event sequence then clean end", sequence, opts))
	b.WriteString(p7WatchCase(t, "unexpected EOF after one event", p7CutStream(p7AppEvent("ADDED", "payments", "team-b", "Synced")), nil))
	b.WriteString(p7WatchCase(t, "401 with argocd error body", p7Reply(401, p7ArgoAuthBody), nil))
	b.WriteString(p7WatchCase(t, "403 plain body", p7Reply(403, "permission denied"), nil))
	b.WriteString(p7WatchCase(t, "404 empty body", p7Reply(404, ""), nil))
	b.WriteString(p7WatchCase(t, "500 plain body", p7Reply(500, "boom"), nil))
	b.WriteString(p7WatchCase(t, "502 body that says login", p7Reply(502, "redirecting to login page"), nil))
	p7Golden(t, "watch_applications_streams", b.String())
}

func TestChar_P7_WatchApplicationsCancelWhileBusy(t *testing.T) {
	logs := p7Logs(t)
	var events []string
	for i := 0; i < 300; i++ {
		events = append(events, p7AppEvent("MODIFIED", fmt.Sprintf("app-%03d", i), "argocd", "Synced"))
	}
	a := p7NewAPI(t, p7Feed(p7Fill(events)))
	svc := NewArgoApiService(a.server()).(*ArgoApiServiceImpl)
	ch, cleanup, err := svc.WatchApplicationsWithOptions(p7Cancelled(t), a.server(), nil)
	if err != nil {
		t.Fatalf("watch start: %v", err)
	}
	logs.waitFor(t, "WatchApplications: parsed event", 202)
	p7WaitLen(t, func() int { return len(ch) }, cap(ch))
	cleanup()
	evs := p7DrainEvents(t, ch)
	types := map[string]int{}
	for _, ev := range evs {
		types[ev.Type]++
	}
	msgs := map[string]bool{}
	for _, line := range logs.services(t) {
		msgs[strings.Join(strings.Fields(line)[:3], " ")] = true
	}
	got := fmt.Sprintf("at least 100 events: %v\nonly app-updated: %v\nlog messages: %v\n",
		len(evs) >= 100, len(types) == 1 && types["app-updated"] == len(evs), p7Keys(msgs))
	p7Golden(t, "watch_applications_cancel_while_busy", got)
}

func p7Fill(events []string) <-chan string {
	feed := make(chan string, len(events))
	for _, ev := range events {
		feed <- ev
	}
	return feed
}

func p7WaitLen(t *testing.T, n func() int, want int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for n() < want {
		if time.Now().After(deadline) {
			t.Fatalf("length stayed at %d, want %d", n(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func p7Keys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func p7Receive(t *testing.T, ch <-chan ArgoApiEvent) string {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			return "channel closed"
		}
		return p7FormatEvent(ev)
	case <-time.After(10 * time.Second):
		t.Fatal("no event within 10s")
		return ""
	}
}

func TestChar_P7_WatchApplicationsOlderCleanupCancelsNewerWatch(t *testing.T) {
	feedA, feedB := make(chan string, 4), make(chan string, 4)
	feeds := make(chan chan string, 2)
	feeds <- feedA
	feeds <- feedB
	a := p7NewAPI(t, func(w http.ResponseWriter, r *http.Request) { p7Feed(<-feeds)(w, r) })
	svc := NewArgoApiService(a.server()).(*ArgoApiServiceImpl)
	ctxA, cancelA := context.WithCancel(context.Background())
	t.Cleanup(cancelA)
	chA, cleanupA, _ := svc.WatchApplicationsWithOptions(ctxA, a.server(), nil)
	a.waitHits(t, 1)
	chB, cleanupB, _ := svc.WatchApplicationsWithOptions(p7Cancelled(t), a.server(), &api.WatchOptions{ResourceVersion: "7"})
	a.waitHits(t, 1)
	var b strings.Builder
	cleanupA()
	b.WriteString("after cleanup of watch A, watch B: " + p7EventsText(p7DrainEvents(t, chB)))
	feedA <- p7AppEvent("MODIFIED", "payments", "team-b", "OutOfSync")
	b.WriteString("watch A still delivers: " + p7Receive(t, chA) + "\n")
	cleanupB()
	svc.Cleanup()
	feedA <- p7AppEvent("DELETED", "payments", "argocd", "Synced")
	b.WriteString("after cleanup of B and Cleanup, watch A: " + p7Receive(t, chA) + "\n")
	cancelA()
	b.WriteString("after cancel of A's context: " + p7EventsText(p7DrainEvents(t, chA)))
	p7Golden(t, "watch_applications_older_cleanup", a.clean(a.requests()+b.String()))
}

func TestChar_P7_CleanupStopsWatch(t *testing.T) {
	a := p7NewAPI(t, p7Feed(make(chan string)))
	svc := NewArgoApiService(a.server()).(*ArgoApiServiceImpl)
	ch, _, _ := svc.WatchApplicationsWithOptions(p7Cancelled(t), a.server(), nil)
	a.waitHits(t, 1)
	svc.Cleanup()
	svc.Cleanup()
	p7Golden(t, "cleanup_stops_watch", p7EventsText(p7DrainEvents(t, ch)))
}

func p7TreeEvent(name, status string) string {
	return fmt.Sprintf("data: {\"result\":{\"nodes\":[{\"kind\":\"Deployment\",\"name\":%q,\"namespace\":\"pay\",\"version\":\"v1\",\"group\":\"apps\",\"uid\":\"u-%s\",\"status\":%q,\"resourceRef\":{\"kind\":\"Deployment\",\"name\":%q}}]}}\n\n",
		name, name, status, name)
}

func p7DrainTrees(t *testing.T, ch <-chan *api.ResourceTree) []*api.ResourceTree {
	t.Helper()
	var out []*api.ResourceTree
	timeout := time.After(10 * time.Second)
	for {
		select {
		case tree, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, tree)
		case <-timeout:
			t.Fatalf("tree channel never closed after %d trees", len(out))
		}
	}
}

func p7TreeWatchCase(t *testing.T, name string, h http.HandlerFunc, app, ns string) string {
	t.Helper()
	var got string
	t.Run(name, func(t *testing.T) {
		logs := p7Logs(t)
		a := p7NewAPI(t, h)
		ch, cleanup, err := (&ArgoApiServiceImpl{}).WatchResourceTree(p7Cancelled(t), a.server(), app, ns)
		if err != nil {
			t.Fatalf("watch start: %v", err)
		}
		var b strings.Builder
		for _, tree := range p7DrainTrees(t, ch) {
			b.WriteString("tree: " + p7JSON(tree) + "\n")
		}
		cleanup()
		cleanup()
		got = a.clean("== " + name + "\n" + a.requests() + b.String() + "channel closed\nlogs:\n  " +
			strings.Join(logs.services(t), "\n  ") + "\n\n")
	})
	return got
}

func TestChar_P7_WatchResourceTreeErrors(t *testing.T) {
	var b strings.Builder
	for _, c := range []struct {
		name string
		srv  *model.Server
		app  string
	}{
		{"nil server", nil, "payments"},
		{"empty app name", &model.Server{BaseURL: p7OtherURL}, ""},
	} {
		ch, cleanup, err := (&ArgoApiServiceImpl{}).WatchResourceTree(context.Background(), c.srv, c.app, "team-b")
		fmt.Fprintf(&b, "== %s\nchan nil=%v cleanup nil=%v\nerror: %s\n\n", c.name, ch == nil, cleanup == nil, p7Describe(err))
	}
	p7Golden(t, "watch_resource_tree_errors", b.String())
}

func TestChar_P7_WatchResourceTreeStreams(t *testing.T) {
	sequence := p7SSE(p7TreeEvent("web", "Synced"), ": keep-alive\n\n", "data: {broken\n\n", p7TreeEvent("api", "OutOfSync"))
	var b strings.Builder
	b.WriteString(p7TreeWatchCase(t, "tree sequence then clean end", sequence, "payments", "team-b"))
	b.WriteString(p7TreeWatchCase(t, "no namespace", p7SSE(p7TreeEvent("web", "Synced")), "pay ments", ""))
	b.WriteString(p7TreeWatchCase(t, "unexpected EOF after one tree", p7CutStream(p7TreeEvent("web", "Synced")), "payments", "argocd"))
	b.WriteString(p7TreeWatchCase(t, "401 with argocd error body", p7Reply(401, p7ArgoAuthBody), "payments", "team-b"))
	b.WriteString(p7TreeWatchCase(t, "404 empty body", p7Reply(404, ""), "payments", "team-b"))
	b.WriteString(p7TreeWatchCase(t, "500 plain body", p7Reply(500, "boom"), "payments", "team-b"))
	p7Golden(t, "watch_resource_tree_streams", b.String())
}

func TestChar_P7_WatchResourceTreeCancelWhileBusy(t *testing.T) {
	logs := p7Logs(t)
	var events []string
	for i := 0; i < 100; i++ {
		events = append(events, p7TreeEvent(fmt.Sprintf("web-%03d", i), "Synced"))
	}
	a := p7NewAPI(t, p7Feed(p7Fill(events)))
	svc := NewArgoApiService(a.server()).(*ArgoApiServiceImpl)
	ch, cleanup, err := svc.WatchResourceTree(p7Cancelled(t), a.server(), "payments", "team-b")
	if err != nil {
		t.Fatalf("watch start: %v", err)
	}
	logs.waitFor(t, "\"msg\":\"Sending tree update\"", 66)
	p7WaitLen(t, func() int { return len(ch) }, cap(ch))
	cleanup()
	trees := p7DrainTrees(t, ch)
	logs.waitFor(t, "\"msg\":\"WatchResourceTree error\"", 1)
	msgs := map[string]bool{}
	for _, line := range logs.services(t) {
		if strings.Contains(line, "Forwarding tree event") {
			line = "debug Forwarding tree event"
		}
		msgs[line] = true
	}
	got := fmt.Sprintf("at least 32 trees: %v\nlog lines:\n  %s\n", len(trees) >= 32, strings.Join(p7Keys(msgs), "\n  "))
	p7Golden(t, "watch_resource_tree_cancel_while_busy", got)
}

func TestChar_P7_HasHTTPStatus(t *testing.T) {
	withStatus := func(v any) *apperrors.ArgonautError {
		return apperrors.New(apperrors.ErrorAPI, "X", "x").WithContext("statusCode", v)
	}
	cases := []struct {
		name     string
		err      *apperrors.ArgonautError
		statuses []int
	}{
		{"nil error", nil, []int{401}},
		{"nil context", apperrors.New(apperrors.ErrorAPI, "X", "x"), []int{401}},
		{"no statusCode key", apperrors.New(apperrors.ErrorAPI, "X", "x").WithContext("url", "u"), []int{401}},
		{"int match", withStatus(403), []int{401, 403}},
		{"int no match", withStatus(404), []int{401, 403}},
		{"int64 match", withStatus(int64(401)), []int{401, 403}},
		{"int64 no match", withStatus(int64(500)), []int{401, 403}},
		{"float64 match", withStatus(float64(403)), []int{401, 403}},
		{"float64 truncated match", withStatus(401.9), []int{401, 403}},
		{"float64 no match", withStatus(float64(402)), []int{401, 403}},
		{"string value", withStatus("401"), []int{401, 403}},
		{"int32 value", withStatus(int32(401)), []int{401, 403}},
		{"no statuses", withStatus(401), nil},
	}
	var b strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&b, "%s: %v\n", c.name, hasHTTPStatus(c.err, c.statuses...))
	}
	p7Golden(t, "has_http_status", b.String())
}
