//go:build e2e && unix

package main

import (
	"strings"
	"testing"
	"time"
)

func TestFilterPersistsAfterResourcesAndK9s(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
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

	mockK9s, _ := createMockK9s(t, tf.workspace, 0)
	const contextNamedLikeTheClusterSkipsThePicker = "cluster-a"
	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, contextNamedLikeTheClusterSkipsThePicker)

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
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
	_ = tf.Send("apps")
	_ = tf.Enter()

	if !tf.WaitForPlain("demo", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("apps view did not load")
	}

	if err := tf.OpenSearch(); err != nil {
		t.Fatalf("open search: %v", err)
	}
	_ = tf.Send("dem")
	_ = tf.Enter()

	if !tf.WaitForScreen("<apps:dem>", 3*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("filter chip <apps:dem> not visible after applying filter")
	}

	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view did not load")
	}

	_ = tf.Send("jK")

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s did not launch")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("argonaut input not restored after k9s: %v", err)
	}
	_ = tf.Send("\x1b")
	// Global 100ms esc debounce — wait it out before the next esc.
	const pastTheEscapeDebounce = 150 * time.Millisecond
	time.Sleep(pastTheEscapeDebounce)

	_ = tf.Send("\x1b")

	deadline := time.Now().Add(3 * time.Second)
	var screen string
	for time.Now().Before(deadline) {
		screen = tf.Screen()
		if strings.Contains(screen, "<apps:dem>") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Log(screen)
	t.Fatal("filter <apps:dem> was lost after returning from tree view")
}
