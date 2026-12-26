//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func MockArgoServerMultipleApps() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
			{"metadata":{"name":"app-charlie","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"}}},
			{"metadata":{"name":"app-alpha","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}},
			{"metadata":{"name":"app-bravo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Unknown"},"health":{"status":"Progressing"}}}
		]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"app-charlie","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"}}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}
	})
	mux.HandleFunc("/api/v1/applications/app-charlie/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"broken-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-c","health":{"status":"Degraded"},"status":"Unknown"},
			{"kind":"Service","name":"stable-svc","namespace":"default","version":"v1","uid":"svc-c","health":{"status":"Healthy"},"status":"Synced"},
			{"kind":"ConfigMap","name":"mid-cfg","namespace":"default","version":"v1","uid":"cm-c","health":{"status":"Progressing"},"status":"OutOfSync"},
			{"kind":"Service","name":"alpha-svc","namespace":"default","version":"v1","uid":"svc-a","health":{"status":"Healthy"},"status":"Synced"}
		]}`))
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func getFirstAppInList(snapshot string) string {
	lines := strings.Split(snapshot, "\n")
	for _, line := range lines {
		if strings.Contains(line, "app-alpha") {
			alphaPos := strings.Index(line, "app-alpha")
			bravoPos := strings.Index(line, "app-bravo")
			charliePos := strings.Index(line, "app-charlie")

			if alphaPos >= 0 && (bravoPos < 0 || alphaPos < bravoPos) && (charliePos < 0 || alphaPos < charliePos) {
				return "app-alpha"
			}
		}
		if strings.Contains(line, "app-bravo") {
			bravoPos := strings.Index(line, "app-bravo")
			alphaPos := strings.Index(line, "app-alpha")
			charliePos := strings.Index(line, "app-charlie")

			if bravoPos >= 0 && (alphaPos < 0 || bravoPos < alphaPos) && (charliePos < 0 || bravoPos < charliePos) {
				return "app-bravo"
			}
		}
		if strings.Contains(line, "app-charlie") {
			charliePos := strings.Index(line, "app-charlie")
			alphaPos := strings.Index(line, "app-alpha")
			bravoPos := strings.Index(line, "app-bravo")

			if charliePos >= 0 && (alphaPos < 0 || charliePos < alphaPos) && (bravoPos < 0 || charliePos < bravoPos) {
				return "app-charlie"
			}
		}
	}
	return ""
}

func TestSortCommand(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerMultipleApps()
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

	if !tf.WaitForPlain("cluster-a", renderTimeOnALoadedCIRunner) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()

	if !tf.WaitForPlain("app-alpha", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("apps not loaded")
	}

	if !tf.WaitForPlain("▲", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected ascending sort indicator (▲)")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("sort name desc")
	_ = tf.Enter()

	if !tf.WaitForPlain("▼", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected descending sort indicator (▼)")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("sort sync asc")
	_ = tf.Enter()

	if !tf.WaitForPlain("▲", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected ascending sort indicator after sorting by sync")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("sort health desc")
	_ = tf.Enter()

	if !tf.WaitForPlain("▼", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected descending sort indicator after sorting by health")
	}
}

func TestSortRequiresValidDirection(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerMultipleApps()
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

	if !tf.WaitForPlain("cluster-a", renderTimeOnALoadedCIRunner) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()

	if !tf.WaitForPlain("app-alpha", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("apps not loaded")
	}

	if !tf.WaitForPlain("▲", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected ascending indicator initially")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("sort name backwards")
	_ = tf.Enter()

	if !tf.WaitForPlain("unknown command", renderTimeOnALoadedCIRunner) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected `unknown command` indicator for `:sort name backwards`")
	}
	if !tf.WaitForScreen("▲", renderTimeOnALoadedCIRunner) {
		t.Log(tf.Screen())
		t.Fatal("expected ascending indicator to remain unchanged after rejected :sort")
	}
}

func linePosition(snapshot, substr string) int {
	for i, line := range strings.Split(snapshot, "\n") {
		if strings.Contains(line, substr) {
			return i
		}
	}
	return -1
}

func TestSortInTreeView(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerMultipleApps()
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

	tf.extraConfig = `default_view = "apps"`

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	appsShownWithoutLoadingOverlay := func() bool {
		screen := tf.Screen()
		return strings.Contains(screen, "<apps>") &&
			strings.Contains(screen, "app-alpha") &&
			strings.Contains(screen, "app-bravo") &&
			strings.Contains(screen, "app-charlie") &&
			!strings.Contains(screen, "Loading...") &&
			!strings.Contains(screen, "Connecting to Argo CD...")
	}
	if !waitUntil(t, appsShownWithoutLoadingOverlay, 10*time.Second) {
		t.Fatalf("apps not ready:\n%s", tf.Screen())
	}

	runCommand := func(command string) {
		t.Helper()
		const prompt = "│ > "
		if err := tf.Send(":"); err != nil {
			t.Fatal(err)
		}
		if !tf.WaitForScreen(prompt, 10*time.Second) {
			t.Fatalf("command bar not ready for %q:\n%s", command, tf.Screen())
		}
		if err := tf.Send(command); err != nil {
			t.Fatal(err)
		}
		if !tf.WaitForScreen(prompt+command, 10*time.Second) {
			t.Fatalf("command %q not visible:\n%s", command, tf.Screen())
		}
		if err := tf.Enter(); err != nil {
			t.Fatal(err)
		}
		if !waitUntil(t, func() bool {
			return !strings.Contains(tf.Screen(), prompt)
		}, 10*time.Second) {
			t.Fatalf("command %q did not close the prompt:\n%s", command, tf.Screen())
		}
	}

	runCommand("resources app-charlie")

	if !tf.WaitForScreen("Application [app-charlie]", 5*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("tree view not loaded")
	}
	if !tf.WaitForScreen("broken-deploy", 5*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("broken-deploy not visible in tree")
	}
	if !tf.WaitForScreen("alpha-svc", 5*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("alpha-svc not visible in tree")
	}

	screenSnapshot := func() (string, func(string) int) {
		snap := tf.Screen()
		return snap, func(substr string) int { return linePosition(snap, substr) }
	}

	runCommand("sort health asc")

	var snap string
	var pos func(string) int
	if !waitUntil(t, func() bool {
		snap, pos = screenSnapshot()
		d, p, a, s := pos("broken-deploy"), pos("mid-cfg"), pos("alpha-svc"), pos("stable-svc")
		return d >= 0 && p >= 0 && a >= 0 && s >= 0 && d < p && p < a && a < s
	}, 2*time.Second) {
		t.Fatalf("sort health asc: expected ordering not reached\nscreen:\n%s", snap)
	}

	degradedPos := pos("broken-deploy")
	progressingPos := pos("mid-cfg")
	alphaAscPos := pos("alpha-svc")
	stableAscPos := pos("stable-svc")

	if degradedPos < 0 || progressingPos < 0 || alphaAscPos < 0 || stableAscPos < 0 {
		t.Logf("screen:\n%s", snap)
		t.Fatal("sort health asc: expected all four resources on screen")
	}
	if degradedPos >= progressingPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort health asc: expected Degraded/broken-deploy (line %d) before Progressing/mid-cfg (line %d)", degradedPos, progressingPos)
	}
	if progressingPos >= alphaAscPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort health asc: expected Progressing/mid-cfg (line %d) before Healthy/alpha-svc (line %d)", progressingPos, alphaAscPos)
	}
	if alphaAscPos >= stableAscPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort health asc name tiebreak: expected alpha-svc (line %d) before stable-svc (line %d)", alphaAscPos, stableAscPos)
	}

	runCommand("sort sync asc")

	if !waitUntil(t, func() bool {
		snap, pos = screenSnapshot()
		o, u, a, s := pos("mid-cfg"), pos("broken-deploy"), pos("alpha-svc"), pos("stable-svc")
		return o >= 0 && u >= 0 && a >= 0 && s >= 0 && o < u && u < a && a < s
	}, 2*time.Second) {
		t.Fatalf("sort sync asc: expected ordering not reached\nscreen:\n%s", snap)
	}

	outOfSyncPos := pos("mid-cfg")
	unknownPos := pos("broken-deploy")
	alphaSyncPos := pos("alpha-svc")
	stableSyncPos := pos("stable-svc")

	if outOfSyncPos < 0 || unknownPos < 0 || alphaSyncPos < 0 || stableSyncPos < 0 {
		t.Logf("screen:\n%s", snap)
		t.Fatal("sort sync asc: expected all four resources on screen")
	}
	if outOfSyncPos >= unknownPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort sync asc: expected OutOfSync/mid-cfg (line %d) before Unknown/broken-deploy (line %d)", outOfSyncPos, unknownPos)
	}
	if unknownPos >= alphaSyncPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort sync asc: expected Unknown/broken-deploy (line %d) before Synced/alpha-svc (line %d)", unknownPos, alphaSyncPos)
	}
	if alphaSyncPos >= stableSyncPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort sync asc name tiebreak: expected alpha-svc (line %d) before stable-svc (line %d)", alphaSyncPos, stableSyncPos)
	}

	runCommand("sort health desc")

	if !waitUntil(t, func() bool {
		snap, pos = screenSnapshot()
		st, a, p, d := pos("stable-svc"), pos("alpha-svc"), pos("mid-cfg"), pos("broken-deploy")
		return st >= 0 && a >= 0 && p >= 0 && d >= 0 && st < a && a < p && p < d
	}, 2*time.Second) {
		t.Fatalf("sort health desc: expected ordering not reached\nscreen:\n%s", snap)
	}

	stableDescPos := pos("stable-svc")
	alphaDescPos := pos("alpha-svc")
	progressingPos = pos("mid-cfg")
	degradedPos = pos("broken-deploy")

	if stableDescPos < 0 || alphaDescPos < 0 || progressingPos < 0 || degradedPos < 0 {
		t.Logf("screen:\n%s", snap)
		t.Fatal("sort health desc: expected all four resources on screen")
	}
	if stableDescPos >= alphaDescPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort health desc name tiebreak: expected stable-svc (line %d) before alpha-svc (line %d)", stableDescPos, alphaDescPos)
	}
	if alphaDescPos >= progressingPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort health desc: expected Healthy/alpha-svc (line %d) before Progressing/mid-cfg (line %d)", alphaDescPos, progressingPos)
	}
	if progressingPos >= degradedPos {
		t.Logf("screen:\n%s", snap)
		t.Errorf("sort health desc: expected Progressing/mid-cfg (line %d) before Degraded/broken-deploy (line %d)", progressingPos, degradedPos)
	}

	_ = tf.Send("q")
	if !tf.WaitForScreen("app-alpha", 5*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("did not return to apps view")
	}
}
