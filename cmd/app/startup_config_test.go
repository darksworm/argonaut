package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
)

// startWithConfigFile writes content (unless empty) to a temp config file,
// then runs the startup config steps that main runs, as version.
func startWithConfigFile(t *testing.T, content, version string) (*Model, startupConfig, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	charKeepTheme(t)
	keepRequestTimeouts(t)
	runAsVersion(t, version)
	s := loadStartupConfig()
	return newStartupModel(s, ""), s, path
}

func keepRequestTimeouts(t *testing.T) {
	t.Helper()
	original := appcontext.DefaultTimeouts
	t.Cleanup(func() { appcontext.DefaultTimeouts = original })
}

func runAsVersion(t *testing.T, version string) {
	t.Helper()
	original := appVersion
	t.Cleanup(func() { appVersion = original })
	appVersion = version
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestStartup_UnparsableConfigIsNotOverwritten(t *testing.T) {
	broken := "# my settings\n[appearance\ntheme = \"dracula\"\n"

	m, s, path := startWithConfigFile(t, broken, "2.21.0")

	if got := readFile(t, path); got != broken {
		t.Errorf("config file changed:\n%s", got)
	}
	if m.state.UI.ShowWhatsNew {
		t.Error("what's new shows although last_seen_version is unknown")
	}
	if s.cfg.DefaultView != "" {
		t.Errorf("default_view = %q, want the apps default for an unreadable file", s.cfg.DefaultView)
	}
	if w := m.state.Modals.ConfigLoadWarning; w == nil || !strings.Contains(*w, strconv.Quote(path)) {
		t.Errorf("want a warning that names %s, got %v", path, w)
	}
}

func TestStartup_UnreadableConfigWarningShowsAfterAppsLoad(t *testing.T) {
	m, _, path := startWithConfigFile(t, "[appearance\n", "dev")

	if got := m.modeAfterAppsLoad(); got != model.ModeDefaultViewWarning {
		t.Fatalf("mode after apps load = %s, want %s", got, model.ModeDefaultViewWarning)
	}
	modal := stripANSI(m.renderDefaultViewWarningModal())
	for _, want := range []string{"Could not read config", filepath.Base(path)} {
		if !strings.Contains(modal, want) {
			t.Errorf("modal lacks %q:\n%s", want, modal)
		}
	}
	if strings.Contains(modal, "default_view") {
		t.Errorf("modal is labelled as a default_view warning:\n%s", modal)
	}
}

func TestStartup_DismissedConfigWarningStaysClosed(t *testing.T) {
	m, _, _ := startWithConfigFile(t, "[appearance\n", "dev")
	m.state.Mode = model.ModeDefaultViewWarning

	m.handleDefaultViewWarningModeKeys(tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.state.Mode != model.ModeNormal {
		t.Errorf("mode = %s, want %s", m.state.Mode, model.ModeNormal)
	}
	// A later apps load (reload, context switch) must not reopen it.
	if got := m.modeAfterAppsLoad(); got != model.ModeNormal {
		t.Errorf("mode after the next apps load = %s, want %s", got, model.ModeNormal)
	}
}

func TestStartup_ReadableConfigGivesNoWarning(t *testing.T) {
	m, _, _ := startWithConfigFile(t, "last_seen_version = \"2.21.0\"\n", "2.21.0")

	if m.state.Modals.ConfigLoadWarning != nil {
		t.Errorf("unexpected warning: %s", *m.state.Modals.ConfigLoadWarning)
	}
	if got := m.modeAfterAppsLoad(); got != model.ModeNormal {
		t.Errorf("mode after apps load = %s, want %s", got, model.ModeNormal)
	}
}

func TestStartup_UpgradeRecordsVersionAndKeepsSettings(t *testing.T) {
	m, _, path := startWithConfigFile(t,
		"last_seen_version = \"2.18.0\"\n[diff]\nviewer = \"meld {left} {right}\"\n", "2.21.0")

	got := readFile(t, path)
	for _, want := range []string{"last_seen_version = '2.21.0'", "viewer = 'meld {left} {right}'"} {
		if !strings.Contains(got, want) {
			t.Errorf("config lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "default_view") {
		t.Errorf("a 2.18 user must not get a pinned default_view:\n%s", got)
	}
	if !m.state.UI.ShowWhatsNew {
		t.Error("what's new does not show after an upgrade")
	}
}

func TestStartup_PreTrackingUserGetsClustersPinned(t *testing.T) {
	m, s, path := startWithConfigFile(t, "[diff]\nviewer = \"meld {left} {right}\"\n", "2.21.0")

	got := readFile(t, path)
	for _, want := range []string{"last_seen_version = '2.21.0'", "default_view = 'clusters'", "apps view by default", "viewer = 'meld"} {
		if !strings.Contains(got, want) {
			t.Errorf("config lacks %q:\n%s", want, got)
		}
	}
	if s.cfg.DefaultView != "clusters" || !m.state.UI.ShowWhatsNew {
		t.Errorf("default_view = %q, what's new = %v", s.cfg.DefaultView, m.state.UI.ShowWhatsNew)
	}
}

func TestStartup_FreshInstallRecordsVersionQuietly(t *testing.T) {
	m, _, path := startWithConfigFile(t, "", "2.21.0")

	got := readFile(t, path)
	if !strings.Contains(got, "last_seen_version = '2.21.0'") || strings.Contains(got, "default_view") {
		t.Errorf("fresh install config:\n%s", got)
	}
	if m.state.UI.ShowWhatsNew {
		t.Error("what's new shows on a fresh install")
	}
}

func TestStartup_SameVersionOrDevBuildSavesNothing(t *testing.T) {
	for _, version := range []string{"2.21.0", "dev"} {
		t.Run(version, func(t *testing.T) {
			content := "# keep me\nlast_seen_version = \"2.21.0\"\n"

			m, _, path := startWithConfigFile(t, content, version)

			if got := readFile(t, path); got != content {
				t.Errorf("config file changed:\n%s", got)
			}
			if m.state.UI.ShowWhatsNew {
				t.Error("what's new shows without an upgrade")
			}
		})
	}
}
