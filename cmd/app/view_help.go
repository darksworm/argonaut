package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

type helpSection struct {
	title string
	rows  [][]string
}

const (
	helpWideMinCols = 60
	helpTitleCol    = 12
	helpHangIndent  = 2
	helpChromeCols  = 6
	helpCloseHint   = "Press ?, q or Esc to close"
)

func (m *Model) renderHelpModal() string {
	status := m.renderStatusLine()
	area := m.helpTextArea(status)
	body := m.helpBodyLines(area.width)
	offset := max(0, min(m.state.Modals.HelpScrollOffset, area.maxOffset(len(body))))
	lines := layoutHelp(body, area, offset)
	return m.renderFullScreenViewWithOptions("", strings.Join(lines, "\n"), status,
		FullScreenViewOptions{ContentBordered: true, BorderColor: magentaBright})
}

type helpArea struct {
	width, height int
}

func (m *Model) helpTextArea(status string) helpArea {
	return helpArea{
		width:  max(1, m.state.Terminal.Cols-helpChromeCols),
		height: max(1, m.state.Terminal.Rows-countLines(status)-2),
	}
}

func (a helpArea) maxOffset(bodyLines int) int {
	if a.fits(bodyLines) {
		return 0
	}
	return max(0, bodyLines-a.viewportRows())
}

func (a helpArea) fits(bodyLines int) bool {
	return bodyLines+2 <= a.height
}

func (a helpArea) viewportRows() int {
	return max(1, a.height-1)
}

func (m *Model) helpMaxScroll() int {
	area, bodyLines := m.helpScrollMetrics()
	return area.maxOffset(bodyLines)
}

func (m *Model) helpPageSize() int {
	area, _ := m.helpScrollMetrics()
	return area.viewportRows()
}

func (m *Model) helpScrollMetrics() (helpArea, int) {
	area := m.helpTextArea(m.renderStatusLine())
	return area, len(m.helpBodyLines(area.width))
}

func layoutHelp(body []string, area helpArea, offset int) []string {
	if area.fits(len(body)) {
		return padHelpBody(body, area)
	}
	window := helpWindow{offset: offset, end: min(len(body), offset+area.viewportRows()), total: len(body)}
	lines := append([]string{}, body[window.offset:window.end]...)
	return append(lines, window.footer(area.width))
}

func padHelpBody(body []string, area helpArea) []string {
	hint := statusStyle.Render(truncateWithEllipsis(helpCloseHint, area.width))
	lines := append(append([]string{""}, body...), "", hint, "")
	if len(lines) > area.height {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > area.height {
		lines = lines[1:]
	}
	return lines
}

type helpWindow struct {
	offset, end, total int
}

func (w helpWindow) footer(width int) string {
	if w.offset == 0 && w.end >= w.total {
		return statusStyle.Render(truncateWithEllipsis(helpCloseHint, width))
	}
	for _, text := range []string{
		fmt.Sprintf("%s • j/k scroll • lines %d-%d of %d", helpCloseHint, w.offset+1, w.end, w.total),
		fmt.Sprintf("%s • %d-%d/%d", helpCloseHint, w.offset+1, w.end, w.total),
		strings.TrimSpace(helpCloseHint + " " + w.arrow()),
	} {
		if lipgloss.Width(text) <= width {
			return statusStyle.Render(text)
		}
	}
	return statusStyle.Render(truncateWithEllipsis(helpCloseHint, width))
}

func (w helpWindow) arrow() string {
	switch {
	case w.offset > 0 && w.end < w.total:
		return "↕"
	case w.end < w.total:
		return "↓"
	case w.offset > 0:
		return "↑"
	}
	return ""
}

func (m *Model) helpBodyLines(width int) []string {
	render := helpSectionTitleAbove
	if m.state.Terminal.Cols >= helpWideMinCols {
		render = helpSectionTitleBeside
	}
	var lines []string
	for i, section := range m.helpSections() {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, render(section, width)...)
	}
	return lines
}

func helpSectionTitleBeside(section helpSection, width int) []string {
	indent := helpTitleCol + 1
	lines := helpRowLines(section.rows, width, indent)
	lines[0] = padRight(helpSectionTitle(section), indent) + lines[0][indent:]
	return lines
}

func helpSectionTitleAbove(section helpSection, width int) []string {
	return append([]string{helpSectionTitle(section)}, helpRowLines(section.rows, width, helpHangIndent)...)
}

func helpSectionTitle(section helpSection) string {
	return lipgloss.NewStyle().Foreground(syncedColor).Bold(true).Render(section.title)
}

func helpRowLines(rows [][]string, width, indent int) []string {
	pad := strings.Repeat(" ", indent)
	var lines []string
	for _, row := range rows {
		for _, line := range wrapHelpRow(row, max(1, width-indent)) {
			lines = append(lines, pad+line)
		}
	}
	return lines
}

func wrapHelpRow(items []string, width int) []string {
	sep := " " + helpBullet() + " "
	hang := strings.Repeat(" ", helpHangIndent)
	lines := []string{""}
	for _, item := range items {
		last := lines[len(lines)-1]
		switch {
		case last == "":
			lines[len(lines)-1] = item
		case lipgloss.Width(last+sep+item) <= width:
			lines[len(lines)-1] = last + sep + item
		default:
			lines = append(lines, hang+item)
		}
	}
	return hardWrapHelpLines(lines, width)
}

func hardWrapHelpLines(lines []string, width int) []string {
	hang := strings.Repeat(" ", helpHangIndent)
	wrapper := lipgloss.NewStyle().Width(max(1, width-helpHangIndent))
	var out []string
	for _, line := range splitHelpLines(lines, hang) {
		if lipgloss.Width(line) <= width {
			out = append(out, line)
			continue
		}
		lead := hang[:len(line)-len(strings.TrimPrefix(line, hang))]
		pieces := strings.Split(wrapper.Render(strings.TrimPrefix(line, hang)), "\n")
		out = append(out, lead+pieces[0])
		for _, piece := range pieces[1:] {
			out = append(out, hang+piece)
		}
	}
	return out
}

func splitHelpLines(lines []string, hang string) []string {
	var out []string
	for _, line := range lines {
		for i, piece := range strings.Split(line, "\n") {
			if i > 0 {
				piece = hang + piece
			}
			out = append(out, piece)
		}
	}
	return out
}

func helpKeycap(s string) string {
	fg := ensureContrastingForeground(keycapBG, whiteBright)
	return lipgloss.NewStyle().Background(keycapBG).Foreground(fg).Padding(0, 1).Render(s)
}

func helpMono(s string) string {
	return lipgloss.NewStyle().Foreground(cyanBright).Render(s)
}

func helpBullet() string {
	return lipgloss.NewStyle().Foreground(dimColor).Render("•")
}

func (m *Model) helpSections() []helpSection {
	return []helpSection{
		helpGeneralSection(),
		helpNavigationSection(),
		helpViewsSection(),
		helpAppsViewSection(),
		helpTreeViewSection(),
		m.helpCommandsSection(),
	}
}

func helpGeneralSection() helpSection {
	c := helpMono
	return helpSection{title: "GENERAL", rows: [][]string{
		{c(":") + " command", c("/") + " search", c("?") + " help"},
	}}
}

func helpNavigationSection() helpSection {
	k, c := helpKeycap, helpMono
	return helpSection{title: "NAVIGATION", rows: [][]string{
		{c("j/k") + " up/down", k("Space") + " select", k("Enter") + " drill down", k("Esc") + " clear/up"},
		{k("PgUp") + "/" + k("PgDn") + " page up/down", c("gg") + "/" + c("G") + " first/last", c("5j") + " 5 rows down", c("12G") + " row 12"},
	}}
}

func helpViewsSection() helpSection {
	c := helpMono
	return helpSection{title: "VIEWS", rows: [][]string{
		{c(":cls") + "|" + c(":clusters"), c(":ns") + "|" + c(":namespaces"), c(":proj") + "|" + c(":projects"), c(":apps")},
		{c(":appsets") + "|" + c(":applicationsets"), c(":theme"), c(":logs")},
		{c(":context") + "|" + c(":contexts") + "|" + c(":ctx") + "|" + c(":argocd") + " [name]"},
	}}
}

func helpAppsViewSection() helpSection {
	k, c := helpKeycap, helpMono
	return helpSection{title: "APPS VIEW", rows: [][]string{
		{k("s") + " sync", k("t") + " terminate", k("R") + " rollback", k("r") + " resources", k("d") + " diff"},
		{k("K") + " open in k9s", k("Ctrl+S") + " sync policy", k("Ctrl+D") + " delete", k("c") + " confirm prune"},
		{c(":diff") + " [app]", c(":sync") + " [app]", c(":syncpolicy") + " [app]", c(":rollback") + " [app]", c(":delete") + " [app]"},
		{c(":refresh") + " [app]", c(":refresh!") + " [app] (hard)", c(":terminate") + " [app]"},
		{c(":sort") + " health|sync asc|desc"},
		{c(":resources") + " [app]", c(":up"), c(":all")},
	}}
}

func helpTreeViewSection() helpSection {
	k, c := helpKeycap, helpMono
	return helpSection{title: "TREE VIEW", rows: [][]string{
		{c("/") + " filter", c("n") + "/" + c("N") + " next/prev match", k("d") + " diff", c("K") + " open in k9s"},
		{k("Space") + " select", k("s") + " sync", k("a") + " actions (Rollouts)", k("Ctrl+D") + " delete"},
		{k("e") + " toggle events", k("t") + " terminate", k("u") + "/" + k("i") + " or " + k("⇧↓") + "/" + k("⇧↑") + " scroll events"},
		{k("Ctrl+S") + " sync policy", k("c") + " confirm prune"},
		{c(":refresh") + "|" + c(":refresh!"), c(":up")},
	}}
}

func (m *Model) helpCommandsSection() helpSection {
	c := helpMono
	return helpSection{title: "COMMANDS", rows: [][]string{
		{c(":events") + " on|off [always]", c(":q") + " (to exit, google how to exit vim)"},
		append(m.helpDiffTool(), c(":delta-hint")+" on|off"),
	}}
}

func (m *Model) helpDiffTool() []string {
	bold := lipgloss.NewStyle().Bold(true)
	switch summary := m.diffToolSummary(); summary {
	case "plain":
		return []string{
			"diffs: " + bold.Foreground(yellowBright).Render("plain"),
			"install " + linkToDelta(bold.Underline(true).Foreground(cyanBright), "delta") + " for coloured diffs",
		}
	case "delta":
		return []string{"diffs: " + linkToDelta(bold.Foreground(syncedColor), "delta")}
	default:
		return []string{"diffs: " + summary}
	}
}
