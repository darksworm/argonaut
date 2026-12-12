package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/config"
)

// buildDeltaHintTestModel returns a model for a plain-diff Debian user
// without delta, with its config file in a temp dir.
func buildDeltaHintTestModel(t *testing.T, cols int) *Model {
	t.Helper()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))

	origOnPath, origEnv := deltaOnPath, detectInstallEnv
	t.Cleanup(func() { deltaOnPath, detectInstallEnv = origOnPath, origEnv })
	deltaOnPath = func() bool { return false }
	detectInstallEnv = func() installEnv { return installEnv{GOOS: "linux", OSID: "debian"} }

	m := buildSyncTestModel(cols, 30)
	m.config = config.GetDefaultConfig()
	return m
}

func loadSavedConfig(t *testing.T) *config.ArgonautConfig {
	t.Helper()
	cfg, err := config.LoadArgonautConfig()
	if err != nil {
		t.Fatalf("LoadArgonautConfig: %v", err)
	}
	return cfg
}

func TestShouldOfferDeltaHint(t *testing.T) {
	off := false
	tests := []struct {
		name             string
		diff             config.DiffConfig
		deltaInstalled   bool
		shownThisSession bool
		want             bool
	}{
		{"plain diff user without delta gets the tip", config.DiffConfig{}, false, false, true},
		{"delta already installed", config.DiffConfig{}, true, false, false},
		{"formatter configured", config.DiffConfig{Formatter: "cat"}, false, false, false},
		{"viewer configured", config.DiffConfig{Viewer: "meld {left} {right}"}, false, false, false},
		{"turned off in config", config.DiffConfig{DeltaHint: &off}, false, false, false},
		{"already shown this session", config.DiffConfig{}, false, true, false},
		{"shown in 2 earlier sessions", config.DiffConfig{DeltaHintShown: 2}, false, false, true},
		{"shown in 3 earlier sessions", config.DiffConfig{DeltaHintShown: 3}, false, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.ArgonautConfig{Diff: tc.diff}
			if got := shouldOfferDeltaHint(cfg, tc.deltaInstalled, tc.shownThisSession); got != tc.want {
				t.Errorf("shouldOfferDeltaHint() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDeltaInstallCommand(t *testing.T) {
	tests := []struct {
		name string
		env  installEnv
		want string
	}{
		{"unknown system has no command", installEnv{GOOS: "linux"}, ""},
		{"macOS with Homebrew", installEnv{GOOS: "darwin", HasBrew: true}, "brew install git-delta"},
		{"macOS without Homebrew", installEnv{GOOS: "darwin"}, ""},
		{"Debian", installEnv{GOOS: "linux", OSID: "debian"}, "sudo apt install git-delta"},
		{"Linux Mint via ID_LIKE", installEnv{GOOS: "linux", OSID: "linuxmint", OSIDLike: "ubuntu debian"}, "sudo apt install git-delta"},
		{"Fedora", installEnv{GOOS: "linux", OSID: "fedora"}, "sudo dnf install git-delta"},
		{"Rocky via ID_LIKE", installEnv{GOOS: "linux", OSID: "rocky", OSIDLike: "rhel centos fedora"}, "sudo dnf install git-delta"},
		{"Arch", installEnv{GOOS: "linux", OSID: "arch"}, "sudo pacman -S git-delta"},
		{"EndeavourOS via ID_LIKE", installEnv{GOOS: "linux", OSID: "endeavouros", OSIDLike: "arch"}, "sudo pacman -S git-delta"},
		{"Alpine", installEnv{GOOS: "linux", OSID: "alpine"}, "sudo apk add delta"},
		{"NixOS", installEnv{GOOS: "linux", OSID: "nixos"}, "nix profile install nixpkgs#delta"},
		{"distro package manager wins over nix", installEnv{GOOS: "linux", OSID: "ubuntu", HasNix: true}, "sudo apt install git-delta"},
		{"unknown distro with nix", installEnv{GOOS: "linux", OSID: "gentoo", HasNix: true}, "nix profile install nixpkgs#delta"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := deltaInstallCommand(tc.env); got != tc.want {
				t.Errorf("deltaInstallCommand() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseOSRelease(t *testing.T) {
	content := "NAME=\"Linux Mint\"\nID=linuxmint\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=\"22\"\n"

	id, idLike := parseOSRelease(content)

	if id != "linuxmint" || idLike != "ubuntu debian" {
		t.Errorf("parseOSRelease() = %q, %q; want %q, %q", id, idLike, "linuxmint", "ubuntu debian")
	}
}

func TestDeltaHint_ShowsAfterDiffClosesAndCountsTheSession(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)

	m.Update(pagerDoneMsg{Diff: true})

	line := stripANSI(m.renderStatusLine())
	if !strings.Contains(line, "sudo apt install git-delta") || !strings.Contains(line, ":delta-hint off") {
		t.Errorf("expected the delta tip with install command and opt-out, got %q", line)
	}
	if got := loadSavedConfig(t).Diff.DeltaHintShown; got != 1 {
		t.Errorf("saved delta_hint_shown = %d, want 1", got)
	}
}

func TestDeltaHint_WaitsWhileWhatsNewNoticeShows(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	m.state.UI.ShowWhatsNew = true
	now := time.Now()
	m.state.UI.WhatsNewShownAt = &now

	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "delta") {
		t.Errorf("expected no delta tip while what's new shows, got %q", line)
	}
	if got := loadSavedConfig(t).Diff.DeltaHintShown; got != 0 {
		t.Errorf("saved delta_hint_shown = %d, want 0 (session not used up)", got)
	}
}

func TestDeltaHint_WaitsWhileUpgradeNoticeShows(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	m.state.UI.IsVersionOutdated = true

	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "delta") {
		t.Errorf("expected no delta tip while the upgrade notice shows, got %q", line)
	}
	if got := loadSavedConfig(t).Diff.DeltaHintShown; got != 0 {
		t.Errorf("saved delta_hint_shown = %d, want 0 (session not used up)", got)
	}
}

func TestDeltaHint_CountsOnlyOncePerSession(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)

	m.Update(pagerDoneMsg{Diff: true})
	m.Update(pagerDoneMsg{Diff: true})

	if got := loadSavedConfig(t).Diff.DeltaHintShown; got != 1 {
		t.Errorf("saved delta_hint_shown = %d, want 1 after two diffs in one session", got)
	}
}

func TestDeltaHint_NotShownAfterLogsOrChangelog(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)

	m.Update(pagerDoneMsg{})

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "delta") {
		t.Errorf("expected no delta tip after a non-diff pager, got %q", line)
	}
}

func TestDeltaHint_NarrowTerminalDropsTheInstallCommand(t *testing.T) {
	m := buildDeltaHintTestModel(t, 90)

	m.Update(pagerDoneMsg{Diff: true})

	line := stripANSI(m.renderStatusLine())
	if !strings.Contains(line, "Tip: install delta for coloured diffs • :delta-hint off") {
		t.Errorf("expected the short tip, got %q", line)
	}
	if strings.Contains(line, "apt") {
		t.Errorf("expected no install command on a narrow terminal, got %q", line)
	}
}

func TestDeltaHint_DisappearsAfterTimeout(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	m.Update(pagerDoneMsg{Diff: true})

	m.deltaHintShownAt = time.Now().Add(-deltaHintTimeout - time.Second)

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "delta") {
		t.Errorf("expected the tip gone after %s, got %q", deltaHintTimeout, line)
	}
}

func TestOpenDiffPager_MarksTheResultAsADiff(t *testing.T) {
	if !inPath("less") {
		t.Skip("less not installed")
	}
	m := buildSyncTestModel(100, 30)

	msg := m.openDiffPager("app - Live vs Desired", "-a\n+b\n")()

	done, ok := msg.(pagerDoneMsg)
	if !ok || !done.Diff || done.Err != nil {
		t.Errorf("expected pagerDoneMsg{Diff: true}, got %#v", msg)
	}
}

func TestDeltaHintCommand_OffHidesTheTipAndPersists(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	m.Update(pagerDoneMsg{Diff: true})

	m = runCommand(t, m, "delta-hint off")

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "git-delta") {
		t.Errorf("expected the tip hidden after :delta-hint off, got %q", line)
	}
	if loadSavedConfig(t).IsDeltaHintEnabled() {
		t.Error("expected delta_hint = false saved to the config file")
	}
	if m.config.IsDeltaHintEnabled() {
		t.Error("expected the running session to stop offering the tip too")
	}
}

func TestDeltaHintCommand_OnReenablesAndResetsTheCount(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	off := false
	saved := config.GetDefaultConfig()
	saved.Diff.DeltaHint = &off
	saved.Diff.DeltaHintShown = 3
	if err := config.SaveArgonautConfig(saved); err != nil {
		t.Fatal(err)
	}
	m.config = saved

	m = runCommand(t, m, "delta-hint on")

	got := loadSavedConfig(t)
	if !got.IsDeltaHintEnabled() || got.Diff.DeltaHintShown != 0 {
		t.Errorf("expected delta_hint on and count reset, got enabled=%v shown=%d",
			got.IsDeltaHintEnabled(), got.Diff.DeltaHintShown)
	}
}

func TestValidateCommand_DeltaHintNeedsOnOrOff(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	for _, cmd := range []string{"delta-hint", "delta-hint maybe", "delta-hint off now"} {
		if m.validateCommand(cmd) {
			t.Errorf(":%s should be invalid", cmd)
		}
	}
	for _, cmd := range []string{"delta-hint on", "delta-hint OFF"} {
		if !m.validateCommand(cmd) {
			t.Errorf(":%s should be valid", cmd)
		}
	}
}

func TestDiffToolSummary(t *testing.T) {
	tests := []struct {
		name           string
		diff           config.DiffConfig
		deltaInstalled bool
		want           string
	}{
		{"plain diffs", config.DiffConfig{}, false, "plain (install delta for coloured diffs)"},
		{"delta found on PATH", config.DiffConfig{}, true, "delta"},
		{"formatter configured", config.DiffConfig{Formatter: "diff-so-fancy"}, true, "formatter: diff-so-fancy"},
		{"viewer wins over formatter", config.DiffConfig{Viewer: "meld {left} {right}", Formatter: "cat"}, false, "viewer: meld {left} {right}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.ArgonautConfig{Diff: tc.diff}
			if got := diffToolSummary(cfg, tc.deltaInstalled); got != tc.want {
				t.Errorf("diffToolSummary() = %q, want %q", got, tc.want)
			}
		})
	}
}
