package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

var tandemExternalTools = []string{"git", "less", "k9s", "kubectl", "delta", "more", "vi", "vim", "nano"}

func tandemModel() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

func tandemNoExternalTools(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	for _, tool := range tandemExternalTools {
		script := "#!/bin/sh\necho " + tool + " \"$@\" >> '" + logPath + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PAGER", filepath.Join(dir, "less"))
	t.Setenv("EDITOR", filepath.Join(dir, "vi"))
	t.Setenv("ARGONAUT_LOG_FILE", filepath.Join(dir, "argonaut.log"))
	t.Cleanup(func() {
		calls, err := os.ReadFile(logPath)
		if err == nil && len(calls) > 0 {
			t.Errorf("an external tool ran:\n%s", calls)
		}
	})
}

func tandemTempHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(home, "argonaut.toml"))
}

func tandemKeepTheme(t *testing.T) {
	t.Helper()
	restore, palette := v2SaveGlobals(), currentPalette
	t.Cleanup(func() {
		restore()
		currentPalette = palette
	})
}

func tandemLines(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
