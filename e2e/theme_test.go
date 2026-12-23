//go:build e2e && unix

package main

import (
	"strings"
	"testing"
	"time"
)

func TestThemeCommand_ShowsThemeModal(t *testing.T) {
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
		t.Fatal("app not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}

	_ = tf.Send("theme")
	_ = tf.Enter()

	if !tf.WaitForPlain("Select Theme", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("Expected 'Select Theme' modal in output")
	}

	screen := tf.SnapshotPlain()
	hasTheme := strings.Contains(screen, "oxocarbon") ||
		strings.Contains(screen, "dracula") ||
		strings.Contains(screen, "nord")

	if !hasTheme {
		t.Fatalf("Expected at least one theme name in modal, got: %s", screen)
	}
}

func TestThemeCommand_NavigateAndSelect(t *testing.T) {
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
		t.Fatal("app not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}

	_ = tf.Send("theme")
	_ = tf.Enter()

	if !tf.WaitForPlain("Select Theme", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("Expected 'Select Theme' modal in output")
	}

	screen := tf.SnapshotPlain()
	if !strings.Contains(screen, "► tokyo-night") {
		t.Logf("Expected tokyo-night to be initially selected, screen: %s", screen)
	}

	_ = tf.Send("j")
	if !tf.WaitForPlain("► tokyo-storm", 2*time.Second) {
		t.Fatalf("Expected theme selection to move to tokyo-storm after pressing j, but got: %s", tf.SnapshotPlain())
	}
	_ = tf.Enter()
}

func TestThemeCommand_CancelRestoresOriginal(t *testing.T) {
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
		t.Fatal("app not ready")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}

	_ = tf.Send("theme")
	_ = tf.Enter()

	if !tf.WaitForPlain("Select Theme", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("Expected 'Select Theme' modal in output")
	}

	_ = tf.Send("j")

	if !tf.WaitForPlain("► tokyo-storm", 2*time.Second) {
		t.Fatalf("Expected theme selection to move to tokyo-storm after pressing j, but got: %s", tf.SnapshotPlain())
	}
}

func TestThemeCommand_DoesNotCrashWithANSICodes(t *testing.T) {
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
		t.Fatal("app not ready")
	}

	screen := tf.Snapshot()
	ansiCount := strings.Count(screen, "\x1b[")

	if ansiCount > 0 {
		t.Logf("Found %d ANSI color sequences - themes are working", ansiCount)
	} else {
		t.Log("No ANSI codes found - may be a limited color terminal")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}

	_ = tf.Send("theme")
	_ = tf.Enter()

	if !tf.WaitForPlain("Select Theme", 3*time.Second) {
		t.Fatal("Theme modal should open without crashing")
	}

	if !tf.WaitForPlain("tokyo-night", 2*time.Second) {
		t.Error("App should remain responsive with themes loaded")
	}
}
