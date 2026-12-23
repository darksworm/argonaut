package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func l7Executable(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func l7TerminalOutput(t *testing.T, run func() tea.Msg) string {
	t.Helper()
	terminal, err := os.Create(filepath.Join(t.TempDir(), "terminal"))
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	stdout := os.Stdout
	os.Stdout = terminal
	defer func() { os.Stdout = stdout }()
	if done, ok := run().(pagerDoneMsg); !ok || done.Err != nil {
		t.Fatalf("the viewer ended with %#v, want no error", done)
	}
	if _, err := terminal.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(terminal)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestL7_ScreenIsClearedWhenAViewerCloses(t *testing.T) {
	bin := t.TempDir()
	l7Executable(t, filepath.Join(bin, "less"), "cat\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	m := tandemModel()
	const clearScreenAndGoHome = "\x1b[2J\x1b[H"
	for name, run := range map[string]func() tea.Msg{
		"less":        m.openTextPager("title", "page"),
		"diff viewer": func() tea.Msg { return m.openInteractiveDiffViewer("left", "right", "printf page") },
	} {
		if got, want := l7TerminalOutput(t, run), "page"+clearScreenAndGoHome; got != want {
			t.Errorf("%s: the terminal got %q, want %q", name, got, want)
		}
	}
}

func TestL7_DeltaRunsWhenTheLoginShellResetsPath(t *testing.T) {
	bin, home := t.TempDir(), t.TempDir()
	l7Executable(t, filepath.Join(bin, "delta"), "echo the delta on PATH\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("PATH=/usr/bin:/bin\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := tandemModel().runDiffFormatterWithTitle("-a\n+b\n", "web")

	if err != nil || !strings.Contains(out, "the delta on PATH") {
		t.Errorf("the formatter gave %q and error %v, want the output of delta", out, err)
	}
}
