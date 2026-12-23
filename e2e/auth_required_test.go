//go:build e2e && unix

package main

import (
	"os"
	"testing"
	"time"
)

func TestEmptyConfigShowsAuthRequired(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte(""), 0o644); err != nil {
		t.Fatalf("write empty config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("AUTHENTICATION REQUIRED", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected AUTHENTICATION REQUIRED banner")
	}
	if !tf.WaitForPlain("argocd login", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected login instructions")
	}

	_ = tf.CtrlC()
}
