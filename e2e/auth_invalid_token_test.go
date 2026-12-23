//go:build e2e && unix

package main

import (
	"strings"
	"testing"
	"time"
)

func TestInvalidTokenShowsAuthRequired(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerAuth("valid-token")
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfigWithToken(cfgPath, srv.URL, "invalid-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	noArgocdOnPath := "PATH=" + t.TempDir()
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}, noArgocdOnPath); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("AUTHENTICATION REQUIRED", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected AUTHENTICATION REQUIRED with invalid token")
	}

	snapshot := tf.SnapshotPlain()
	if !strings.Contains(snapshot, "argocd login") {
		t.Log("Snapshot:", snapshot)
		t.Fatal("expected login instructions")
	}
}
