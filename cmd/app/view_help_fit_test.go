package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const helpCloseHintText = "Press ?, q or Esc to close"

func pinDiffTool(t *testing.T, onPath bool) {
	t.Helper()
	orig := deltaOnPath
	t.Cleanup(func() { deltaOnPath = orig })
	deltaOnPath = func() bool { return onPath }
}

func helpModel(cols, rows int) *Model {
	m := buildBaseModel(cols, rows)
	m.handleShowHelp()
	return m
}

func helpKey(s string) tea.KeyPressMsg {
	switch s {
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func pressHelpKeys(t *testing.T, m *Model, keys ...string) *Model {
	t.Helper()
	for _, k := range keys {
		next, _ := m.Update(helpKey(k))
		m = next.(*Model)
	}
	return m
}

func assertHelpFits(t *testing.T, out string, cols, rows int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != rows {
		t.Fatalf("%dx%d: got %d lines, want %d\n%s", cols, rows, len(lines), rows, out)
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w > cols {
			t.Fatalf("%dx%d: line %d is %d wide, want <= %d: %q", cols, rows, i, w, cols, l)
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(lines[rows-2]), "╰") {
		t.Fatalf("%dx%d: bottom border not on line %d: %q\n%s", cols, rows, rows-2, lines[rows-2], out)
	}
	if !strings.Contains(strings.Join(lines[:rows-1], "\n"), helpCloseHintText) {
		t.Fatalf("%dx%d: close hint missing\n%s", cols, rows, out)
	}
}

func TestHelpModal_FitsTerminal(t *testing.T) {
	for _, onPath := range []bool{false, true} {
		pinDiffTool(t, onPath)
		for _, cols := range []int{40, 45, 50, 59, 60, 61, 70, 80, 100, 120, 200} {
			for _, rows := range []int{8, 10, 12, 16, 20, 24, 28, 29, 30, 31, 40, 60} {
				m := helpModel(cols, rows)
				assertHelpFits(t, stripANSI(m.renderHelpModal()), cols, rows)
				m = pressHelpKeys(t, m, "G")
				assertHelpFits(t, stripANSI(m.renderHelpModal()), cols, rows)
			}
		}
	}
}

func TestHelpModal_TinyTerminalKeepsFrame(t *testing.T) {
	pinDiffTool(t, false)
	for _, sz := range [][2]int{{20, 6}, {30, 8}, {39, 12}} {
		cols, rows := sz[0], sz[1]
		out := stripANSI(helpModel(cols, rows).renderHelpModal())
		lines := strings.Split(out, "\n")
		if len(lines) != rows {
			t.Fatalf("%dx%d: got %d lines, want %d\n%s", cols, rows, len(lines), rows, out)
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > cols {
				t.Fatalf("%dx%d: line %d is %d wide: %q", cols, rows, i, w, l)
			}
		}
	}
}

var helpSectionTitles = []string{"GENERAL", "NAVIGATION", "VIEWS", "APPS VIEW", "TREE VIEW", "COMMANDS"}

func helpInnerLines(out string) []string {
	var inner []string
	for _, l := range strings.Split(out, "\n") {
		start := strings.Index(l, "│")
		end := strings.LastIndex(l, "│")
		if start < 0 || end <= start {
			continue
		}
		body := l[start+len("│") : end]
		inner = append(inner, strings.TrimPrefix(body, " "))
	}
	return inner
}

func startsWithSectionTitle(line string) bool {
	for _, title := range helpSectionTitles {
		if strings.HasPrefix(line, title) {
			return true
		}
	}
	return false
}

func TestHelpModal_WrappedRowsStayIndented(t *testing.T) {
	pinDiffTool(t, false)
	for _, cols := range []int{40, 50, 59, 60, 70, 80, 100} {
		titleColumn, gap := 12, 1
		minIndent := titleColumn + gap
		if cols < 60 {
			minIndent = 2
		}
		m := helpModel(cols, 200)
		for _, line := range helpInnerLines(stripANSI(m.renderHelpModal())) {
			trimmed := strings.TrimLeft(line, " ")
			if trimmed == "" || startsWithSectionTitle(line) || strings.HasPrefix(trimmed, "Press ?") {
				continue
			}
			if indent := len(line) - len(trimmed); indent < minIndent {
				t.Errorf("%d cols: line indented %d, want >= %d: %q", cols, indent, minIndent, line)
			}
		}
	}
}

func TestHelpModal_WrappedRowHasHangingIndent(t *testing.T) {
	pinDiffTool(t, false)
	out := stripANSI(helpModel(80, 200).renderHelpModal())
	titleColumn, gap, hangingIndent := 12, 1, 2
	want := strings.Repeat(" ", titleColumn+gap+hangingIndent) + ":rollback [app]"
	for _, line := range helpInnerLines(out) {
		if strings.HasPrefix(line, want) {
			return
		}
	}
	t.Fatalf("APPS VIEW row should wrap \":rollback [app]\" with a 2-cell hanging indent\n%s", out)
}

func TestHelpModal_ScrollsWithKeys(t *testing.T) {
	pinDiffTool(t, false)
	m := helpModel(80, 20)
	if strings.Contains(stripANSI(m.renderHelpModal()), "COMMANDS") {
		t.Fatal("80x20 should not show the last section before scrolling")
	}

	m = pressHelpKeys(t, m, "j", "j")
	if got := m.state.Modals.HelpScrollOffset; got != 2 {
		t.Fatalf("offset after j j = %d, want 2", got)
	}
	m = pressHelpKeys(t, m, "k")
	if got := m.state.Modals.HelpScrollOffset; got != 1 {
		t.Fatalf("offset after k = %d, want 1", got)
	}

	m = pressHelpKeys(t, m, "G")
	end := m.state.Modals.HelpScrollOffset
	out := stripANSI(m.renderHelpModal())
	if !strings.Contains(out, "COMMANDS") || !strings.Contains(out, helpCloseHintText) {
		t.Fatalf("after G the last section and close hint should show\n%s", out)
	}
	m = pressHelpKeys(t, m, "j", "j", "pgdown")
	if got := m.state.Modals.HelpScrollOffset; got != end {
		t.Fatalf("offset past the end = %d, want clamped to %d", got, end)
	}
	m = pressHelpKeys(t, m, "k")
	if got := m.state.Modals.HelpScrollOffset; got != end-1 {
		t.Fatalf("k at the end should move up at once: offset %d, want %d", got, end-1)
	}
	m = pressHelpKeys(t, m, "g", "g")
	if got := m.state.Modals.HelpScrollOffset; got != 0 {
		t.Fatalf("offset after gg = %d, want 0", got)
	}
}

func TestHelpModal_GTimerStaysInHelp(t *testing.T) {
	pinDiffTool(t, false)
	m := buildBaseModel(80, 20)
	m.state.Mode = model.ModeNormal
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = []model.App{{Name: "a"}, {Name: "b"}, {Name: "c"}}

	m = pressHelpKeys(t, m, "j", "j", "?", "g", "q", "g")
	if got := m.state.Navigation.SelectedIdx; got != 2 {
		t.Fatalf("list g after help g moved the cursor to %d, want 2 (they share the gg timer)", got)
	}

	m = pressHelpKeys(t, m, "?", "j", "j", "g")
	if got := m.state.Modals.HelpScrollOffset; got != 2 {
		t.Fatalf("help g after list g scrolled to %d, want 2 (they share the gg timer)", got)
	}
}

func TestHelpModal_MultilineFormatterKeepsFrame(t *testing.T) {
	pinDiffTool(t, false)
	for _, formatter := range []string{"cat\n", "sed 1d\ncat"} {
		for _, sz := range [][2]int{{80, 20}, {120, 40}, {50, 30}} {
			cols, rows := sz[0], sz[1]
			m := buildBaseModel(cols, rows)
			m.config = config.GetDefaultConfig()
			m.config.Diff.Formatter = formatter
			m.handleShowHelp()
			for i, line := range m.helpBodyLines(m.helpTextArea(m.renderStatusLine()).width) {
				if strings.Contains(line, "\n") {
					t.Fatalf("%q at %dx%d: body line %d spans several lines: %q", formatter, cols, rows, i, line)
				}
			}
			assertHelpFits(t, stripANSI(m.renderHelpModal()), cols, rows)
			m = pressHelpKeys(t, m, "G")
			assertHelpFits(t, stripANSI(m.renderHelpModal()), cols, rows)
		}
	}
}

func TestHelpModal_ReopenStartsAtTop(t *testing.T) {
	pinDiffTool(t, false)
	m := pressHelpKeys(t, helpModel(80, 20), "G", "q")
	if m.state.Mode != model.ModeNormal {
		t.Fatalf("q should close help, mode = %v", m.state.Mode)
	}
	m.handleShowHelp()
	if got := m.state.Modals.HelpScrollOffset; got != 0 {
		t.Fatalf("reopened help offset = %d, want 0", got)
	}
}

func TestHelpModal_NoScrollWhenContentFits(t *testing.T) {
	pinDiffTool(t, false)
	m := pressHelpKeys(t, helpModel(120, 40), "j", "G")
	if got := m.state.Modals.HelpScrollOffset; got != 0 {
		t.Fatalf("offset = %d, want 0 when the help fits", got)
	}
}

func TestHelpModal_ResizeClampsOffset(t *testing.T) {
	pinDiffTool(t, false)
	m := pressHelpKeys(t, helpModel(60, 10), "G")
	m.state.Terminal.Rows = 24
	assertHelpFits(t, stripANSI(m.renderHelpModal()), 60, 24)
	m = pressHelpKeys(t, m, "k")
	out := stripANSI(m.renderHelpModal())
	assertHelpFits(t, out, 60, 24)
	if !strings.Contains(out, "COMMANDS") {
		t.Fatalf("k after a resize should scroll from the clamped end\n%s", out)
	}
}

func TestHelpWindowFooter_NoScrollHintWhenAllShown(t *testing.T) {
	got := stripANSI(helpWindow{offset: 0, end: 25, total: 25}.footer(94))
	if got != helpCloseHintText {
		t.Fatalf("footer = %q, want just the close hint", got)
	}
}

func TestGolden_HelpModalSizes(t *testing.T) {
	pinDiffTool(t, false)
	for _, sz := range [][2]int{{80, 20}, {60, 24}, {120, 40}, {40, 16}} {
		cols, rows := sz[0], sz[1]
		t.Run(fmt.Sprintf("%dx%d", cols, rows), func(t *testing.T) {
			out := stripANSI(helpModel(cols, rows).renderHelpModal())
			compareWithGolden(t, fmt.Sprintf("modal_help_%dx%d", cols, rows), out)
		})
	}
}

func TestGolden_HelpModalScrolledToEnd(t *testing.T) {
	pinDiffTool(t, false)
	m := pressHelpKeys(t, helpModel(80, 20), "G")
	compareWithGolden(t, "modal_help_80x20_end", stripANSI(m.renderHelpModal()))
}
