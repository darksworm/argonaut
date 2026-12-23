//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func serveTwoAppsNamedWeb(t *testing.T) (*httptest.Server, *terminateRecorder) {
	t.Helper()
	rec := &terminateRecorder{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse("["+strings.Join([]string{
			appWithOperationPhase("app-01", "argocd", "Succeeded"),
			appWithOperationPhase("web", "team-a", "Succeeded"),
			appWithOperationPhase("web", "team-b", "Succeeded"),
		}, ",")+"]", "1000")))
	})
	mux.HandleFunc("POST /api/v1/applications/{name}/sync", func(w http.ResponseWriter, r *http.Request) {
		rec.add(r.URL.RequestURI())
		_, _ = w.Write([]byte("{}"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, rec
}

func TestSyncCheckedApps_LeavesTheSameNameNeighbourAlone(t *testing.T) {
	t.Parallel()
	srv, rec := serveTwoAppsNamedWeb(t)
	tf := startAppsViewOf(t, srv)

	for _, key := range []string{" ", "j", "j", " ", "s"} {
		_ = tf.Send(key)
	}
	if !tf.WaitForScreen("2 application(s)", 5*time.Second) {
		t.Fatalf("no sync dialog for 2 applications\n%s", tf.Screen())
	}
	_ = tf.Send("y")

	want := []string{
		"/api/v1/applications/app-01/sync?appNamespace=argocd",
		"/api/v1/applications/web/sync?appNamespace=team-b",
	}
	if !waitUntil(t, func() bool { return len(rec.sent()) >= len(want) }, 5*time.Second) {
		t.Fatalf("sync requests %v, want %v", rec.sent(), want)
	}
	got := rec.sent()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("sync requests %v, want %v", got, want)
	}
}
