//go:build e2e && unix

package main

import (
	"strings"
	"testing"
	"time"
)

// On an 80x20 terminal the help modal is taller than the screen: it must
// keep its bottom border and close hint on screen and scroll with j/G.
func TestHelpModalFitsSmallTerminal(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	tf.SetTerminalSize(20, 80)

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
		t.Log(tf.SnapshotPlain())
		t.Fatal("did not see cluster data loaded")
	}

	_ = tf.Send("?")
	if !tf.WaitForPlain("lines 1-", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("help did not open with a scroll position")
	}
	assertHelpFrame(t, tf.SnapshotPlain())

	_ = tf.Send("G")
	if !tf.WaitForPlain("COMMANDS", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("G did not scroll to the last section")
	}
	assertHelpFrame(t, tf.SnapshotPlain())

	_ = tf.Send("q")
	_ = tf.CtrlC()
}

// assertHelpFrame checks the close hint and the box's bottom border are on
// screen.
func assertHelpFrame(t *testing.T, snap string) {
	t.Helper()
	if !strings.Contains(snap, "Press ?, q or Esc to close") {
		t.Fatalf("close hint not on screen\n%s", snap)
	}
	if !strings.Contains(snap, "╰") {
		t.Fatalf("bottom border not on screen\n%s", snap)
	}
}
