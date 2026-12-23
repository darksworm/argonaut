package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/config"
)

func TestL8_DeltaTipLeavesAnIdleScreenAfterTwentySeconds(t *testing.T) {
	m := buildDeltaHintTestModel(t, 200)
	synctest.Test(t, func(t *testing.T) {
		offered := time.Now()

		msg := m.maybeOfferDeltaHint()()

		if _, ok := msg.(deltaHintExpiredMsg); !ok {
			t.Fatalf("message = %T, want deltaHintExpiredMsg", msg)
		}
		if shown := time.Since(offered); shown != 20*time.Second {
			t.Errorf("the redraw arrived after %s, want 20s", shown)
		}
		if line := stripANSI(m.renderStatusLine()); strings.Contains(line, "Tip:") {
			t.Errorf("the redraw still shows the tip: %q", line)
		}
	})
}

func TestL8_DebianBefore13AndUbuntuBefore2310HaveNoGitDeltaPackage(t *testing.T) {
	for _, tc := range []struct {
		distro, codename, want string
	}{
		{"debian", "buster", ""},
		{"debian", "bullseye", ""},
		{"debian", "bookworm", ""},
		{"debian", "trixie", "sudo apt install git-delta"},
		{"ubuntu", "bionic", ""},
		{"ubuntu", "focal", ""},
		{"ubuntu", "jammy", ""},
		{"ubuntu", "mantic", "sudo apt install git-delta"},
	} {
		env := installEnv{GOOS: "linux", OSID: tc.distro, Codenames: []string{tc.codename}}
		if got := deltaInstallCommand(env); got != tc.want {
			t.Errorf("%s %s: command = %q, want %q", tc.distro, tc.codename, got, tc.want)
		}
	}
}

func TestL8_DiffToolSummaryKeepsFiftyCellsAndShortensFiftyOne(t *testing.T) {
	for _, tc := range []struct {
		cells int
		want  string
	}{
		{50, "viewer: " + strings.Repeat("x", 42)},
		{51, "viewer: " + strings.Repeat("x", 41) + "…"},
	} {
		viewer := strings.Repeat("x", tc.cells-lipgloss.Width("viewer: "))
		cfg := &config.ArgonautConfig{Diff: config.DiffConfig{Viewer: viewer}}
		if got := diffToolSummary(cfg, false); got != tc.want {
			t.Errorf("%d cells: summary = %q, want %q", tc.cells, got, tc.want)
		}
	}
}

func TestL8_LongDiffViewerStaysOnOneHelpLineAtEightyColumns(t *testing.T) {
	m := buildDeltaHintTestModel(t, 80)
	m.state.Terminal.Rows = 60
	m.config.Diff.Viewer = strings.Repeat("word ", 20)
	m.handleShowHelp()

	want := "diffs: " + m.diffToolSummary()

	if help := stripANSI(m.renderHelpModal()); !strings.Contains(help, want) {
		t.Errorf("help does not hold %q on one line:\n%s", want, help)
	}
}

func TestL8_ShortenToCountsCellsNotRunes(t *testing.T) {
	for _, tc := range []struct {
		text  string
		width int
		want  string
	}{
		{"表表表", 6, "表表表"},
		{"表表表", 5, "表表…"},
		{"表表表", 4, "表…"},
	} {
		if got := shortenTo(tc.text, tc.width); got != tc.want {
			t.Errorf("shortenTo(%q, %d) = %q, want %q", tc.text, tc.width, got, tc.want)
		}
	}
}
