package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
