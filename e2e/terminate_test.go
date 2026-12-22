//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type terminateRecorder struct {
	mu   sync.Mutex
	uris []string
}

func (r *terminateRecorder) add(uri string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.uris = append(r.uris, uri)
}

func (r *terminateRecorder) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.uris)
}

func serveTwoRunningSyncsAndOneFinished(t *testing.T) (*httptest.Server, *terminateRecorder) {
	t.Helper()
	rec := &terminateRecorder{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse("["+strings.Join([]string{
			appWithOperationPhase("app-01", "argocd", "Running"),
			appWithOperationPhase("app-02", "argocd", "Succeeded"),
			appWithOperationPhase("app-03", "team-b", "Running"),
		}, ",")+"]", "1000")))
	})
	mux.HandleFunc("DELETE /api/v1/applications/{name}/operation", func(w http.ResponseWriter, r *http.Request) {
		rec.add(r.URL.RequestURI())
		_, _ = w.Write([]byte("{}"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, rec
}

func appWithOperationPhase(name, namespace, phase string) string {
	return `{"metadata":{"name":"` + name + `","namespace":"` + namespace + `"},` +
		`"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},` +
		`"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},` +
		`"operationState":{"phase":"` + phase + `","startedAt":"2026-01-02T03:04:05Z"}}}`
}

func startAppsViewOf(t *testing.T, srv *httptest.Server) *TUITestFramework {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}
	navigateToApps(t, tf)
	return tf
}

func TestTerminate_StopsTheRunningSyncsOfAllCheckedApps(t *testing.T) {
	t.Parallel()
	srv, rec := serveTwoRunningSyncsAndOneFinished(t)
	tf := startAppsViewOf(t, srv)

	for _, key := range []string{" ", "j", " ", "j", " ", "t"} {
		_ = tf.Send(key)
	}
	if !tf.WaitForScreen("applications?", 5*time.Second) || !strings.Contains(strings.Join(strings.Fields(tf.Screen()), " "), "2 of 3") {
		t.Fatalf("no dialog for 2 of 3 applications\n%s", tf.Screen())
	}
	_ = tf.Send("y")
	if !tf.WaitForScreen("Terminating 2 syncs", 5*time.Second) {
		t.Fatalf("no footer notice for 2 syncs\n%s", tf.Screen())
	}

	want := []string{
		"/api/v1/applications/app-01/operation?appNamespace=argocd",
		"/api/v1/applications/app-03/operation?appNamespace=team-b",
	}
	if got := rec.sent(); !slices.Equal(got, want) {
		t.Errorf("DELETE requests %v, want %v", got, want)
	}
}
