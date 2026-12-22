//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const loginDemoApp = `{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}`

type loginServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
}

func newLoginServer(t *testing.T, statusForApps func(*http.Request) int) *loginServer {
	t.Helper()
	srv := &loginServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications", loginGuard(statusForApps, func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(wrapListResponse("["+loginDemoApp+"]", "1000")))
	}))
	mux.HandleFunc("/api/v1/stream/applications", loginGuard(statusForApps, func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":` + loginDemoApp + `}}`)))
	}))
	srv.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.record(r)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func loginGuard(statusFor func(*http.Request) int, serve func(http.ResponseWriter)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status := statusFor(r); status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"unauthorized","message":"unauthorized"}`))
			return
		}
		serve(w)
	}
}

func (srv *loginServer) record(r *http.Request) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	srv.requests = append(srv.requests, r.Clone(r.Context()))
}

func (srv *loginServer) recorded(pathPrefix string) []*http.Request {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	var matching []*http.Request
	for _, r := range srv.requests {
		if strings.HasPrefix(r.URL.Path, pathPrefix) {
			matching = append(matching, r)
		}
	}
	return matching
}

func acceptEveryone(*http.Request) int { return http.StatusOK }

func requireAppsLoaded(t *testing.T, tf *TUITestFramework) {
	t.Helper()
	const clusterOfTheDemoApp = "cluster-a"
	if !tf.WaitForScreen(clusterOfTheDemoApp, 10*time.Second) {
		t.Fatalf("apps did not load:\n%s", tf.Screen())
	}
}

func TestServerWithoutAuthLoadsWithNoTokenAndNoAuthorizationHeader(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptEveryone)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	config := "current-context: local\ncontexts:\n  - name: local\n    server: " + srv.URL + "\nservers:\n  - server: " + srv.URL + "\n"
	if err := os.WriteFile(cfgPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatal(err)
	}
	requireAppsLoaded(t, tf)
	if !waitUntil(t, func() bool { return len(srv.recorded("/api/v1/stream/applications")) > 0 }, 5*time.Second) {
		t.Fatal("the app watch did not start")
	}
	for _, r := range srv.recorded("/") {
		if values, sent := r.Header["Authorization"]; sent {
			t.Errorf("%s sent Authorization %q", r.URL.Path, values)
		}
	}
}
