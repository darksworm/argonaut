package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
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
		{"Rocky needs EPEL, so no command", installEnv{GOOS: "linux", OSID: "rocky", OSIDLike: "rhel centos fedora"}, ""},
		{"RHEL needs EPEL, so no command", installEnv{GOOS: "linux", OSID: "rhel", OSIDLike: "fedora"}, ""},
		{"Oracle Linux needs EPEL, so no command", installEnv{GOOS: "linux", OSID: "ol", OSIDLike: "fedora"}, ""},
		{"Debian 12 has no git-delta", installEnv{GOOS: "linux", OSID: "debian", Codenames: []string{"bookworm"}}, ""},
		{"Debian 13", installEnv{GOOS: "linux", OSID: "debian", Codenames: []string{"trixie"}}, "sudo apt install git-delta"},
		{"Ubuntu 22.04 has no git-delta", installEnv{GOOS: "linux", OSID: "ubuntu", OSIDLike: "debian", Codenames: []string{"jammy"}}, ""},
		{"Ubuntu 24.04", installEnv{GOOS: "linux", OSID: "ubuntu", OSIDLike: "debian", Codenames: []string{"noble"}}, "sudo apt install git-delta"},
		{"Linux Mint 21 is based on jammy", installEnv{GOOS: "linux", OSID: "linuxmint", OSIDLike: "ubuntu debian", Codenames: []string{"vanessa", "jammy"}}, ""},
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
	content := "NAME=\"Linux Mint\"\nID=linuxmint\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=\"21.3\"\n" +
		"VERSION_CODENAME=virginia\nUBUNTU_CODENAME=jammy\n"

	got := parseOSRelease(content)

	want := installEnv{OSID: "linuxmint", OSIDLike: "ubuntu debian", Codenames: []string{"virginia", "jammy"}}
	if got.OSID != want.OSID || got.OSIDLike != want.OSIDLike || strings.Join(got.Codenames, ",") != strings.Join(want.Codenames, ",") {
		t.Errorf("parseOSRelease() = %+v, want %+v", got, want)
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
	// A fake less that exits at once: real less would wait for a key when
	// go test runs in a terminal.
	binDir := t.TempDir()
	lessThatNeverWaitsForAKey := []byte("#!/bin/sh\ncat >/dev/null\n")
	if err := os.WriteFile(filepath.Join(binDir, "less"), lessThatNeverWaitsForAKey, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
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

	runCommand(t, m, "delta-hint on")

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
		{"plain diffs", config.DiffConfig{}, false, "plain"},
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

const brokenConfig = "# my settings\n[diff\nviewer = \"meld {left} {right}\"\n"

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := os.Getenv("ARGONAUT_CONFIG")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDeltaHintCommand_OffConfirmsInTheStatusBar(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)

	m = runCommand(t, m, "delta-hint off")

	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "Delta tip turned off") {
		t.Errorf("expected a visible confirmation, got %q", line)
	}
}

func TestDeltaHintCommand_OffWithUnparsableConfigKeepsTheFile(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	path := writeConfigFile(t, brokenConfig)
	m.Update(pagerDoneMsg{Diff: true})

	m = runCommand(t, m, "delta-hint off")

	if got, _ := os.ReadFile(path); string(got) != brokenConfig {
		t.Errorf("config file changed:\n%s", got)
	}
	line := stripANSI(m.renderStatusLine())
	if strings.Contains(line, "git-delta") {
		t.Errorf("expected the tip off for this session, got %q", line)
	}
	if !strings.Contains(line, "Could not read config") {
		t.Errorf("expected a visible read error, got %q", line)
	}
}

func TestDeltaHintCommand_OffWhenConfigIsReadOnlyNamesTheKey(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	path := writeConfigFile(t, "[diff]\n")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Skip("running as a user that can write read-only files")
	}

	m = runCommand(t, m, "delta-hint off")

	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "delta_hint = false") {
		t.Errorf("expected the save error to name the key to set, got %q", line)
	}
}

func TestDeltaHint_FitsAnEightyColumnTerminal(t *testing.T) {
	m := buildDeltaHintTestModel(t, 80)

	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "Tip: install delta • :delta-hint off") {
		t.Errorf("expected the shortest tip at 80 columns, got %q", line)
	}
}

func TestDeltaHint_TooNarrowToShowDoesNotUseUpASession(t *testing.T) {
	m := buildDeltaHintTestModel(t, 40)

	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "delta") {
		t.Errorf("expected no tip at 40 columns, got %q", line)
	}
	if got := loadSavedConfig(t).Diff.DeltaHintShown; got != 0 {
		t.Errorf("saved delta_hint_shown = %d, want 0 (tip never shown)", got)
	}

	m.state.Terminal.Cols = 200
	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "git-delta") {
		t.Errorf("expected the tip on a later diff in a wider terminal, got %q", line)
	}
}

func TestDeltaHint_TreeViewCountsItsLongerLeftText(t *testing.T) {
	m := buildDeltaHintTestModel(t, 60)
	m.state.Navigation.View = model.ViewTree

	m.Update(pagerDoneMsg{Diff: true})

	shown := strings.Contains(stripANSI(m.renderStatusLine()), "delta")
	counted := loadSavedConfig(t).Diff.DeltaHintShown == 1
	if shown != counted {
		t.Errorf("tip shown=%v but session counted=%v; they must agree", shown, counted)
	}
}

func TestDeltaHint_ReadOnlyConfigStillShowsTheTip(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	path := writeConfigFile(t, "[diff]\n")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}

	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); !strings.Contains(line, "git-delta") {
		t.Errorf("expected the tip although the count cannot be saved, got %q", line)
	}
}

func TestHelpModal_LooksUpDeltaOncePerOpening(t *testing.T) {
	m := buildDeltaHintTestModel(t, 100)
	lookups := 0
	deltaOnPath = func() bool { lookups++; return false }

	m.renderHelpModal()
	m.renderHelpModal()

	if lookups != 1 {
		t.Errorf("deltaOnPath called %d times, want 1", lookups)
	}
}

func TestDiffToolSummary_ShortensALongCommand(t *testing.T) {
	viewer := "code --diff {left} {right} --wait --new-window --disable-extensions --user-data-dir /tmp/x"
	cfg := &config.ArgonautConfig{Diff: config.DiffConfig{Viewer: viewer}}

	got := diffToolSummary(cfg, false)

	if lipgloss.Width(got) > 50 || !strings.HasPrefix(got, "viewer: code --diff") || !strings.HasSuffix(got, "…") {
		t.Errorf("diffToolSummary() = %q, want at most 50 cells ending in …", got)
	}
}

func TestDeltaHint_YieldsToAFooterNoticeWhenSpaceIsShort(t *testing.T) {
	m := buildDeltaHintTestModel(t, 80)
	m.Update(pagerDoneMsg{Diff: true})

	m.showFooterNotice("Delta tip turned on (saved to config)")

	line := stripANSI(m.renderStatusLine())
	for _, want := range []string{"Delta tip turned on (saved to config)", "Ready", "0/0"} {
		if !strings.Contains(line, want) {
			t.Errorf("expected %q in the status line, got %q", want, line)
		}
	}
}

func TestHelpModal_NamesDeltaInstalledSinceHelpWasLastOpened(t *testing.T) {
	m := buildDeltaHintTestModel(t, 100)
	m.handleShowHelp()
	m.renderHelpModal()

	deltaOnPath = func() bool { return true }
	m.state.Mode = model.ModeNormal
	m.handleShowHelp()

	if out := stripANSI(m.renderHelpModal()); !strings.Contains(out, "diffs: delta") {
		t.Errorf("expected help to name delta after it was installed, got:\n%s", out)
	}
}

func TestDeltaHint_SchedulesItsOwnRedrawWhenItExpires(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	origTick := deltaHintTick
	t.Cleanup(func() { deltaHintTick = origTick })
	deltaHintTick = func() tea.Cmd { return func() tea.Msg { return deltaHintExpiredMsg{} } }

	_, cmd := m.Update(pagerDoneMsg{Diff: true})

	if cmd == nil {
		t.Fatal("expected a command that redraws the status bar when the tip expires")
	}
	if _, ok := cmd().(deltaHintExpiredMsg); !ok {
		t.Errorf("expected deltaHintExpiredMsg from the command")
	}
}

func TestDeltaHint_StandsOutInTheStatusBar(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	m.Update(pagerDoneMsg{Diff: true})

	line := m.renderStatusLine()

	if !strings.Contains(line, commandChip("sudo apt install git-delta")) {
		t.Errorf("expected the install command as a command chip (like :upgrade), got %q", line)
	}
	if !strings.Contains(line, lipgloss.NewStyle().Bold(true).Foreground(yellowBright).Render("Tip:")) {
		t.Errorf("expected a bold yellow Tip: label, got %q", line)
	}
}

func TestHelpModal_PlainDiffsNudgeTowardsDeltaAndStandOut(t *testing.T) {
	m := buildDeltaHintTestModel(t, 100)
	m.handleShowHelp()

	out := m.renderHelpModal()

	if plain := stripANSI(out); !strings.Contains(plain, "diffs: plain • install delta for coloured diffs • :delta-hint on|off") {
		t.Errorf("expected the diffs line with an install nudge, got:\n%s", plain)
	}
	if !strings.Contains(out, lipgloss.NewStyle().Bold(true).Foreground(yellowBright).Render("plain")) {
		t.Error("expected plain in bold yellow")
	}
	if !strings.Contains(out, lipgloss.NewStyle().Bold(true).Underline(true).Foreground(cyanBright).Hyperlink(deltaInstallURL).Render("delta")) {
		t.Error("expected delta in bold underlined cyan, linked to its install page")
	}
}

func TestHelpModal_DeltaInUseShowsGreen(t *testing.T) {
	m := buildDeltaHintTestModel(t, 100)
	deltaOnPath = func() bool { return true }
	m.handleShowHelp()

	out := m.renderHelpModal()

	if !strings.Contains(out, lipgloss.NewStyle().Bold(true).Foreground(syncedColor).Render("delta")) {
		t.Error("expected delta in bold green when it formats diffs")
	}
	if strings.Contains(stripANSI(out), "install delta") {
		t.Error("expected no install nudge when delta is in use")
	}
}

const deltaURL = "https://dandavison.github.io/delta/installation.html"

func TestDeltaHint_LinksDeltaToItsInstallPage(t *testing.T) {
	for _, cols := range []int{200, 90, 80} {
		m := buildDeltaHintTestModel(t, cols)
		m.Update(pagerDoneMsg{Diff: true})

		line := m.renderStatusLine()

		if !strings.Contains(line, "\x1b]8;;"+deltaURL) {
			t.Errorf("%d cols: expected an OSC 8 link to %s, got %q", cols, deltaURL, line)
		}
		if !strings.Contains(stripANSI(line), "delta") {
			t.Errorf("%d cols: expected the tip text kept, got %q", cols, stripANSI(line))
		}
	}
}

func TestHelpModal_LinksDeltaToItsInstallPage(t *testing.T) {
	m := buildDeltaHintTestModel(t, 100)
	m.handleShowHelp()

	if out := m.renderHelpModal(); !strings.Contains(out, "\x1b]8;;"+deltaURL) {
		t.Error("expected the help line to link delta to its install page")
	}
}

// Another argonaut instance may have used up the last session since this one
// loaded its config; the count on disk decides.
func TestDeltaHint_ChecksTheSavedCountBeforeShowing(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	m.config.Diff.DeltaHintShown = 2 // loaded at startup
	savedByAnotherInstance := config.GetDefaultConfig()
	savedByAnotherInstance.Diff.DeltaHintShown = 3 // written by another instance since
	if err := config.SaveArgonautConfig(savedByAnotherInstance); err != nil {
		t.Fatal(err)
	}

	m.Update(pagerDoneMsg{Diff: true})

	if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "Tip:") {
		t.Errorf("expected no tip once the saved count reached the limit, got %q", line)
	}
	if got := loadSavedConfig(t).Diff.DeltaHintShown; got != 3 {
		t.Errorf("saved delta_hint_shown = %d, want 3", got)
	}
}

func TestDeltaHint_SessionCountKeepsAnUnparsableConfigFile(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	path := writeConfigFile(t, brokenConfig)

	m.Update(pagerDoneMsg{Diff: true})

	if !m.deltaHintOffered {
		t.Fatal("the tip did not show, so the count save never ran")
	}
	if got, _ := os.ReadFile(path); string(got) != brokenConfig {
		t.Errorf("config file changed:\n%s", got)
	}
}
