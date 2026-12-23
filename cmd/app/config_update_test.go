package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
)

func TestSavingCommands_KeepAnUnparsableConfigFile(t *testing.T) {
	for _, command := range []string{"events off always", "sort name desc"} {
		t.Run(command, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			t.Setenv("ARGONAUT_CONFIG", path)
			if err := os.WriteFile(path, []byte(brokenConfig), 0o644); err != nil {
				t.Fatal(err)
			}
			m := buildSyncTestModel(200, 30)

			m = runCommand(t, m, command)

			if got, _ := os.ReadFile(path); string(got) != brokenConfig {
				t.Errorf("config file changed:\n%s", got)
			}
			if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "Could not read config") {
				t.Errorf("expected a visible read error, got %q", line)
			}
		})
	}
}

func TestThemePicker_StartsFromTheSessionThemeWhenConfigIsUnreadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if err := os.WriteFile(path, []byte(brokenConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	m := buildSyncTestModel(200, 30)
	m.config = config.GetDefaultConfig()
	m.config.Appearance.Theme = "dracula"

	m = runCommand(t, m, "theme")

	if got := m.state.UI.ThemeOriginalName; got != "dracula" {
		t.Errorf("picker baseline = %q, want the session theme %q, not the default of an unreadable config", got, "dracula")
	}
}

func TestThemeCommand_KeepsAnUnparsableConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if err := os.WriteFile(path, []byte(brokenConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	charKeepTheme(t)
	m := buildSyncTestModel(200, 30)

	m = runCommand(t, m, "theme dracula")

	if got, _ := os.ReadFile(path); string(got) != brokenConfig {
		t.Errorf("config file changed:\n%s", got)
	}
	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "Could not read config") {
		t.Errorf("expected a visible read error, got %q", line)
	}
}
