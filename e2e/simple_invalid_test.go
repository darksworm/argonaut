//go:build e2e && unix

package main

import (
	"testing"
	"time"
)

func TestSimpleInvalidCommand(t *testing.T) {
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

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}

	t.Logf("Sending invalid command 'invalidcmd'")
	_ = tf.Send("invalidcmd")
	_ = tf.Enter()

	if !tf.WaitForPlain("unknown command", 5*time.Second) {
		t.Errorf("Expected 'unknown command' message for invalid command")
		t.Logf("Final screen state:\n%s", tf.SnapshotPlain())
	}

	if !tf.WaitForPlain("see :help", 3*time.Second) {
		t.Errorf("Expected ':help' suggestion for invalid command")
		if !t.Failed() {
			t.Logf("Current screen state:\n%s", tf.SnapshotPlain())
		}
	}

	if !tf.WaitForPlain("invalidcmd", 3*time.Second) {
		t.Errorf("Expected invalid command to remain visible")
		if !t.Failed() {
			t.Logf("Current screen state:\n%s", tf.SnapshotPlain())
		}
	}
}
