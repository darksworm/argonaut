//go:build e2e && unix

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func waitUntil(t *testing.T, cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func TestSyncSingleApp(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerSync("valid-token")
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfigWithToken(cfgPath, srv.URL, "valid-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("ns default")
	_ = tf.Enter()
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("projects not ready")
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()
	if !tf.WaitForPlain("demo2", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("j")

	_ = tf.Send("s")
	_ = tf.Send("\r")

	if !waitUntil(t, func() bool { return rec.len() == 1 }, 2*time.Second) {
		t.Fatalf("expected 1 sync call, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}
	call := rec.Calls[0]
	if call.Name != "demo2" {
		t.Fatalf("expected sync for 'demo2', got %q", call.Name)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(call.Body), &body); err != nil {
		t.Fatalf("invalid body json: %v", err)
	}
	if v, ok := body["prune"].(bool); !ok || v {
		t.Fatalf("expected prune=false by default in body, got %v", body["prune"])
	}
}

func TestSyncMultipleApps(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerSync("valid-token")
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfigWithToken(cfgPath, srv.URL, "valid-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("ns default")
	_ = tf.Enter()
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("projects not ready")
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()
	if !tf.WaitForPlain("demo2", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send(" ")
	_ = tf.Send("j")
	_ = tf.Send(" ")

	_ = tf.Send("s")
	_ = tf.Send("\r")

	if !waitUntil(t, func() bool { return rec.len() == 2 }, 2*time.Second) {
		t.Fatalf("expected 2 sync calls, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}
	names := map[string]bool{}
	for _, c := range rec.Calls {
		names[c.Name] = true
	}
	if !names["demo"] || !names["demo2"] {
		t.Fatalf("expected sync calls for demo and demo2, got: %+v", names)
	}
}

func TestSyncLastAppShowsCorrectConfirmation(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerSync("valid-token")
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfigWithToken(cfgPath, srv.URL, "valid-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("ns default")
	_ = tf.Enter()
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("projects not ready")
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()
	if !tf.WaitForPlain("demo2", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("j")

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("sync")
	_ = tf.Enter()

	if !tf.WaitForPlain("demo2", 500*time.Millisecond) {
		snapshot := tf.SnapshotPlain()
		if strings.Contains(snapshot, "demo") && !strings.Contains(snapshot, "demo2") {
			t.Fatalf("BUG REPRODUCED: Modal shows 'demo' instead of 'demo2' when last app is selected\nSnapshot:\n%s", snapshot)
		}
		t.Fatalf("Expected sync confirmation modal to show 'demo2', but it's not visible\nSnapshot:\n%s", snapshot)
	}

	_ = tf.Send("\r")

	if !waitUntil(t, func() bool { return rec.len() == 1 }, 2*time.Second) {
		t.Fatalf("expected 1 sync call, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}
	call := rec.Calls[0]
	if call.Name != "demo2" {
		t.Fatalf("BUG CONFIRMED: expected sync for 'demo2', got %q - the wrong app was synced!", call.Name)
	}
}

func TestRollback_WithAppNamespace_PassesNamespaceToAPI(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	var mu sync.Mutex
	var capturedRollbackURI string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
			{"metadata":{"name":"my-app","namespace":"team-b"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}
		]`, "1000")))
	})
	mux.HandleFunc("/api/v1/applications/my-app", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"metadata":{"name":"my-app","namespace":"team-b"},
			"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},
			"status":{
				"sync":{"status":"Synced","revision":"abcdef1234567890"},
				"health":{"status":"Healthy"},
				"history":[{"id":1,"revision":"abcdef1234567890","deployedAt":"2024-01-15T10:00:00Z"}]
			}
		}`))
	})
	mux.HandleFunc("/api/v1/applications/my-app/revisions/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"author":"Test User","date":"2024-01-15T10:00:00Z","message":"Test commit"}`))
	})
	mux.HandleFunc("/api/v1/applications/my-app/rollback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		capturedRollbackURI = r.URL.RequestURI()
		mu.Unlock()
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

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

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()

	if !tf.WaitForPlain("my-app", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("my-app not visible in apps view")
	}

	_ = tf.Send("R")

	if !tf.WaitForPlain("Deployment history", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("rollback history view did not appear")
	}

	_ = tf.Send("\r")
	if !tf.WaitForPlain("Redeploy my-app?", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("confirmation modal did not offer to redeploy the newest entry, which is the current deployment")
	}

	_ = tf.Send("\x1b")
	if !tf.WaitForPlain("d: diff", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("esc did not return to the history list")
	}

	_ = tf.Send("\r")
	if !tf.WaitForPlain("Redeploy my-app?", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("confirmation modal did not reappear")
	}
	const fromThePreselectedCancelToTheAction = "h"
	_ = tf.Send(fromThePreselectedCancelToTheAction)
	_ = tf.Send("\r")

	if !waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return capturedRollbackURI != ""
	}, 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("no rollback API call was made")
	}

	mu.Lock()
	uri := capturedRollbackURI
	mu.Unlock()

	if !strings.Contains(uri, "appNamespace=team-b") {
		t.Errorf("expected rollback URL to contain 'appNamespace=team-b', got: %q", uri)
	}
}

func TestSyncSingleApp_WithNamespace_PassesNamespaceToAPI(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	var mu sync.Mutex
	var capturedReqURI string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
			{"metadata":{"name":"my-app","namespace":"team-b"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}
		]`, "1000")))
	})
	mux.HandleFunc("/api/v1/applications/my-app/sync", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		capturedReqURI = r.URL.RequestURI()
		mu.Unlock()
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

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

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()

	if !tf.WaitForPlain("my-app", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("my-app not visible in apps view")
	}

	_ = tf.Send("s")

	if !tf.WaitForPlain("my-app", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("sync confirmation modal did not appear")
	}

	_ = tf.Send("\r")

	if !waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return capturedReqURI != ""
	}, 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("no sync API call was made")
	}

	mu.Lock()
	uri := capturedReqURI
	mu.Unlock()

	if !strings.Contains(uri, "appNamespace=team-b") {
		t.Errorf("expected sync URL to contain 'appNamespace=team-b', got: %q", uri)
	}
}
