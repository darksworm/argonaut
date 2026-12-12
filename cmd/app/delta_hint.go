package main

import (
	"os"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const (
	// deltaHintTimeout is how long the delta tip stays in the status bar.
	deltaHintTimeout = 20 * time.Second
	// maxDeltaHintSessions caps how many sessions ever show the delta tip.
	maxDeltaHintSessions = 3
)

// Seams for tests: whether delta is installed, and what system this is.
var (
	deltaOnPath      = func() bool { return inPath("delta") }
	detectInstallEnv = func() installEnv {
		env := installEnv{GOOS: runtime.GOOS, HasBrew: inPath("brew"), HasNix: inPath("nix")}
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			env.OSID, env.OSIDLike = parseOSRelease(string(data))
		}
		return env
	}
)

// maybeOfferDeltaHint shows the delta tip after a diff closes when the user
// qualifies (see shouldOfferDeltaHint), and records the session in config.
func (m *Model) maybeOfferDeltaHint() {
	cfg := m.config
	if cfg == nil {
		cfg = config.GetDefaultConfig()
	}
	if !shouldOfferDeltaHint(cfg, deltaOnPath(), m.deltaHintOffered) {
		return
	}
	// Upgrade and what's-new notices own the slot; wait for a later diff.
	upgradeShowing := m.state.UI.IsVersionOutdated && m.shouldShowUpgradeNotification()
	whatsNewShowing := m.state.UI.ShowWhatsNew && m.shouldShowWhatsNewNotification()
	if upgradeShowing || whatsNewShowing {
		return
	}
	m.deltaHintOffered = true
	m.deltaHint = deltaInstallCommand(detectInstallEnv())
	m.deltaHintShownAt = time.Now()

	// Count the session on disk; reload first so other settings are kept.
	saved, err := config.LoadArgonautConfig()
	if err != nil {
		cblog.With("component", "diff").Warn("Could not load config for delta tip", "err", err)
		return
	}
	saved.Diff.DeltaHintShown++
	cfg.Diff.DeltaHintShown = saved.Diff.DeltaHintShown
	if err := config.SaveArgonautConfig(saved); err != nil {
		cblog.With("component", "diff").Warn("Could not save delta tip count", "err", err)
	}
}

// deltaHintVisible reports whether the delta tip is on screen now.
func (m *Model) deltaHintVisible() bool {
	return m.deltaHintOffered && time.Since(m.deltaHintShownAt) < deltaHintTimeout
}

// deltaHintText returns the tip for the given free width: with the install
// command when it fits, a short form otherwise, or "" when nothing fits.
func deltaHintText(installCmd string, width int) string {
	const optOut = " • :delta-hint off"
	if installCmd != "" {
		long := "Tip: coloured side-by-side diffs with delta: " + installCmd + optOut
		if lipgloss.Width(long) <= width {
			return long
		}
	}
	short := "Tip: install delta for coloured diffs" + optOut
	if lipgloss.Width(short) <= width {
		return short
	}
	return ""
}

// shouldOfferDeltaHint reports whether the "install delta" tip may show after
// a diff closes. Users who chose their own diff tool, already have delta, or
// turned the tip off never see it; everyone else sees it once per session in
// at most maxDeltaHintSessions sessions.
func shouldOfferDeltaHint(cfg *config.ArgonautConfig, deltaInstalled, shownThisSession bool) bool {
	if deltaInstalled || shownThisSession || !cfg.IsDeltaHintEnabled() {
		return false
	}
	if cfg.GetDiffViewer() != "" || cfg.GetDiffFormatter() != "" {
		return false
	}
	return cfg.Diff.DeltaHintShown < maxDeltaHintSessions
}

// installEnv describes the system for picking a delta install command.
type installEnv struct {
	GOOS     string
	OSID     string // ID from /etc/os-release
	OSIDLike string // ID_LIKE from /etc/os-release
	HasBrew  bool
	HasNix   bool
}

// deltaInstallCommand returns the command that installs delta on this system,
// or "" when it cannot tell (the tip then names delta without a command).
func deltaInstallCommand(env installEnv) string {
	if env.GOOS == "darwin" {
		if env.HasBrew {
			return "brew install git-delta"
		}
		return ""
	}
	families := append([]string{env.OSID}, strings.Fields(env.OSIDLike)...)
	for _, f := range families {
		switch f {
		case "debian", "ubuntu":
			return "sudo apt install git-delta"
		case "fedora", "rhel":
			return "sudo dnf install git-delta"
		case "arch":
			return "sudo pacman -S git-delta"
		case "alpine":
			return "sudo apk add delta"
		case "nixos":
			return "nix profile install nixpkgs#delta"
		}
	}
	if env.HasNix {
		return "nix profile install nixpkgs#delta"
	}
	return ""
}

// parseOSRelease returns the ID and ID_LIKE values of an os-release file.
func parseOSRelease(content string) (id, idLike string) {
	for _, line := range strings.Split(content, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		value = strings.Trim(value, `"'`)
		switch key {
		case "ID":
			id = value
		case "ID_LIKE":
			idLike = value
		}
	}
	return id, idLike
}

// handleDeltaHintCommand applies ":delta-hint on|off" and saves it to config.
// "on" also resets the session count, so the tip can show again.
func (m *Model) handleDeltaHintCommand(args string) (tea.Model, tea.Cmd) {
	arg := strings.ToLower(strings.TrimSpace(args))
	if arg != "on" && arg != "off" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Usage: :delta-hint on|off"} }
	}
	on := arg == "on"

	saved, err := config.LoadArgonautConfig()
	if err != nil {
		cblog.Warn("Could not load config, using defaults", "err", err)
		saved = config.GetDefaultConfig()
	}
	saved.Diff.DeltaHint = &on
	if on {
		saved.Diff.DeltaHintShown = 0
	}
	if m.config != nil {
		m.config.Diff.DeltaHint = &on
		m.config.Diff.DeltaHintShown = saved.Diff.DeltaHintShown
	}
	if !on {
		m.deltaHintShownAt = time.Time{}
	}
	if err := config.SaveArgonautConfig(saved); err != nil {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Could not save config: " + err.Error()} }
	}
	status := "Delta tip turned " + arg + " (saved to config)"
	return m, func() tea.Msg { return model.StatusChangeMsg{Status: status} }
}

// diffToolSummary names the diff tool in use, for the help screen.
func diffToolSummary(cfg *config.ArgonautConfig, deltaInstalled bool) string {
	switch {
	case cfg.GetDiffViewer() != "":
		return "viewer: " + cfg.GetDiffViewer()
	case cfg.GetDiffFormatter() != "":
		return "formatter: " + cfg.GetDiffFormatter()
	case deltaInstalled:
		return "delta"
	default:
		return "plain (install delta for coloured diffs)"
	}
}

// diffToolSummary names the diff tool this session uses.
func (m *Model) diffToolSummary() string {
	cfg := m.config
	if cfg == nil {
		cfg = config.GetDefaultConfig()
	}
	return diffToolSummary(cfg, deltaOnPath())
}
