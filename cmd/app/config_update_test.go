package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/theme"
)

// Commands that save settings must never replace a config file they could
// not parse: the user's file stays as it was and the status bar says why.
// :theme uses the same path but is left out: applying a theme changes
// package-level colours that other tests in this package rely on.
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

// With an unreadable config file, :theme <name> applies only to the session.
// The picker must start from (and cancel back to) that session theme, not
// from the defaults it gets when the file cannot be read.
func TestThemePicker_StartsFromTheSessionThemeWhenConfigIsUnreadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if err := os.WriteFile(path, []byte(brokenConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	m := buildSyncTestModel(200, 30)
	m.config = config.GetDefaultConfig()
	m.config.Appearance.Theme = "dracula" // as after :theme dracula this session

	m = runCommand(t, m, "theme")

	if got := m.state.UI.ThemeOriginalName; got != "dracula" {
		t.Errorf("picker baseline = %q, want the session theme %q", got, "dracula")
	}
}

func TestThemeCommand_KeepsAnUnparsableConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if err := os.WriteFile(path, []byte(brokenConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { applyTheme(theme.Default()) })
	m := buildSyncTestModel(200, 30)

	m = runCommand(t, m, "theme dracula")

	if got, _ := os.ReadFile(path); string(got) != brokenConfig {
		t.Errorf("config file changed:\n%s", got)
	}
	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "Could not read config") {
		t.Errorf("expected a visible read error, got %q", line)
	}
}
