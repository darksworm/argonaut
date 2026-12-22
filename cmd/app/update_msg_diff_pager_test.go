package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func s1RecordingPager(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	received := filepath.Join(dir, "received")
	script := "#!/bin/sh\ncat > '" + received + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "less"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return received
}

func TestS1_EnteringDiffMode_ShowsTheDiffInThePager(t *testing.T) {
	received := s1RecordingPager(t)
	m := buildSyncTestModel(100, 30)
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"-old", "+new"}, Loading: true}

	_, cmd := m.Update(model.SetModeMsg{Mode: model.ModeDiff})
	if cmd == nil {
		t.Fatal("entering diff mode opened no pager")
	}
	cmd()

	got, err := os.ReadFile(received)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "-old\n+new" {
		t.Errorf("pager received %q, want the diff", got)
	}
}
