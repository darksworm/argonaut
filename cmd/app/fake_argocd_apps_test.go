package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

var argoCDListAllowlist = []string{
	"metadata.name", "metadata.namespace", "metadata.annotations", "metadata.labels",
	"metadata.creationTimestamp", "metadata.deletionTimestamp",
	"spec",
	"status.summary", "status.sync.status", "status.sync.revision", "status.health", "status.resources",
	"status.operationState.phase", "status.operationState.startedAt", "status.operationState.finishedAt",
}

type fakeArgoCDApps struct {
	apps        []map[string]any
	failReads   bool
	patchFails  int
	patchBodies []string
	slowReads   time.Duration
	mu          sync.Mutex
	requests    []string
	reading     int
	maxReading  int
}

func startFakeArgoCDApps(t *testing.T, apps ...string) (*fakeArgoCDApps, string) {
	t.Helper()
	f := &fakeArgoCDApps{}
	for _, raw := range apps {
		var app map[string]any
		if err := json.Unmarshal([]byte(raw), &app); err != nil {
			t.Fatalf("fixture %s: %v", raw, err)
		}
		f.apps = append(f.apps, app)
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeArgoCDApps) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+strings.SplitN(r.URL.RequestURI(), "?fields=", 2)[0])
	f.mu.Unlock()
	if r.URL.Path == "/api/v1/applications" {
		f.serveList(w, r)
		return
	}
	if r.Method == http.MethodPatch {
		f.servePatch(w, r)
		return
	}
	f.countReader(1)
	defer f.countReader(-1)
	time.Sleep(f.slowReads)
	app := f.find(strings.TrimPrefix(r.URL.Path, "/api/v1/applications/"), r.URL.Query().Get("appNamespace"))
	if app == nil || f.failReads {
		http.Error(w, `{"error":"permission denied","code":7}`, http.StatusForbidden)
		return
	}
	_ = json.NewEncoder(w).Encode(app)
}

func (f *fakeArgoCDApps) servePatch(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.patchBodies = append(f.patchBodies, string(body))
	if f.patchFails != 0 {
		http.Error(w, `{"error":"permission denied","code":7}`, f.patchFails)
		return
	}
	_, _ = io.WriteString(w, "{}")
}

func (f *fakeArgoCDApps) patches() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.patchBodies...)
}

func (f *fakeArgoCDApps) serveList(w http.ResponseWriter, r *http.Request) {
	items := make([]any, 0, len(f.apps))
	for _, app := range f.apps {
		items = append(items, projectLikeArgoCD(app, strings.Split(r.URL.Query().Get("fields"), ",")))
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]any{"resourceVersion": "7"}, "items": items})
}

func projectLikeArgoCD(app map[string]any, requested []string) map[string]any {
	projected := map[string]any{}
	for _, field := range requested {
		copyAllowedField(projected, app, strings.TrimPrefix(field, "items."))
	}
	return projected
}

func copyAllowedField(dst, src map[string]any, field string) {
	for _, allowed := range argoCDListAllowlist {
		if allowed == field {
			copyPath(dst, src, strings.Split(field, "."))
		}
	}
}

func copyPath(dst, src map[string]any, path []string) {
	value, ok := src[path[0]]
	if !ok {
		return
	}
	if len(path) == 1 {
		dst[path[0]] = value
		return
	}
	child, ok := dst[path[0]].(map[string]any)
	if !ok {
		child = map[string]any{}
		dst[path[0]] = child
	}
	copyPath(child, value.(map[string]any), path[1:])
}

func (f *fakeArgoCDApps) find(name, namespace string) map[string]any {
	for _, app := range f.apps {
		metadata := app["metadata"].(map[string]any)
		if metadata["name"] == name && metadata["namespace"] == namespace {
			return app
		}
	}
	return nil
}

func (f *fakeArgoCDApps) countReader(change int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reading += change
	f.maxReading = max(f.maxReading, f.reading)
}

func (f *fakeArgoCDApps) readingNow() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reading
}

func (f *fakeArgoCDApps) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func fakeRunningApp(name, namespace, message string) string {
	return fmt.Sprintf(`{"metadata":{"name":%q,"namespace":%q},"spec":{},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},
		"operationState":{"phase":"Running","startedAt":"2026-12-22T09:00:00Z","message":%q,"operation":{"sync":{"prune":true}}}}}`, name, namespace, message)
}
