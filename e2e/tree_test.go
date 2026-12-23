//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTreeViewOpensAndReturns(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServer()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("application root not shown")
	}
	if !tf.WaitForPlain("Deployment [", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("deployment node not shown")
	}

	_ = tf.Send("q")
	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not return to main view")
	}
}

func MockArgoServerWithRichTree() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"nginx-deployment","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced","health":{"status":"Healthy"}},
			{"kind":"ReplicaSet","name":"nginx-rs-abc123","namespace":"default","version":"v1","group":"apps","uid":"rs-1","status":"Synced","health":{"status":"Healthy"},"parentRefs":[{"uid":"dep-1","kind":"Deployment","name":"nginx-deployment","namespace":"default","group":"apps","version":"v1"}]},
			{"kind":"Pod","name":"nginx-pod-xyz789","namespace":"default","version":"v1","uid":"pod-1","status":"Running","health":{"status":"Healthy"},"parentRefs":[{"uid":"rs-1","kind":"ReplicaSet","name":"nginx-rs-abc123","namespace":"default","group":"apps","version":"v1"}]},
			{"kind":"Service","name":"nginx-service","namespace":"default","version":"v1","uid":"svc-1","status":"Synced","health":{"status":"Healthy"}},
			{"kind":"ConfigMap","name":"nginx-config","namespace":"default","version":"v1","uid":"cm-1","status":"Synced"}
		]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func TestTreeViewFilter(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithRichTree()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("application root not shown")
	}

	if !tf.WaitForPlain("Deployment [", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("deployment not shown")
	}
	if !tf.WaitForPlain("Service [", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("service not shown")
	}

	if err := tf.OpenSearch(); err != nil {
		t.Log(tf.SnapshotPlain())
		t.Fatal(err)
	}

	const keystrokeRendersBeforeTheNext = 20 * time.Millisecond
	for _, c := range "pod" {
		_ = tf.Send(string(c))
		time.Sleep(keystrokeRendersBeforeTheNext)
	}
	_ = tf.Enter()

	hasPodHighlight := func(raw string) bool {
		for _, line := range strings.Split(raw, "\n") {
			yellow := strings.Contains(line, "48;2;224;175;104") ||
				strings.Contains(line, "48;5;179") ||
				strings.Contains(line, "[103m")
			if yellow && strings.Contains(line, "Pod") && strings.Contains(line, "nginx-pod") {
				return true
			}
		}
		return false
	}
	if !waitUntil(t, func() bool {
		return strings.Contains(tf.SnapshotPlain(), "matches") && hasPodHighlight(tf.Snapshot())
	}, 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("match count or Pod highlight not observed within 3s")
	}

	rawSnap := tf.Snapshot()

	var podLineHighlighted bool
	var serviceLineHighlighted bool
	for _, line := range strings.Split(rawSnap, "\n") {
		hasYellowBG := strings.Contains(line, "48;2;224;175;104") ||
			strings.Contains(line, "48;5;179") ||
			strings.Contains(line, "[103m")

		if strings.Contains(line, "Pod") && strings.Contains(line, "nginx-pod") && hasYellowBG {
			podLineHighlighted = true
		}
		if strings.Contains(line, "Service") && strings.Contains(line, "nginx-service") && hasYellowBG {
			serviceLineHighlighted = true
		}
	}

	if !podLineHighlighted {
		t.Log("Raw snapshot excerpt (looking for Pod highlight):")
		t.Log(rawSnap[max(0, len(rawSnap)-2000):])
		t.Fatal("Pod row should have yellow background highlight")
	}

	if serviceLineHighlighted {
		t.Fatal("Service should NOT be highlighted - it doesn't match 'pod'")
	}

	_ = tf.Send("n")

	_ = tf.Send("q")
	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not return to main view")
	}
}

func TestTreeViewFilterNoMatches(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithRichTree()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("application root not shown")
	}

	if err := tf.OpenSearch(); err != nil {
		t.Fatal(err)
	}

	_ = tf.Send("nonexistent")
	_ = tf.Enter()

	if !tf.WaitForPlain("no matches", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("'no matches' not shown in status")
	}

	_ = tf.Send("q")
	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("did not return to main view")
	}
}

func MockArgoServerWithResourceSyncStatus() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},"resources":[{"group":"apps","kind":"Deployment","name":"nginx-deployment","namespace":"default","status":"OutOfSync","version":"v1"},{"group":"","kind":"Service","name":"nginx-service","namespace":"default","status":"Synced","version":"v1"}]}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications/demo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},"resources":[{"group":"apps","kind":"Deployment","name":"nginx-deployment","namespace":"default","status":"OutOfSync","version":"v1"},{"group":"","kind":"Service","name":"nginx-service","namespace":"default","status":"Synced","version":"v1"}]}}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"nginx-deployment","namespace":"default","version":"v1","group":"apps","uid":"dep-1","health":{"status":"Healthy"}},
			{"kind":"Service","name":"nginx-service","namespace":"default","version":"v1","uid":"svc-1","health":{"status":"Healthy"}}
		]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")

		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},"resources":[{"group":"apps","kind":"Deployment","name":"nginx-deployment","namespace":"default","status":"OutOfSync","version":"v1"},{"group":"","kind":"Service","name":"nginx-service","namespace":"default","status":"Synced","version":"v1"}]}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}

		const boundedSoThatServerCloseReturns = 500 * time.Millisecond
		select {
		case <-r.Context().Done():
		case <-time.After(boundedSoThatServerCloseReturns):
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func TestTreeViewResourceSyncStatus(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResourceSyncStatus()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("application root not shown")
	}

	if !tf.WaitForPlain("Deployment [default/nginx-deployment] (Healthy, OutOfSync)", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("Deployment sync status not shown correctly")
	}

	if !tf.WaitForPlain("Service [default/nginx-service] (Healthy, Synced)", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("Service sync status not shown correctly")
	}

	_ = tf.Send("q")
	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not return to main view")
	}
}

func TestTreeViewFilterEscapeClearsFilter(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithRichTree()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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

	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("application root not shown")
	}

	if err := tf.OpenSearch(); err != nil {
		t.Fatal(err)
	}
	for _, c := range "pod" {
		_ = tf.Send(string(c))
		time.Sleep(20 * time.Millisecond)
	}

	if !tf.WaitForScreen("match", 2*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("real-time filter indicator did not appear before Escape")
	}

	_ = tf.Escape()

	if !waitUntil(t, func() bool {
		s := tf.Screen()
		return !strings.Contains(s, "matches") && !strings.Contains(s, "no match")
	}, 2*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("filter indicator still visible after Escape — filter was not cleared")
	}

	_ = tf.Send("q")
	if !tf.WaitForPlain("cluster-a", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not return to main view - escape may not have closed search")
	}
}

func TestAppOfApps_ChildAppEnter_NavigatesToChildApp(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithAppOfApps()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources parent-app")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [parent-app]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("parent-app tree view not loaded")
	}

	_ = tf.Send("j")
	const cursorRendersBeforeEnter = 50 * time.Millisecond
	time.Sleep(cursorRendersBeforeEnter)
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [child-app]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not navigate to child-app tree view after pressing Enter on child Application node")
	}
	if !tf.WaitForPlain("child-deploy", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("child-app's Deployment not visible in child app tree view")
	}

	_ = tf.Escape()
	if !tf.WaitForPlain("Application [parent-app]", 5*time.Second) {
		snapshot := tf.SnapshotPlain()
		if strings.Contains(snapshot, "cluster-a") {
			t.Log(snapshot)
			t.Fatal("Escape went back to apps list instead of parent-app tree view")
		}
		t.Log(snapshot)
		t.Fatal("did not return to parent-app tree view after Escape")
	}
}

func TestAppOfApps_EscapeFromChildApp_ReturnsToParentTree(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithAppOfApps()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources parent-app")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [parent-app]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("parent-app tree not loaded")
	}

	_ = tf.Send("j")
	time.Sleep(50 * time.Millisecond)
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [child-app]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("child-app tree not loaded")
	}

	_ = tf.Escape()

	if !tf.WaitForPlain("Application [parent-app]", 5*time.Second) {
		snapshot := tf.SnapshotPlain()
		if strings.Contains(snapshot, "cluster-a") {
			t.Log(snapshot)
			t.Fatal("Escape went to apps list instead of parent-app tree")
		}
		t.Log(snapshot)
		t.Fatal("did not return to parent-app tree after Escape")
	}
}

func TestTreeView_EscapeFromRegularApp_ReturnsToAppsView(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithSyncedResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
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
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("demo tree not loaded")
	}

	_ = tf.Escape()

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("Escape did not return to apps view from a regular tree")
	}
}
