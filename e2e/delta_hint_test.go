//go:build e2e && unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pathWithoutDelta(t *testing.T, workspace string) string {
	t.Helper()
	mockLess, _ := createMockLess(t, workspace)
	binDir := filepath.Dir(mockLess)
	for _, tool := range []string{"git", "sh"} {
		real, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s not installed", tool)
		}
		if err := os.Symlink(real, filepath.Join(binDir, tool)); err != nil {
			t.Fatalf("link %s: %v", tool, err)
		}
	}
	return "PATH=" + binDir
}

func screenLacks(tf *TUITestFramework, substr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !strings.Contains(tf.Screen(), substr) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestDeltaHint_ShowsAfterDiffAndTurnsOff(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	tf.deltaHint = true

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

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}, pathWithoutDelta(t, tf.workspace)); err != nil {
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
	_ = tf.Send("jjd")

	if !tf.WaitForScreen(":delta-hint off", 5*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("expected the delta tip after the diff closed")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("delta-hint off")
	_ = tf.Enter()

	if !tf.WaitForScreen("Delta tip turned off", 3*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("expected a visible confirmation")
	}
	if !screenLacks(tf, "Tip:", 3*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("expected the tip gone after :delta-hint off")
	}
}
