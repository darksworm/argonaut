package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
)

const (
	// deltaHintTimeout is how long the delta tip stays in the status bar.
	deltaHintTimeout = 20 * time.Second
	// maxDeltaHintSessions caps how many sessions ever show the delta tip.
	maxDeltaHintSessions = 3
)

// Seams for tests: whether delta is installed, and what system this is.
var (
	deltaOnPath      = func() bool { _, ok := findDelta(); return ok }
	detectInstallEnv = func() installEnv {
		var env installEnv
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			env = parseOSRelease(string(data))
		}
		env.GOOS, env.HasBrew, env.HasNix = runtime.GOOS, inPath("brew"), inPath("nix")
		return env
	}
)

// deltaHintExpiredMsg arrives when the delta tip's time is up. Handling it
// redraws the status bar, so the tip goes away on an idle screen too.
type deltaHintExpiredMsg struct{}

// deltaHintTick schedules deltaHintExpiredMsg; a variable so tests skip the wait.
var deltaHintTick = func() tea.Cmd {
	return tea.Tick(deltaHintTimeout, func(time.Time) tea.Msg { return deltaHintExpiredMsg{} })
}

// maybeOfferDeltaHint shows the delta tip after a diff closes when the user
// qualifies (see shouldOfferDeltaHint), and records the session in config.
// It returns the command that clears the tip, or nil when no tip shows.
func (m *Model) maybeOfferDeltaHint() tea.Cmd {
	cfg := m.config
	if cfg == nil {
		cfg = config.GetDefaultConfig()
	}
	if !shouldOfferDeltaHint(cfg, deltaOnPath(), m.deltaHintOffered) {
		return nil
	}
	if m.deltaHintSlotTaken() {
		return nil
	}
	installCmd := deltaInstallCommand(detectInstallEnv())
	if deltaHintText(installCmd, m.deltaHintWidth()) == "" {
		return nil // too narrow to show; keep the session for a later diff
	}
	if savedConfigRefusesDeltaHint(cfg) {
		return nil
	}
	m.recordDeltaHintShown(cfg, installCmd)
	return deltaHintTick()
}

// deltaHintSlotTaken reports whether an upgrade or what's-new notice holds
// the status bar slot the delta tip would use.
func (m *Model) deltaHintSlotTaken() bool {
	// Upgrade and what's-new notices own the slot; wait for a later diff.
	upgradeShowing := m.state.UI.IsVersionOutdated && m.shouldShowUpgradeNotification()
	whatsNewShowing := m.state.UI.ShowWhatsNew && m.shouldShowWhatsNewNotification()
	return upgradeShowing || whatsNewShowing
}

// savedConfigRefusesDeltaHint reports whether the saved config file says
// no to the tip, and copies its tip settings into cfg when it does.
func savedConfigRefusesDeltaHint(cfg *config.ArgonautConfig) bool {
	// Another argonaut instance may have used up the last session or turned
	// the tip off since this one loaded its config: the saved file decides.
	saved, err := config.LoadArgonautConfig()
	if err != nil || shouldOfferDeltaHint(saved, false, false) {
		return false
	}
	cfg.Diff.DeltaHint, cfg.Diff.DeltaHintShown = saved.Diff.DeltaHint, saved.Diff.DeltaHintShown
	return true
}

// recordDeltaHintShown shows the tip for this session and counts the
// session in the config file and in cfg.
func (m *Model) recordDeltaHintShown(cfg *config.ArgonautConfig, installCmd string) {
	m.deltaHintOffered = true
	m.deltaHint = installCmd
	m.deltaHintShownAt = time.Now()

	err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) {
		c.Diff.DeltaHintShown++
		cfg.Diff.DeltaHintShown = c.Diff.DeltaHintShown
	})
	if err != nil {
		cblog.With("component", "diff").Warn("Could not save delta tip count", "err", err)
	}
}

// deltaHintVisible reports whether the delta tip is on screen now.
func (m *Model) deltaHintVisible() bool {
	return m.deltaHintOffered && time.Since(m.deltaHintShownAt) < deltaHintTimeout
}

// deltaHintText returns the longest tip that fits the given free width: with
// the install command, then two shorter forms, or "" when nothing fits.
func deltaHintText(installCmd string, width int) string {
	const optOut = " • :delta-hint off"
	if installCmd != "" {
		long := "Tip: coloured side-by-side diffs with delta: " + installCmd + optOut
		if lipgloss.Width(long) <= width {
			return long
		}
	}
	for _, tip := range []string{"Tip: install delta for coloured diffs", "Tip: install delta"} {
		if lipgloss.Width(tip+optOut) <= width {
			return tip + optOut
		}
	}
	return ""
}

// deltaInstallURL is delta's installation page; "delta" links to it in the
// tip and the help screen.
const deltaInstallURL = "https://dandavison.github.io/delta/installation.html"

// linkToDelta renders text in style as a terminal hyperlink (OSC 8) to
// deltaInstallURL. Terminals without hyperlink support show plain text.
func linkToDelta(style lipgloss.Style, text string) string {
	return style.Hyperlink(deltaInstallURL).Render(text)
}

// styleDeltaHint colours a tip from deltaHintText so it stands out: a bold
// "Tip:" label, bright text, the install command as a command chip and the
// off switch in the command colour.
func styleDeltaHint(tip, installCmd string) string {
	const label, optOut = "Tip:", ":delta-hint off"
	message := strings.TrimSuffix(strings.TrimPrefix(tip, label), " • "+optOut)
	command := ""
	if installCmd != "" && strings.HasSuffix(message, installCmd) {
		message, command = strings.TrimSuffix(message, installCmd), commandChip(installCmd)
	}
	text := lipgloss.NewStyle().Foreground(whiteBright)
	before, after, found := strings.Cut(message, "delta")
	if found {
		message = text.Render(before) + linkToDelta(text.Underline(true), "delta") + text.Render(after)
	} else {
		message = text.Render(message)
	}
	return lipgloss.NewStyle().Bold(true).Foreground(yellowBright).Render(label) +
		message + command +
		" • " + lipgloss.NewStyle().Foreground(cyanBright).Render(optOut)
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
	GOOS      string
	OSID      string   // ID from /etc/os-release
	OSIDLike  string   // ID_LIKE from /etc/os-release
	Codenames []string // VERSION_CODENAME and UBUNTU_CODENAME from /etc/os-release
	HasBrew   bool
	HasNix    bool
}

// releasesWithoutGitDelta are Debian and Ubuntu releases whose archive has
// no git-delta package (it arrived in Debian 13 and Ubuntu 23.10).
var releasesWithoutGitDelta = map[string]bool{
	"buster": true, "bullseye": true, "bookworm": true,
	"bionic": true, "focal": true, "jammy": true,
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
	if env.OSID == "fedora" {
		return "sudo dnf install git-delta"
	}
	families := append([]string{env.OSID}, strings.Fields(env.OSIDLike)...)
	for _, f := range families {
		if cmd, known := familyInstallCommand(f, env.Codenames); known {
			return cmd
		}
	}
	if env.HasNix {
		return "nix profile install nixpkgs#delta"
	}
	return ""
}

// familyInstallCommand returns the install command for one os-release
// family ("" when that family has no package); known is false for a
// family it does not know.
func familyInstallCommand(family string, codenames []string) (cmd string, known bool) {
	switch family {
	case "debian", "ubuntu":
		if hasReleaseWithoutGitDelta(codenames) {
			return "", true
		}
		return "sudo apt install git-delta", true
	case "rhel", "centos", "fedora":
		// RHEL, its rebuilds and Oracle Linux ship git-delta only in EPEL.
		return "", true
	case "arch":
		return "sudo pacman -S git-delta", true
	case "alpine":
		return "sudo apk add delta", true
	case "nixos":
		return "nix profile install nixpkgs#delta", true
	}
	return "", false
}

// hasReleaseWithoutGitDelta reports whether any codename names a release
// whose archive has no git-delta package.
func hasReleaseWithoutGitDelta(codenames []string) bool {
	for _, codename := range codenames {
		if releasesWithoutGitDelta[codename] {
			return true
		}
	}
	return false
}

// parseOSRelease reads the fields of an os-release file that pick the
// install command.
func parseOSRelease(content string) installEnv {
	var env installEnv
	for _, line := range strings.Split(content, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		env.setOSReleaseField(key, strings.Trim(value, `"'`))
	}
	return env
}

// setOSReleaseField stores one os-release field that picks the install
// command; other keys are ignored.
func (env *installEnv) setOSReleaseField(key, value string) {
	switch key {
	case "ID":
		env.OSID = value
	case "ID_LIKE":
		env.OSIDLike = value
	case "VERSION_CODENAME", "UBUNTU_CODENAME":
		if value != "" {
			env.Codenames = append(env.Codenames, value)
		}
	}
}

// handleDeltaHintCommand applies ":delta-hint on|off" to this session and
// saves it to config. "on" also resets the session count, so the tip can
// show again.
func (m *Model) handleDeltaHintCommand(args string) (tea.Model, tea.Cmd) {
	arg := strings.ToLower(strings.TrimSpace(args))
	if arg != "on" && arg != "off" {
		return m, m.showFooterNotice("Usage: :delta-hint on|off")
	}
	on := arg == "on"

	if m.config == nil {
		m.config = config.GetDefaultConfig()
	}
	m.config.Diff.DeltaHint = &on
	if on {
		m.config.Diff.DeltaHintShown = 0
	} else {
		m.deltaHintShownAt = time.Time{}
	}

	err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) {
		c.Diff.DeltaHint = &on
		c.Diff.DeltaHintShown = m.config.Diff.DeltaHintShown
	})
	if err != nil {
		cblog.With("component", "diff").Warn("Could not save delta_hint", "err", err)
		if errors.Is(err, config.ErrUnreadableConfig) {
			return m, m.showFooterNotice(unreadableConfigNotice("delta tip " + arg))
		}
		return m, m.showFooterNotice(fmt.Sprintf("Could not save config: set delta_hint = %v in %s", on, config.GetArgonautConfigPath()))
	}
	return m, m.showFooterNotice("Delta tip turned " + arg + " (saved to config)")
}

// maxDiffToolSummaryWidth keeps a long viewer or formatter command on one
// line of the help screen.
const maxDiffToolSummaryWidth = 50

// diffToolSummary names the diff tool in use, for the help screen.
func diffToolSummary(cfg *config.ArgonautConfig, deltaInstalled bool) string {
	switch {
	case cfg.GetDiffViewer() != "":
		return shortenTo("viewer: "+cfg.GetDiffViewer(), maxDiffToolSummaryWidth)
	case cfg.GetDiffFormatter() != "":
		return shortenTo("formatter: "+cfg.GetDiffFormatter(), maxDiffToolSummaryWidth)
	case deltaInstalled:
		return "delta"
	default:
		return "plain"
	}
}

// shortenTo cuts s to at most width cells, ending in "…" when cut.
func shortenTo(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes))+1 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// diffToolSummary names the diff tool in use. It is worked out once per
// help opening (handleShowHelp clears it), not on every frame.
func (m *Model) diffToolSummary() string {
	if m.diffToolLabel == "" {
		cfg := m.config
		if cfg == nil {
			cfg = config.GetDefaultConfig()
		}
		m.diffToolLabel = diffToolSummary(cfg, deltaOnPath())
	}
	return m.diffToolLabel
}
