package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestS3_SlashInDiff_OpensAnEmptySearchInput(t *testing.T) {
	m := h2Model()
	m.handleKeyMsg(charKey("/"))
	m.handleKeyMsg(charKey("w"))
	if got := m.inputComponents.GetSearchValue(); got != "w" {
		t.Fatalf("setup: search input = %q, want w", got)
	}
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b"}}

	m.handleKeyMsg(charKey("/"))

	if m.state.Mode != model.ModeSearch {
		t.Errorf("mode = %s, want search", m.state.Mode)
	}
	if got := m.inputComponents.GetSearchValue(); got != "" {
		t.Errorf("search input = %q, want empty", got)
	}
}

func TestS3_PageDownInDiff_MovesAtLeastOneLineInATinyTerminal(t *testing.T) {
	m := h2Model()
	m.state.Terminal.Rows = 4
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b", "c"}}

	m.handleKeyMsg(charKey("pgdown"))

	if m.state.Diff.Offset != 1 {
		t.Errorf("offset = %d, want 1", m.state.Diff.Offset)
	}
}

func TestS3_ColonInCoreDetectedMode_DoesNotOpenTheCommandBar(t *testing.T) {
	m := h2Model()
	m.state.Mode = model.ModeCoreDetected

	_, cmd := m.handleKeyMsg(charKey(":"))

	if m.state.Mode != model.ModeCoreDetected || cmd != nil {
		t.Errorf("mode = %s, command set: %t; want no change", m.state.Mode, cmd != nil)
	}
}

func TestS3_QInConnectionErrorMode_Quits(t *testing.T) {
	m := h2Model()
	m.state.Mode = model.ModeConnectionError

	_, cmd := m.handleKeyMsg(charKey("q"))

	if !s3Quits(cmd) {
		t.Error("q did not quit")
	}
}

func s3PagerThatSaves(t *testing.T) (shown string) {
	t.Helper()
	dir := t.TempDir()
	shown = filepath.Join(dir, "shown.txt")
	pager := "#!/bin/sh\ncat > '" + shown + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "less"), []byte(pager), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return shown
}

func TestS3_LInConnectionErrorMode_ShowsTheLogFileInThePager(t *testing.T) {
	shown := s3PagerThatSaves(t)
	logFile := filepath.Join(t.TempDir(), "argonaut.log")
	if err := os.WriteFile(logFile, []byte("dial tcp: connection refused\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGONAUT_LOG_FILE", logFile)
	m := h2Model()
	m.state.Mode = model.ModeConnectionError

	_, cmd := m.handleKeyMsg(charKey("l"))
	if cmd == nil {
		t.Fatal("l opened nothing")
	}
	if done, ok := cmd().(pagerDoneMsg); !ok || done.Err != nil {
		t.Fatalf("pager result = %#v", done)
	}

	text, err := os.ReadFile(shown)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stripANSI(string(text)), "dial tcp: connection refused") {
		t.Errorf("the pager did not show the log:\n%s", text)
	}
}

func TestS3_QInTheActionModal_TypesWhenACapitalisedActionStartsWithQ(t *testing.T) {
	m := buildResourceActionTestModel(t)
	m.state.Modals.ResourceAction.Actions = []string{"abort", "Quarantine"}

	m.handleKeyMsg(charKey("q"))

	st := m.state.Modals.ResourceAction
	if st == nil {
		t.Fatal("q closed the modal")
	}
	if st.Filter != "q" || st.SelectedIdx != 1 {
		t.Errorf("filter = %q, selected = %d; want q and Quarantine", st.Filter, st.SelectedIdx)
	}
}
