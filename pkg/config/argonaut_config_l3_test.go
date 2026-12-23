package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func l3ConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func l3Load(t *testing.T) *ArgonautConfig {
	t.Helper()
	cfg, err := LoadArgonautConfig()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestL3_K9sCommandComesFromTheEnvironmentThenTheConfigThenK9s(t *testing.T) {
	configured := &ArgonautConfig{K9s: K9sConfig{Command: "from-config"}}
	t.Setenv("ARGONAUT_K9S_COMMAND", "from-env")
	if got := configured.GetK9sCommand(); got != "from-env" {
		t.Errorf("environment and config set: got %q", got)
	}
	t.Setenv("ARGONAUT_K9S_COMMAND", "")
	if got := configured.GetK9sCommand(); got != "from-config" {
		t.Errorf("only config set: got %q", got)
	}
	if got := (&ArgonautConfig{}).GetK9sCommand(); got != "k9s" {
		t.Errorf("nothing set: got %q", got)
	}
}

func TestL3_MissingFileAndMissingFieldsGetTheSameThemeAndSortDefaults(t *testing.T) {
	want := SortConfig{Field: "name", Direction: "asc"}
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "missing.toml"))
	if got := l3Load(t); got.Sort != want || got.Appearance.Theme != DefaultThemeName {
		t.Errorf("missing file: got sort %+v and theme %q", got.Sort, got.Appearance.Theme)
	}

	l3ConfigFile(t, "default_view = 'apps'\n")
	if got := l3Load(t); got.Sort != want || got.Appearance.Theme != DefaultThemeName {
		t.Errorf("missing fields: got sort %+v and theme %q", got.Sort, got.Appearance.Theme)
	}

	l3ConfigFile(t, "[appearance]\ntheme = 'nord'\n[sort]\nfield = 'health'\ndirection = 'desc'\n")
	if got := l3Load(t); got.Sort != (SortConfig{Field: "health", Direction: "desc"}) || got.Appearance.Theme != "nord" {
		t.Errorf("set fields: got sort %+v and theme %q", got.Sort, got.Appearance.Theme)
	}
}

func TestL3_ALaterSaveDropsTheDefaultViewComment(t *testing.T) {
	path := l3ConfigFile(t, "")
	cfg := GetDefaultConfig()
	cfg.DefaultView = "clusters"

	if err := SaveArgonautConfigWithDefaultViewComment(cfg); err != nil {
		t.Fatal(err)
	}
	if first, _ := os.ReadFile(path); !strings.Contains(string(first), defaultViewMigrationComment+"default_view = 'clusters'") {
		t.Fatalf("want the comment directly above default_view:\n%s", first)
	}

	if err := SaveArgonautConfig(l3Load(t)); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(path)
	if strings.Contains(string(second), "#") || !strings.Contains(string(second), "default_view = 'clusters'") {
		t.Errorf("want default_view without the comment:\n%s", second)
	}
}

func TestL3_AFailedWriteIsNotReportedAsAnUnreadableConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.Symlink(filepath.Join(dir, "missing-folder", "config.toml"), path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGONAUT_CONFIG", path)

	err := SaveArgonautConfig(GetDefaultConfig())

	if err == nil || errors.Is(err, ErrUnreadableConfig) {
		t.Errorf("got %v, want a write error that is not ErrUnreadableConfig", err)
	}
}

func TestL3_DefaultViewsAreViewsOfTheApp(t *testing.T) {
	cases := []struct {
		input string
		want  model.View
	}{
		{"apps", model.ViewApps},
		{"clusters", model.ViewClusters},
		{"ns", model.ViewNamespaces},
		{"proj", model.ViewProjects},
		{"appset", model.ViewApplicationSets},
		{"cluster x", model.ViewNamespaces},
		{"ns x", model.ViewProjects},
		{"proj x", model.ViewApps},
		{"appset x", model.ViewApps},
		{"app x", model.ViewApps},
	}
	for _, tc := range cases {
		view, _, _, errMsg := (&ArgonautConfig{DefaultView: tc.input}).ParseDefaultView()
		if view != string(tc.want) || errMsg != "" {
			t.Errorf("%q: got (%q, %q), want view %q", tc.input, view, errMsg, tc.want)
		}
	}
}
