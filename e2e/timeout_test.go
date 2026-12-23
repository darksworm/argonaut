//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func MockArgoServerSlow(appDelay time.Duration) (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(appDelay):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func TestConfiguredTimeoutRespected(t *testing.T) {
	t.Parallel()

	const betweenTheShortAndTheSufficientTimeout = 250 * time.Millisecond
	srv, err := MockArgoServerSlow(betweenTheShortAndTheSufficientTimeout)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	t.Run("short timeout causes error", func(t *testing.T) {
		t.Parallel()
		tf := NewTUITest(t)
		t.Cleanup(tf.Cleanup)
		tf.requestTimeout = "50ms"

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

		if !tf.WaitForPlain("timed out", 3*time.Second) {
			snap := tf.SnapshotPlain()
			if !strings.Contains(snap, "Error") && !strings.Contains(snap, "error") {
				t.Log("Snapshot:", snap)
				t.Fatal("expected `timed out` or another error with 50ms request_timeout and 250ms server delay")
			}
		}

		snap := tf.SnapshotPlain()
		if strings.Contains(snap, "after 10s") || strings.Contains(snap, "after 5s") {
			t.Log("Snapshot:", snap)
			t.Fatal("error message shows hardcoded timeout instead of configured 50ms")
		}
	})

	t.Run("sufficient timeout loads apps", func(t *testing.T) {
		t.Parallel()
		tf := NewTUITest(t)
		t.Cleanup(tf.Cleanup)
		tf.requestTimeout = "1s"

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

		if !tf.WaitForPlain("cluster-a", 3*time.Second) {
			snap := tf.SnapshotPlain()
			t.Log("Snapshot:", snap)
			t.Fatal("expected apps to load with 1s timeout")
		}
	})
}
