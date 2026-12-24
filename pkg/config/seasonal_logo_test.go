package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSeasonalLogoTestConfig(t *testing.T, content string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestSeasonalLogoIsOnUntilOneConfigLineSwitchesItOff(t *testing.T) {
	for name, tc := range map[string]struct {
		toml string
		want bool
	}{
		"empty file":                {"", true},
		"old file without the key":  {"[appearance]\ntheme = \"nord\"\n\n[sort]\nfield = \"health\"\n", true},
		"key set to true":           {"[appearance]\nseasonal_logo = true\n", true},
		"key set to false":          {"[appearance]\nseasonal_logo = false\n", false},
		"false next to other lines": {"[appearance]\ntheme = \"nord\"\nseasonal_logo = false\n[appearance.overrides]\ntext = \"#ffffff\"\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			writeSeasonalLogoTestConfig(t, tc.toml)
			loaded, err := LoadArgonautConfig()
			if err != nil {
				t.Fatalf("LoadArgonautConfig: %v", err)
			}
			if got := loaded.IsSeasonalLogoEnabled(); got != tc.want {
				t.Errorf("IsSeasonalLogoEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSeasonalLogoIsOnWithoutAConfig(t *testing.T) {
	var noConfig *ArgonautConfig
	if !noConfig.IsSeasonalLogoEnabled() {
		t.Error("a nil config switches the seasonal logo off")
	}
}

func TestSavingAnotherSettingKeepsTheSeasonalLogoChoice(t *testing.T) {
	for name, tc := range map[string]struct {
		toml     string
		wantLine string
	}{
		"switched off": {"[appearance]\nseasonal_logo = false\n", "seasonal_logo = false"},
		"not set":      {"[appearance]\ntheme = \"nord\"\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			writeSeasonalLogoTestConfig(t, tc.toml)
			if err := UpdateArgonautConfig(func(c *ArgonautConfig) { c.Sort.Field = "health" }); err != nil {
				t.Fatalf("UpdateArgonautConfig: %v", err)
			}
			saved, err := os.ReadFile(GetArgonautConfigPath())
			if err != nil {
				t.Fatalf("read saved config: %v", err)
			}
			if got := seasonalLogoLine(string(saved)); got != tc.wantLine {
				t.Errorf("saved line = %q, want %q in:\n%s", got, tc.wantLine, saved)
			}
		})
	}
}

func seasonalLogoLine(saved string) string {
	for line := range strings.Lines(saved) {
		if strings.HasPrefix(line, "seasonal_logo") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}
