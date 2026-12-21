package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type tandemSize struct{ cols, rows int }

func (s tandemSize) String() string { return fmt.Sprintf("%dx%d", s.cols, s.rows) }

var tandemSizes = []tandemSize{{80, 24}, {100, 30}, {40, 24}, {120, 40}}

func tandemSized(size tandemSize) *Model {
	m := tandemModel()
	m.state.Terminal.Cols, m.state.Terminal.Rows = size.cols, size.rows
	return m
}

func tandemTreeOf(m *Model, count int) {
	app := m.state.Apps[1]
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(app)
	m.treeView = m.newTreeView()
	ns := "api"
	nodes := make([]api.ResourceNode, count)
	for i := range nodes {
		nodes[i] = api.ResourceNode{Kind: "ConfigMap", Name: fmt.Sprintf("cm-%03d", i), Namespace: &ns, Version: "v1",
			UID: fmt.Sprintf("cm-uid-%03d", i), Status: "Synced"}
	}
	m.treeView.UpsertAppTree(app.Name, &api.ResourceTree{Nodes: nodes})
}

func tandemPlainView(m *Model) []string {
	return tandemLines(stripANSI(m.View().Content))
}

func tandemNextLine(lines []string, from int, text string) int {
	for i := max(from, 0); i < len(lines); i++ {
		if strings.Contains(lines[i], text) {
			return i
		}
	}
	return -1
}

func tandemPrevLine(lines []string, from int, text string) int {
	for i := min(from, len(lines)-1); i >= 0; i-- {
		if strings.Contains(lines[i], text) {
			return i
		}
	}
	return -1
}

func tandemBoxHolding(lines []string, marker string) (top, bottom int) {
	at := tandemNextLine(lines, tandemNextLine(lines, 0, "╭"), marker)
	if at < 0 {
		return -1, -1
	}
	top, bottom = tandemPrevLine(lines, at, "╭"), tandemNextLine(lines, at, "╰")
	if top < 0 || bottom < 0 {
		return -1, -1
	}
	return top, bottom
}

func tandemBoxWidth(line string) int {
	start, end := strings.Index(line, "╭"), strings.LastIndex(line, "╮")
	if start < 0 || end < 0 {
		return -1
	}
	return lipgloss.Width(line[start : end+len("╮")])
}

func tandemMark(a, b int) string {
	if a == b {
		return "agree"
	}
	return "DIFFER"
}

func tandemEnterMode(m *Model, mode string) {
	switch mode {
	case "search":
		m.handleEnhancedEnterSearchMode()
	case "command":
		m.handleEnhancedEnterCommandMode()
	}
}

func tandemTreeRows(t *testing.T, size tandemSize, mode string) string {
	t.Helper()
	m := tandemSized(size)
	tandemTreeOf(m, 3*size.rows)
	tandemEnterMode(m, mode)
	lines := tandemPlainView(m)
	top, bottom := tandemBoxHolding(lines, "Application [api]")
	if top < 0 {
		t.Fatalf("%s %s: no box holds the tree:\n%s", size, mode, strings.Join(lines, "\n"))
	}
	rendered, budget := bottom-top-1, m.viewportRowBudget()
	return fmt.Sprintf("tree %s %s: renders %d rows, viewportRowBudget %d: %s\n", mode, size, rendered, budget, tandemMark(rendered, budget))
}

func tandemBarWidth(t *testing.T, size tandemSize, mode string) string {
	t.Helper()
	m := tandemSized(size)
	tandemEnterMode(m, mode)
	marker := map[string]string{"search": "Search", "command": "> "}[mode]
	lines := tandemPlainView(m)
	barTop, _ := tandemBoxHolding(lines, marker)
	mainTop, _ := tandemBoxHolding(lines, "NAME")
	if barTop < 0 || mainTop < 0 || barTop == mainTop {
		t.Fatalf("%s %s: bar or main box not found:\n%s", size, mode, strings.Join(lines, "\n"))
	}
	bar, main := tandemBoxWidth(lines[barTop]), tandemBoxWidth(lines[mainTop])
	return fmt.Sprintf("%s bar %s: width %d, main box %d: %s\n", mode, size, bar, main, tandemMark(bar, main))
}

func tandemCountNames(lines []string, names map[string]bool) int {
	count := 0
	for _, line := range lines {
		for _, field := range strings.Fields(line) {
			count += map[bool]int{true: 1}[names[field]]
		}
	}
	return count
}

func tandemThemeModal(t *testing.T, size tandemSize) *Model {
	t.Helper()
	m, _ := tandemTypeCommand(t, tandemSized(size), "theme")
	if m.state.Mode != model.ModeTheme {
		t.Fatalf("%s: :theme left mode %s", size, m.state.Mode)
	}
	return m
}

func tandemThemeRows(t *testing.T, size tandemSize) string {
	t.Helper()
	m := tandemThemeModal(t, size)
	names := map[string]bool{}
	for _, o := range m.themeOptions {
		names[o.Name] = true
	}
	rendered := tandemCountNames(tandemPlainView(m), names)
	page, total := m.themePageSize(), len(m.themeOptions)
	return fmt.Sprintf("theme modal %s: renders %d of %d themes, themePageSize %d: %s\n", size, rendered, total, page, tandemMark(rendered, min(page, total)))
}

func tandemDiffRows(size tandemSize) string {
	m := tandemSized(size)
	content := make([]string, 3*size.rows)
	for i := range content {
		content[i] = fmt.Sprintf("diff-line-%03d", i)
	}
	m.state.Diff = &model.DiffState{Title: "diff", Content: content}
	m.state.Mode = model.ModeDiff
	rendered := 0
	for _, line := range tandemPlainView(m) {
		if strings.Contains(line, "diff-line-") {
			rendered++
		}
	}
	height := diffContentHeight(size.rows)
	return fmt.Sprintf("diff %s: renders %d lines, diffContentHeight %d: %s\n", size, rendered, height, tandemMark(rendered, height))
}

func tandemLayoutChecks(t *testing.T, size tandemSize) string {
	t.Helper()
	var b strings.Builder
	for _, mode := range []string{"normal", "search", "command"} {
		b.WriteString(tandemTreeRows(t, size, mode))
	}
	b.WriteString(tandemThemeRows(t, size))
	b.WriteString(tandemDiffRows(size))
	b.WriteString(tandemBarWidth(t, size, "search"))
	b.WriteString(tandemBarWidth(t, size, "command"))
	return b.String()
}

func TestTandem_ViewportMatchesRender(t *testing.T) {
	tandemKeepTheme(t)
	tandemTempHome(t)
	var b strings.Builder
	for _, size := range tandemSizes {
		b.WriteString(tandemLayoutChecks(t, size))
	}
	if n := strings.Count(b.String(), "\n"); n < 28 {
		t.Fatalf("made %d layout checks, want at least 28", n)
	}
	compareWithGolden(t, "tandem_viewport_matches_render", b.String())
}

func tandemDownThroughTree(t *testing.T, size tandemSize) int {
	t.Helper()
	m := tandemSized(size)
	count := 2 * size.rows
	tandemTreeOf(m, count)
	for i := 1; i < count; i++ {
		m.handleKeyMsg(charKey("down"))
		want := fmt.Sprintf("cm-%03d", i-1)
		if view := stripANSI(m.View().Content); !strings.Contains(view, want) {
			t.Fatalf("%s: after %d downs the cursor row %s is not on screen:\n%s", size, i, want, view)
		}
	}
	return count - 1
}

func TestTandem_TreeCursorStaysOnScreen(t *testing.T) {
	tandemKeepTheme(t)
	downs := 0
	for _, size := range tandemSizes {
		downs += tandemDownThroughTree(t, size)
	}
	if downs < 100 {
		t.Fatalf("pressed down %d times, want at least 100", downs)
	}
}

func tandemDownThroughThemes(t *testing.T, size tandemSize) int {
	t.Helper()
	m := tandemThemeModal(t, size)
	m.themeNav.SetCursor(0)
	m.syncThemeNavToState()
	for i := 1; i < len(m.themeOptions); i++ {
		m.handleKeyMsg(charKey("down"))
		want := "► " + m.themeOptions[m.themeNav.Cursor()].Name
		if view := stripANSI(m.View().Content); !strings.Contains(view, want) {
			t.Fatalf("%s: after %d downs the theme cursor row %q is not on screen:\n%s", size, i, want, view)
		}
	}
	return len(m.themeOptions) - 1
}

func TestTandem_ThemeCursorStaysOnScreen(t *testing.T) {
	tandemKeepTheme(t)
	tandemTempHome(t)
	downs := 0
	for _, size := range tandemSizes {
		downs += tandemDownThroughThemes(t, size)
	}
	if downs < 40 {
		t.Fatalf("pressed down %d times, want at least 40", downs)
	}
}
