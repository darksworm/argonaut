//go:build e2e && unix

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func MockArgoServerWithResourceDiffs() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"demo-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"OutOfSync"},
			{"kind":"ConfigMap","name":"demo-config","namespace":"default","version":"v1","group":"","uid":"cm-1","status":"Synced"}
		]}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		deployLive := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"demo-deploy","namespace":"default"},"spec":{"replicas":1}}`
		deployDesired := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"demo-deploy","namespace":"default"},"spec":{"replicas":3}}`
		cmLive := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo-config","namespace":"default"},"data":{"key":"value"}}`
		cmDesired := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo-config","namespace":"default"},"data":{"key":"value"}}`
		_, _ = w.Write([]byte(`{"items":[` +
			`{"kind":"Deployment","namespace":"default","name":"demo-deploy","group":"apps","normalizedLiveState":` + jsonEscape(deployLive) + `,"predictedLiveState":` + jsonEscape(deployDesired) + `},` +
			`{"kind":"ConfigMap","namespace":"default","name":"demo-config","normalizedLiveState":` + jsonEscape(cmLive) + `,"predictedLiveState":` + jsonEscape(cmDesired) + `}` +
			`]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func MockArgoServerWithSyncedResources() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"demo-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
			{"kind":"ConfigMap","name":"demo-config","namespace":"default","version":"v1","group":"","uid":"cm-1","status":"Synced"}
		]}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		deployState := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"demo-deploy","namespace":"default"},"spec":{"replicas":1}}`
		cmState := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo-config","namespace":"default"},"data":{"key":"value"}}`
		_, _ = w.Write([]byte(`{"items":[` +
			`{"kind":"Deployment","namespace":"default","name":"demo-deploy","group":"apps","normalizedLiveState":` + jsonEscape(deployState) + `,"predictedLiveState":` + jsonEscape(deployState) + `},` +
			`{"kind":"ConfigMap","namespace":"default","name":"demo-config","normalizedLiveState":` + jsonEscape(cmState) + `,"predictedLiveState":` + jsonEscape(cmState) + `}` +
			`]}`))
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

func createMockLess(t *testing.T, workspace string) (scriptPath, inputFile string) {
	t.Helper()

	binDir := filepath.Join(workspace, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("failed to create bin dir: %v", err)
	}

	scriptPath = filepath.Join(binDir, "less")
	inputFile = filepath.Join(workspace, "less_input.txt")

	script := fmt.Sprintf(`#!/bin/sh
# Mock less - captures stdin and exits
cat > %q
printf '\033[2J\033[H'
printf 'Mock less diff viewer\n'
sleep 0.05
exit 0
`, inputFile)

	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to create mock less: %v", err)
	}

	return scriptPath, inputFile
}

func TestResourceDiff_SyncedResource_ShowsNoDiffModal(t *testing.T) {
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

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("jd")

	if !tf.WaitForPlain("No differences found", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("no diff modal not shown for synced resource")
	}

	_ = tf.Enter()
	if !tf.WaitForPlain("Application [demo]", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("should be back in tree view after dismissing modal")
	}
}

func TestResourceDiff_ApplicationNode_AllSyncedShowsNoDiff(t *testing.T) {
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
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("d")

	if !tf.WaitForPlain("No differences found", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("no diff modal not shown for synced application")
	}
}

func TestResourceDiff_OutOfSyncResource_OpensDiffViewer(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResourceDiffs()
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

	mockLess, inputFile := createMockLess(t, tf.workspace)

	binDir := filepath.Dir(mockLess)
	origPath := os.Getenv("PATH")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+binDir+":"+origPath,
	); err != nil {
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

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	const downPastTheConfigMapToTheDeployment = "jj"
	_ = tf.Send(downPastTheConfigMapToTheDeployment + "d")

	if !tf.WaitForPlain("Mock less", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock less was not launched for diff")
	}

	diffContent, err := os.ReadFile(inputFile)
	if err != nil {
		t.Fatalf("failed to read less input: %v", err)
	}

	diffStr := string(diffContent)
	if !strings.Contains(diffStr, "replicas") {
		t.Errorf("diff should contain 'replicas' change, got: %s", diffStr)
	}
}

func TestResourceDiff_LoadingSpinner_Appears(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[{"kind":"Deployment","name":"demo-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"OutOfSync"}]}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		const longerThanOneSpinnerFrame = 150 * time.Millisecond
		time.Sleep(longerThanOneSpinnerFrame)
		w.Header().Set("Content-Type", "application/json")
		deployState := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"demo-deploy","namespace":"default"},"spec":{"replicas":1}}`
		_, _ = w.Write([]byte(`{"items":[{"kind":"Deployment","namespace":"default","name":"demo-deploy","group":"apps","normalizedLiveState":` + jsonEscape(deployState) + `,"predictedLiveState":` + jsonEscape(deployState) + `}]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}}}`)))
		if fl != nil {
			fl.Flush()
		}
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
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")
	_ = tf.Send("d")

	if !waitUntil(t, func() bool {
		s := tf.Screen()
		return strings.Contains(s, "Loading") ||
			strings.Contains(s, "⠋") ||
			strings.Contains(s, "⠙") ||
			strings.Contains(s, "⠹") ||
			strings.Contains(s, "⠸")
	}, 500*time.Millisecond) {
		t.Log(tf.Screen())
		t.Fatal("loading spinner did not appear before managed-resources response arrived")
	}
}

func TestResourceDiff_ResourceNotInDiffList_ShowsNoDiff(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[{"kind":"Pod","name":"demo-pod","namespace":"default","version":"v1","uid":"pod-1","status":"Synced"}]}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		if fl != nil {
			fl.Flush()
		}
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
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Pod", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("jd")

	if !tf.WaitForPlain("No differences found", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("no diff modal not shown for unmanaged resource")
	}
}

func MockArgoServerWithAppOfApps() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
			{"metadata":{"name":"parent-app","namespace":"argocd"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}},
			{"metadata":{"name":"child-app","namespace":"argocd"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}
		]`, "1000")))
	})
	mux.HandleFunc("/api/v1/applications/parent-app/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Application","name":"child-app","namespace":"argocd","version":"v1","group":"argoproj.io","uid":"child-1","status":"OutOfSync"}
		]}`))
	})
	mux.HandleFunc("/api/v1/applications/parent-app/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		childLive := `{"apiVersion":"argoproj.io/v1alpha1","kind":"Application","metadata":{"name":"child-app","namespace":"argocd"},"spec":{"source":{"repoURL":"https://github.com/org/repo","targetRevision":"main"}}}`
		childDesired := `{"apiVersion":"argoproj.io/v1alpha1","kind":"Application","metadata":{"name":"child-app","namespace":"argocd"},"spec":{"source":{"repoURL":"https://github.com/org/repo","targetRevision":"v2.0.0"}}}`
		_, _ = w.Write([]byte(`{"items":[` +
			`{"kind":"Application","group":"argoproj.io","namespace":"argocd","name":"child-app","normalizedLiveState":` + jsonEscape(childLive) + `,"predictedLiveState":` + jsonEscape(childDesired) + `}` +
			`]}`))
	})
	mux.HandleFunc("/api/v1/applications/child-app/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"child-deploy","namespace":"default","version":"v1","group":"apps","uid":"cdep-1","status":"Synced"}
		]}`))
	})
	mux.HandleFunc("/api/v1/applications/child-app/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		deployState := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"child-deploy","namespace":"default"},"spec":{"replicas":1}}`
		_, _ = w.Write([]byte(`{"items":[` +
			`{"kind":"Deployment","namespace":"default","name":"child-deploy","group":"apps","normalizedLiveState":` + jsonEscape(deployState) + `,"predictedLiveState":` + jsonEscape(deployState) + `}` +
			`]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"parent-app","namespace":"argocd"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}}}`)))
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"child-app","namespace":"argocd"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}}}`)))
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func TestAppOfApps_ChildAppDiff_ShowsApplicationCRDiff(t *testing.T) {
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

	mockLess, inputFile := createMockLess(t, tf.workspace)
	binDir := filepath.Dir(mockLess)
	origPath := os.Getenv("PATH")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+binDir+":"+origPath,
	); err != nil {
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

	_ = tf.Send("jd")

	if !tf.WaitForPlain("Mock less", 5*time.Second) {
		snapshot := tf.SnapshotPlain()
		if strings.Contains(snapshot, "No differences found") {
			t.Log(snapshot)
			t.Fatal("diff shows 'No differences found' — child app's internal resources were diffed instead of the Application CR")
		}
		t.Log(snapshot)
		t.Fatal("mock less was not launched for Application CR diff")
	}

	diffContent, err := os.ReadFile(inputFile)
	if err != nil {
		t.Fatalf("failed to read less input: %v", err)
	}

	diffStr := string(diffContent)
	if !strings.Contains(diffStr, "targetRevision") {
		t.Errorf("diff should contain 'targetRevision' change, got: %s", diffStr)
	}
}
