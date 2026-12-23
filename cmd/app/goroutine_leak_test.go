package main

import (
	"testing"
	"time"
)

func TestConsumeTreeEvent_TerminatesAfterCleanup(t *testing.T) {
	m := NewModel(nil)

	cmd := m.consumeTreeEvent()

	done := make(chan struct{})
	go func() {
		cmd()
		close(done)
	}()

	m.cleanupTreeWatchers()

	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Error("Bug 6/7: consumeTreeEvent goroutine leaked — did not exit after cleanupTreeWatchers")
	}
}

func TestCleanupTreeWatchers_ClosesTreeStream(t *testing.T) {
	m := NewModel(nil)

	doneBefore := m.treeStreamDone
	m.cleanupTreeWatchers()

	if m.treeStreamDone == nil {
		t.Error("Bug 7: treeStreamDone is nil after cleanupTreeWatchers — not re-created")
	}
	select {
	case <-doneBefore:
	default:
		t.Error("Bug 7: treeStreamDone was not closed by cleanupTreeWatchers")
	}
	select {
	case <-m.treeStreamDone:
		t.Error("treeStreamDone was prematurely closed after re-creation")
	default:
	}
}
