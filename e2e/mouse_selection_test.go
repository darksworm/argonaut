//go:build e2e && unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMouseSelection(t *testing.T) {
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
		t.Fatalf("workspace: %v", err)
	}
	WriteArgoConfig(cfgPath, srv.URL)

	clipboardFile := filepath.Join(tf.Workspace(), "clipboard.txt")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 10*time.Second) {
		t.Fatalf("timeout waiting for cluster-a to appear\nScreen:\n%s", tf.Screen())
	}

	screen := tf.Screen()
	lines := strings.Split(screen, "\n")

	var targetLine int
	var targetCol int
	const firstTerminalRow, firstTerminalColumn = 1, 1
	for i, line := range lines {
		if idx := strings.Index(line, "cluster-a"); idx >= 0 {
			targetLine = i + firstTerminalRow
			targetCol = idx + firstTerminalColumn
			break
		}
	}

	if targetLine == 0 {
		t.Fatalf("could not find 'cluster-a' on screen\nScreen:\n%s", screen)
	}

	startX := targetCol
	startY := targetLine
	endX := targetCol + len("cluster-a")
	endY := targetLine

	t.Logf("Selecting from (%d,%d) to (%d,%d)", startX, startY, endX, endY)

	if err := tf.MouseDrag(startX, startY, endX, endY); err != nil {
		t.Fatalf("mouse drag: %v", err)
	}

	if !tf.WaitForScreen("Copied!", 2*time.Second) {
		t.Logf("Note: 'Copied!' message may have already disappeared")
	}

	clipboardBytes, err := os.ReadFile(clipboardFile)
	if err != nil {
		t.Fatalf("failed to read clipboard file: %v", err)
	}
	clipboardContent := string(clipboardBytes)
	t.Logf("Clipboard content: %q", clipboardContent)

	if !strings.Contains(clipboardContent, "uster-a") {
		t.Errorf("expected clipboard to contain 'cluster-a', or 'uster-a' when the terminal is off by 1 or 2 columns, got: %q", clipboardContent)
	}

	const clusterNameWithTrailingSpaces = 50
	if len(clipboardContent) > clusterNameWithTrailingSpaces {
		t.Errorf("selection too large (%d chars) - expected precise selection of 'cluster-a', got: %q",
			len(clipboardContent), clipboardContent)
	}
}

func TestMouseSelectionClearsOnEscape(t *testing.T) {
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
		t.Fatalf("workspace: %v", err)
	}
	WriteArgoConfig(cfgPath, srv.URL)
	clipboardFile := filepath.Join(tf.Workspace(), "clipboard.txt")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 10*time.Second) {
		t.Fatalf("timeout waiting for cluster-a to appear\nScreen:\n%s", tf.Screen())
	}

	if err := tf.MouseDrag(10, 5, 20, 5); err != nil {
		t.Fatalf("control drag: %v", err)
	}
	if !waitUntil(t, func() bool {
		b, err := os.ReadFile(clipboardFile)
		return err == nil && len(b) > 0
	}, 2*time.Second) {
		t.Fatalf("control drag did not write to clipboard — copy path broken or selection logic regressed:\n%s", tf.Screen())
	}
	controlBytes, _ := os.ReadFile(clipboardFile)

	if err := tf.MouseClick(0, 10, 5); err != nil {
		t.Fatalf("mouse click: %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	if err := tf.MouseMotion(0, 20, 5); err != nil {
		t.Fatalf("mouse motion: %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	if err := tf.Escape(); err != nil {
		t.Fatalf("escape: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := tf.MouseRelease(0, 20, 5); err != nil {
		t.Fatalf("mouse release: %v", err)
	}

	time.Sleep(150 * time.Millisecond)
	finalBytes, _ := os.ReadFile(clipboardFile)
	if string(finalBytes) != string(controlBytes) {
		t.Errorf("clipboard was overwritten after Escape cleared the selection:\n  before escape: %q\n  after escape:  %q", controlBytes, finalBytes)
	}
}

func TestMouseSelectionMultiLine(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerManyApps(5)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}
	WriteArgoConfig(cfgPath, srv.URL)

	clipboardFile := filepath.Join(tf.Workspace(), "clipboard.txt")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 10*time.Second) {
		t.Fatalf("timeout waiting for cluster-a to appear\nScreen:\n%s", tf.Screen())
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()
	if !tf.WaitForPlain("app-01", 5*time.Second) {
		t.Fatalf("could not reach apps view with app-01\nScreen:\n%s", tf.Screen())
	}

	screen := tf.Screen()
	lines := strings.Split(screen, "\n")

	var startLine int
	const firstTerminalRow = 1
	for i, line := range lines {
		if strings.Contains(line, "app-01") {
			startLine = i + firstTerminalRow
			break
		}
	}

	if startLine == 0 {
		t.Fatalf("could not find 'app-01' on screen\nScreen:\n%s", screen)
	}

	if err := tf.MouseDrag(5, startLine, 40, startLine+3); err != nil {
		t.Fatalf("mouse drag: %v", err)
	}

	var clipboardBytes []byte
	if !waitUntil(t, func() bool {
		b, err := os.ReadFile(clipboardFile)
		if err != nil || len(b) == 0 {
			return false
		}
		clipboardBytes = b
		return true
	}, 2*time.Second) {
		t.Fatalf("clipboard file empty after multi-line selection")
	}
	clipboardContent := string(clipboardBytes)
	t.Logf("Multi-line clipboard content: %q", clipboardContent)

	hasAppName := strings.Contains(clipboardContent, "app-01") ||
		strings.Contains(clipboardContent, "app-02") ||
		strings.Contains(clipboardContent, "app-03") ||
		strings.Contains(clipboardContent, "app-04")
	if !hasAppName {
		t.Errorf("expected clipboard to contain app names (app-01, app-02, etc.), got: %q", clipboardContent)
	}

	if !strings.Contains(clipboardContent, "\n") {
		t.Errorf("expected multi-line selection to contain newlines, got: %q", clipboardContent)
	}
}
