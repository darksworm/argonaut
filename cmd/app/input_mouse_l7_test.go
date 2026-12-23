package main

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
)

func l7CopiedTextFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	configured := clipboard.GetCopyCommand()
	t.Cleanup(func() { clipboard.SetCopyCommand(configured) })
	clipboard.SetCopyCommand("tee copied")
	return filepath.Join(dir, "copied")
}

func TestL7_SelectionIsCopiedInATerminalThatSendsNoReleaseEvent(t *testing.T) {
	copied := l7CopiedTextFile(t)
	m := tandemModel()
	m.lastRenderedLines = []string{"some text"}
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 0, Y: 0})
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 2, Y: 0})
	if !m.selection.Active {
		t.Fatal("the selection ended while the button was down")
	}

	m.Update(tea.MouseMotionMsg{Button: tea.MouseNone, X: 4, Y: 0})

	if text, err := os.ReadFile(copied); err != nil || string(text) != "some" {
		t.Errorf("copied %q (%v), want the selected text", text, err)
	}
	if m.selection.Active {
		t.Error("the selection goes on after a motion without a button")
	}
}

func TestL7_CopiedNoticeStaysFor1500Milliseconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		expire := tandemModel().showCopiedStatus()
		start := time.Now()
		expire()
		if got := time.Since(start); got != 1500*time.Millisecond {
			t.Errorf("the notice goes after %s, want 1.5s", got)
		}
	})
}
