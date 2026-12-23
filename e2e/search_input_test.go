//go:build e2e && unix

package main

import (
	"testing"
	"time"
)

func TestSearchInputAcceptsAllCharacters(t *testing.T) {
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

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Fatal("clusters not ready")
	}

	if err := tf.OpenSearch(); err != nil {
		t.Fatal(err)
	}

	_ = tf.Send("jk")
	if !tf.WaitForScreen("Search > jk", 3*time.Second) {
		t.Log(tf.Screen())
		t.Fatal("expected 'jk' to appear in search input, but it was intercepted as navigation")
	}
}
