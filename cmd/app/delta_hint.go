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
	deltaHintTimeout     = 20 * time.Second
	maxDeltaHintSessions = 3
)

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

type deltaHintExpiredMsg struct{}

var deltaHintTick = func() tea.Cmd {
	return tea.Tick(deltaHintTimeout, func(time.Time) tea.Msg { return deltaHintExpiredMsg{} })
}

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
		return nil
	}
	if savedConfigRefusesDeltaHint(cfg) {
		return nil
	}
	m.recordDeltaHintShown(cfg, installCmd)
	return deltaHintTick()
}

func (m *Model) deltaHintSlotTaken() bool {
	upgradeShowing := m.state.UI.IsVersionOutdated && m.shouldShowUpgradeNotification()
	whatsNewShowing := m.state.UI.ShowWhatsNew && m.shouldShowWhatsNewNotification()
	return upgradeShowing || whatsNewShowing
}

func savedConfigRefusesDeltaHint(cfg *config.ArgonautConfig) bool {
	saved, err := config.LoadArgonautConfig()
	if err != nil || shouldOfferDeltaHint(saved, false, false) {
		return false
	}
	cfg.Diff.DeltaHint, cfg.Diff.DeltaHintShown = saved.Diff.DeltaHint, saved.Diff.DeltaHintShown
	return true
}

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

func (m *Model) deltaHintVisible() bool {
	return m.deltaHintOffered && time.Since(m.deltaHintShownAt) < deltaHintTimeout
}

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

const deltaInstallURL = "https://dandavison.github.io/delta/installation.html"

func linkToDelta(style lipgloss.Style, text string) string {
	return style.Hyperlink(deltaInstallURL).Render(text)
}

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

func shouldOfferDeltaHint(cfg *config.ArgonautConfig, deltaInstalled, shownThisSession bool) bool {
	if deltaInstalled || shownThisSession || !cfg.IsDeltaHintEnabled() {
		return false
	}
	if cfg.GetDiffViewer() != "" || cfg.GetDiffFormatter() != "" {
		return false
	}
	return cfg.Diff.DeltaHintShown < maxDeltaHintSessions
}

type installEnv struct {
	GOOS      string
	OSID      string
	OSIDLike  string
	Codenames []string
	HasBrew   bool
	HasNix    bool
}

var releasesWithoutGitDelta = map[string]bool{
	"buster": true, "bullseye": true, "bookworm": true,
	"bionic": true, "focal": true, "jammy": true,
}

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

func familyInstallCommand(family string, codenames []string) (cmd string, known bool) {
	switch family {
	case "debian", "ubuntu":
		if hasReleaseWithoutGitDelta(codenames) {
			return "", true
		}
		return "sudo apt install git-delta", true
	case "rhel", "centos", "fedora":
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

func hasReleaseWithoutGitDelta(codenames []string) bool {
	for _, codename := range codenames {
		if releasesWithoutGitDelta[codename] {
			return true
		}
	}
	return false
}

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

const maxDiffToolSummaryWidth = 50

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
