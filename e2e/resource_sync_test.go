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

type ResourceSyncCall struct {
	AppName   string
	Body      string
	Resources []map[string]interface{}
}

type ResourceSyncRecorder struct {
	mu    sync.Mutex
	Calls []ResourceSyncCall
}

func (r *ResourceSyncRecorder) add(call ResourceSyncCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Calls = append(r.Calls, call)
}

func (r *ResourceSyncRecorder) len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.Calls)
}

func (r *ResourceSyncRecorder) getCall(i int) ResourceSyncCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < len(r.Calls) {
		return r.Calls[i]
	}
	return ResourceSyncCall{}
}

func MockArgoServerForResourceSync(validToken string) (*httptest.Server, *ResourceSyncRecorder, error) {
	rec := &ResourceSyncRecorder{}
	mux := http.NewServeMux()

	requireAuth := func(w http.ResponseWriter, r *http.Request) bool {
		got := r.Header.Get("Authorization")
		if got != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return false
		}
		return true
	}

	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})

	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})

	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
			{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},"resources":[
				{"group":"apps","version":"v1","kind":"Deployment","namespace":"default","name":"nginx-deployment","status":"OutOfSync","health":{"status":"Healthy"}},
				{"group":"","version":"v1","kind":"Service","namespace":"default","name":"nginx-service","status":"Synced","health":{"status":"Healthy"}}
			]}}
		]`, "1000")))
	})

	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"nodes": [
				{
					"group": "apps",
					"version": "v1",
					"kind": "Deployment",
					"namespace": "default",
					"name": "nginx-deployment",
					"uid": "uid-deployment-1",
					"health": {"status": "Healthy"},
					"resourceRef": {"group": "apps", "version": "v1", "kind": "Deployment", "namespace": "default", "name": "nginx-deployment", "uid": "uid-deployment-1"}
				},
				{
					"group": "",
					"version": "v1",
					"kind": "Service",
					"namespace": "default",
					"name": "nginx-service",
					"uid": "uid-service-1",
					"health": {"status": "Healthy"},
					"resourceRef": {"group": "", "version": "v1", "kind": "Service", "namespace": "default", "name": "nginx-service", "uid": "uid-service-1"}
				}
			]
		}`))
	})

	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	})

	mux.HandleFunc("/api/v1/applications/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if !requireAuth(w, r) {
			return
		}
		p := r.URL.Path
		if !strings.HasSuffix(p, "/sync") {
			http.NotFound(w, r)
			return
		}
		segs := strings.Split(p, "/")
		if len(segs) < 6 {
			http.NotFound(w, r)
			return
		}
		appName := segs[4]
		body, _ := io.ReadAll(r.Body)

		var bodyMap map[string]interface{}
		var resources []map[string]interface{}
		if err := json.Unmarshal(body, &bodyMap); err == nil {
			if res, ok := bodyMap["resources"].([]interface{}); ok {
				for _, r := range res {
					if rm, ok := r.(map[string]interface{}); ok {
						resources = append(resources, rm)
					}
				}
			}
		}

		rec.add(ResourceSyncCall{
			AppName:   appName,
			Body:      string(body),
			Resources: resources,
		})
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})

	srv := httptest.NewServer(mux)
	return srv, rec, nil
}

func TestResourceSync_SingleResource(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerForResourceSync("valid-token")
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
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("r")
	if !tf.WaitForPlain("Deployment", 3*time.Second) {
		t.Fatalf("tree view not loaded\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("j")

	_ = tf.Send("s")

	if !tf.WaitForPlain("Sync", 2*time.Second) {
		t.Fatalf("sync modal not shown\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("y")

	if !waitUntil(t, func() bool { return rec.len() >= 1 }, 3*time.Second) {
		t.Fatalf("expected at least 1 sync call, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}

	call := rec.getCall(0)
	if call.AppName != "demo" {
		t.Fatalf("expected sync for 'demo', got %q", call.AppName)
	}

	if len(call.Resources) != 1 {
		t.Fatalf("expected 1 resource in sync request, got %d. Body: %s", len(call.Resources), call.Body)
	}

	res := call.Resources[0]
	if res["kind"] != "Deployment" {
		t.Fatalf("expected kind=Deployment, got %v", res["kind"])
	}
	if res["name"] != "nginx-deployment" {
		t.Fatalf("expected name=nginx-deployment, got %v", res["name"])
	}
}

func TestResourceSync_Cancel(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerForResourceSync("valid-token")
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
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("r")
	if !tf.WaitForPlain("Deployment", 3*time.Second) {
		t.Fatalf("tree view not loaded\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("j")

	_ = tf.Send("s")

	const modalTitleUnlikeTheOutOfSyncBadge = "Sync Deployment"
	if !tf.WaitForScreen(modalTitleUnlikeTheOutOfSyncBadge, 2*time.Second) {
		t.Fatalf("sync modal not shown\n%s", tf.Screen())
	}

	_ = tf.Send("\x1bz")
	if !tf.WaitForPlain("Application [demo]", 1*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not return to tree view after escape")
	}
	if rec.len() != 0 {
		t.Fatalf("expected 0 sync calls after cancel, got %d", rec.len())
	}
}

func TestResourceSync_WithPrune(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerForResourceSync("valid-token")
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
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("r")
	if !tf.WaitForPlain("Deployment", 3*time.Second) {
		t.Fatalf("tree view not loaded\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("j")
	_ = tf.Send("s")

	if !tf.WaitForPlain("Sync", 2*time.Second) {
		t.Fatalf("sync modal not shown\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("p")

	_ = tf.Send("y")

	if !waitUntil(t, func() bool { return rec.len() >= 1 }, 3*time.Second) {
		t.Fatalf("expected sync call, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}

	call := rec.getCall(0)

	var body map[string]interface{}
	if err := json.Unmarshal([]byte(call.Body), &body); err != nil {
		t.Fatalf("invalid body json: %v", err)
	}
	if prune, ok := body["prune"].(bool); !ok || !prune {
		t.Fatalf("expected prune=true in body, got %v. Body: %s", body["prune"], call.Body)
	}
}

func TestResourceSync_AppNodeFullSync(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerForResourceSync("valid-token")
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
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("r")
	if !tf.WaitForPlain("Deployment", 3*time.Second) {
		t.Fatalf("tree view not loaded\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("s")

	if !tf.WaitForPlain("Sync argocd/demo?", 2*time.Second) {
		t.Fatalf("app sync modal not shown\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("\r")

	if !waitUntil(t, func() bool { return rec.len() >= 1 }, 3*time.Second) {
		t.Fatalf("expected sync call, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}

	call := rec.getCall(0)

	var body map[string]interface{}
	if err := json.Unmarshal([]byte(call.Body), &body); err != nil {
		t.Fatalf("invalid body json: %v", err)
	}
	if _, hasResources := body["resources"]; hasResources {
		t.Fatalf("expected full app sync without resources array, but got resources: %s", call.Body)
	}
}

func MockArgoServerForResourceSyncError(validToken string, errorCode int, errorMessage string) (*httptest.Server, error) {
	mux := http.NewServeMux()

	requireAuth := func(w http.ResponseWriter, r *http.Request) bool {
		got := r.Header.Get("Authorization")
		if got != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return false
		}
		return true
	}

	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})

	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})

	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
			{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},"resources":[
				{"group":"apps","version":"v1","kind":"Deployment","namespace":"default","name":"nginx-deployment","status":"OutOfSync","health":{"status":"Healthy"}}
			]}}
		]`, "1000")))
	})

	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"nodes": [
				{
					"group": "apps",
					"version": "v1",
					"kind": "Deployment",
					"namespace": "default",
					"name": "nginx-deployment",
					"uid": "uid-deployment-1",
					"health": {"status": "Healthy"},
					"resourceRef": {"group": "apps", "version": "v1", "kind": "Deployment", "namespace": "default", "name": "nginx-deployment", "uid": "uid-deployment-1"}
				}
			]
		}`))
	})

	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	})

	mux.HandleFunc("/api/v1/applications/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if !requireAuth(w, r) {
			return
		}
		p := r.URL.Path
		if !strings.HasSuffix(p, "/sync") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(errorCode)
		errResp := map[string]interface{}{
			"code":    errorCode,
			"error":   "sync_failed",
			"message": errorMessage,
		}
		resp, _ := json.Marshal(errResp)
		_, _ = w.Write(resp)
	})

	srv := httptest.NewServer(mux)
	return srv, nil
}

func TestResourceSync_ErrorDisplayed(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	errorMessage := "permission denied: applications, sync, demo/demo, sub: proj:demo:admin, iat: 2024-01-01"
	srv, err := MockArgoServerForResourceSyncError("valid-token", 403, errorMessage)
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
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("r")
	if !tf.WaitForPlain("Deployment", 3*time.Second) {
		t.Fatalf("tree view not loaded\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("j")

	_ = tf.Send("s")

	if !tf.WaitForPlain("Sync", 2*time.Second) {
		t.Fatalf("sync modal not shown\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("y")

	if !tf.WaitForPlain("permission denied", 3*time.Second) {
		snapshot := tf.SnapshotPlain()
		if !strings.Contains(snapshot, "Error") {
			t.Fatalf("expected error to be displayed, but no error visible\n%s", snapshot)
		}
		t.Fatalf("expected 'permission denied' in error message\n%s", snapshot)
	}

	snapshot := tf.SnapshotPlain()
	if !strings.Contains(snapshot, "applications, sync") {
		t.Fatalf("expected full ArgoCD error details in modal\n%s", snapshot)
	}

	_ = tf.Send("\x1b")
	t.Log("Successfully verified: ArgoCD error message was parsed and displayed to user")
}

func TestResourceSync_CommandInTreeView(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, rec, err := MockArgoServerForResourceSync("valid-token")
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
	if !tf.WaitForPlain("demo", 3*time.Second) {
		t.Fatal("apps not ready")
	}

	_ = tf.Send("r")
	if !tf.WaitForPlain("Deployment", 3*time.Second) {
		t.Fatalf("tree view not loaded\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("j")

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("sync")
	_ = tf.Enter()

	if !tf.WaitForPlain("Sync", 2*time.Second) {
		t.Fatalf(":sync command did not show sync modal in tree view\n%s", tf.SnapshotPlain())
	}

	_ = tf.Send("y")

	if !waitUntil(t, func() bool { return rec.len() >= 1 }, 3*time.Second) {
		t.Fatalf("expected at least 1 sync call, got %d\n%s", rec.len(), tf.SnapshotPlain())
	}

	call := rec.getCall(0)
	if call.AppName != "demo" {
		t.Fatalf("expected sync for 'demo', got %q", call.AppName)
	}

	if len(call.Resources) != 1 {
		t.Fatalf("expected 1 resource in sync request (resource-level sync), got %d. Body: %s", len(call.Resources), call.Body)
	}

	res := call.Resources[0]
	if res["kind"] != "Deployment" {
		t.Fatalf("expected kind=Deployment, got %v", res["kind"])
	}
	if res["name"] != "nginx-deployment" {
		t.Fatalf("expected name=nginx-deployment, got %v", res["name"])
	}
}
