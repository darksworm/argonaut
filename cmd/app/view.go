package main

import (
	"fmt"
	"image/color"
	"os"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/sort"
)

// Color mappings from TypeScript colorFor() function
var (
	// Color scheme matching React+Ink app
	magentaBright = lipgloss.Color("13") // Selection highlight
	yellowBright  = lipgloss.Color("11") // Headers
	dimColor      = lipgloss.Color("8")  // Dimmed text

	// Status colors (matching TypeScript colorFor function)
	syncedColor    = lipgloss.Color("10") // Green for Synced/Healthy
	outOfSyncColor = lipgloss.Color("9")  // Red for OutOfSync/Degraded
	progressColor  = lipgloss.Color("11") // Yellow for Progressing
	unknownColor   = lipgloss.Color("8")  // Dim for Unknown
	cyanBright     = lipgloss.Color("14") // Cyan accents
	whiteBright    = lipgloss.Color("15") // Bright white

	// Additional colors for modals
	redColor = lipgloss.Color("9") // Red
)

// HighlightLogLine applies syntax highlighting to a single log line
func HighlightLogLine(line string) string {
	if strings.TrimSpace(line) == "" {
		return line
	}

	// Use a more sophisticated parser that handles quoted strings
	parts, err := parseLogLineParts(line)
	if err != nil || len(parts) < 3 {
		return line // Fallback to original line if parsing fails
	}

	var highlighted strings.Builder
	partIndex := writeLogLinePrefix(&highlighted, parts)
	writeLogLineBody(&highlighted, parts[partIndex:])
	return highlighted.String()
}

// writeLogLinePrefix writes the timestamp, the time and the log level that
// open a log line, each only when present, and returns how many parts it used.
func writeLogLinePrefix(highlighted *strings.Builder, parts []string) int {
	partIndex := 0

	// Try to identify timestamp (first part that looks like a timestamp)
	if partIndex < len(parts) && looksLikeTimestamp(parts[partIndex]) {
		highlighted.WriteString(lipgloss.NewStyle().Foreground(dimColor).Render(parts[partIndex]))
		highlighted.WriteString(" ")
		partIndex++
	}

	// Try to identify time (second part that looks like HH:MM:SS)
	if partIndex < len(parts) && looksLikeTime(parts[partIndex]) {
		highlighted.WriteString(lipgloss.NewStyle().Foreground(dimColor).Render(parts[partIndex]))
		highlighted.WriteString(" ")
		partIndex++
	}

	if partIndex < len(parts) && looksLikeLogLevel(parts[partIndex]) {
		highlighted.WriteString(logLevelStyle(parts[partIndex]).Render(parts[partIndex]))
		highlighted.WriteString(" ")
		partIndex++
	}
	return partIndex
}

// logLevelStyle returns the bold colour style of a log level word.
func logLevelStyle(level string) lipgloss.Style {
	switch strings.ToUpper(level) {
	case "DEBUG", "TRACE":
		return lipgloss.NewStyle().Foreground(magentaBright).Bold(true)
	case "INFO":
		return lipgloss.NewStyle().Foreground(cyanBright).Bold(true)
	case "WARN", "WARNING":
		return lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
	case "ERROR", "FATAL":
		return lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	default:
		return lipgloss.NewStyle().Foreground(whiteBright).Bold(true)
	}
}

// writeLogLineBody writes the parts after the prefix, separated by spaces.
func writeLogLineBody(highlighted *strings.Builder, parts []string) {
	for i, part := range parts {
		highlighted.WriteString(highlightLogPart(part))
		if i < len(parts)-1 {
			highlighted.WriteString(" ")
		}
	}
}

// highlightLogPart colours one body part: a key=value pair, a component
// name or regular text.
func highlightLogPart(part string) string {
	if strings.Contains(part, "=") {
		return highlightLogKeyValue(part)
	}
	if isLikelyComponent(part) {
		return lipgloss.NewStyle().Foreground(syncedColor).Render(part)
	}
	return lipgloss.NewStyle().Foreground(whiteBright).Render(part)
}

// highlightLogKeyValue colours a part that holds an "=". It splits on the
// first "=" only; a part that starts with "=" is not a key=value pair and
// stays as it is.
func highlightLogKeyValue(part string) string {
	eqIndex := strings.Index(part, "=")
	if eqIndex <= 0 {
		return part
	}
	key := part[:eqIndex]
	value := strings.Trim(part[eqIndex+1:], `"`)

	return lipgloss.NewStyle().Foreground(cyanBright).Render(key) +
		lipgloss.NewStyle().Foreground(dimColor).Render("=") +
		lipgloss.NewStyle().Foreground(whiteBright).Render(value)
}

// parseLogLineParts parses a log line into parts, properly handling quoted strings
func parseLogLineParts(line string) ([]string, error) {
	var splitter logLineSplitter
	for i := 0; i < len(line); i++ {
		splitter.add(line[i])
	}
	splitter.flush()
	return splitter.parts, nil
}

// logLineSplitter is the state of parseLogLineParts while it walks a line
// byte by byte.
type logLineSplitter struct {
	parts     []string
	current   strings.Builder
	inQuotes  bool
	quoteChar byte
}

// add takes the next byte of the line. A space outside quotes ends a part;
// inside quotes every byte belongs to the part.
func (s *logLineSplitter) add(char byte) {
	switch {
	case !s.inQuotes && (char == '"' || char == '\''):
		s.inQuotes = true
		s.quoteChar = char
		s.current.WriteByte(char)
	case s.inQuotes && char == s.quoteChar:
		s.inQuotes = false
		s.current.WriteByte(char)
	case s.inQuotes:
		s.current.WriteByte(char)
	case !s.inQuotes && char == ' ':
		s.flush()
	default:
		s.current.WriteByte(char)
	}
}

// flush ends the current part, if it has any bytes.
func (s *logLineSplitter) flush() {
	if s.current.Len() > 0 {
		s.parts = append(s.parts, s.current.String())
		s.current.Reset()
	}
}

// looksLikeTimestamp checks if a string resembles a timestamp
func looksLikeTimestamp(s string) bool {
	// Match patterns like: 2024/01/15, 10:30:45, 2024-01-15T10:30:45, etc.
	timestampPatterns := []string{
		`^\d{4}/\d{2}/\d{2}$`,                  // 2024/01/15
		`^\d{2}:\d{2}:\d{2}`,                   // 10:30:45
		`^\d{4}-\d{2}-\d{2}`,                   // 2024-01-15
		`^\d{4}/\d{2}/\d{2}T\d{2}:\d{2}:\d{2}`, // 2024/01/15T10:30:45
	}

	for _, pattern := range timestampPatterns {
		if matched, _ := regexp.MatchString(pattern, s); matched {
			return true
		}
	}
	return false
}

// looksLikeLogLevel checks if a string is a log level
func looksLikeLogLevel(s string) bool {
	levels := []string{"DEBUG", "INFO", "WARN", "WARNING", "ERROR", "FATAL", "TRACE"}
	s = strings.ToUpper(s)
	for _, level := range levels {
		if s == level {
			return true
		}
	}
	return false
}

// looksLikeTime checks if a string resembles a time (HH:MM:SS)
func looksLikeTime(s string) bool {
	timePattern := `^\d{2}:\d{2}:\d{2}$`
	matched, _ := regexp.MatchString(timePattern, s)
	return matched
}

// isLikelyComponent checks if a string looks like a component name
func isLikelyComponent(s string) bool {
	// Component names typically contain letters, numbers, underscores, dots
	// No spaces, no special characters except underscore and dot
	if strings.ContainsAny(s, " \t\n\r\"'()[]{}<>,;:!@#$%^&*+-=|\\") {
		return false
	}
	// Should have at least one letter
	hasLetter := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
			break
		}
	}
	return hasLetter && len(s) > 1 && len(s) < 50
}

// Styles matching React+Ink components
var (
	// Main container style (matches MainLayout Box)
	mainContainerStyle = lipgloss.NewStyle().
				PaddingLeft(1).
				PaddingRight(1)

	// Border style for main content area (matches ListView container)
	// Add inner padding for readability; width calculations account for it
	contentBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(magentaBright).
				PaddingLeft(1).
				PaddingRight(1)

	// Header styles (matches ListView header)
	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(yellowBright)

	// Selection highlight style (matches ListView active items)
	selectedStyle = lipgloss.NewStyle().
			Background(magentaBright)
	// Cursor sitting on a selected row should stand out
	cursorOnSelectedStyle = lipgloss.NewStyle().
				Background(cyanBright)
	// Flash highlight for refresh feedback
	refreshFlashStyle = lipgloss.NewStyle().
				Background(syncedColor)

	// Status bar style (matches MainLayout status line)
	statusStyle = lipgloss.NewStyle().
			Foreground(dimColor)
)

// ASCII icons matching React ListView
const (
	checkIcon = "V"
	warnIcon  = "!"
	questIcon = "?"
	deltaIcon = "^"
	dotIcon   = "."
)

// View implements tea.Model.View - 1:1 mapping from React App.tsx
func (m *Model) View() tea.View {
	m.renderCount++

	content := m.viewScreen()

	// Store plain text content for text selection extraction
	m.storeRenderedContent(content)

	// Apply selection highlighting if there's an active selection
	content = m.applySelectionHighlight(content)

	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // Track all motion for better selection support
	return v
}

// viewScreen renders the screen for the current mode.
func (m *Model) viewScreen() string {
	// Don't show plain "Starting..." - let renderMainLayout handle the loading modal
	if !m.ready && m.state.Mode != model.ModeNormal {
		return statusStyle.Render("Starting…")
	}
	return m.viewModeScreen()
}

// viewModeScreen maps the React App.tsx switch statement exactly. Modes
// without an arm, ModeLoading and ModeConfirmAppDelete among them, get the
// main layout, which draws their overlay (the initial loading modal, the
// delete confirmation) instead of a separate view.
func (m *Model) viewModeScreen() string {
	switch m.state.Mode {
	case model.ModeAuthRequired:
		return m.renderAuthRequiredView()
	case model.ModeHelp:
		return m.renderHelpModal()
	case model.ModeRollback:
		return m.renderRollbackLayout()
	case model.ModeCommand:
		return m.viewCommandScreen()
	case model.ModeExternal:
		return ""
	case model.ModeDiff:
		return m.renderDiffView()
	case model.ModeRulerLine:
		return m.renderOfficeSupplyManager()
	case model.ModeError:
		return m.renderErrorView()
	case model.ModeConnectionError:
		return m.renderConnectionErrorView()
	case model.ModeCoreDetected:
		return m.renderCoreDetectedView()
	default:
		return m.renderMainLayout()
	}
}

// viewCommandScreen: the command bar renders inside whichever layout owns the
// screen.
func (m *Model) viewCommandScreen() string {
	if m.state.Rollback != nil {
		return m.renderRollbackLayout()
	}
	return m.renderMainLayout()
}

// countLines returns the number of lines in a rendered string
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// FullScreenViewOptions configures the full-screen layout
type FullScreenViewOptions struct {
	ContentBordered bool
	BorderColor     color.Color // Optional: override border color (defaults to magentaBright)
}

// renderFullScreenViewWithOptions provides the full-screen layout with customizable options
func (m *Model) renderFullScreenViewWithOptions(header, content, status string, opts FullScreenViewOptions) string {
	var sections []string
	if header != "" {
		sections = append(sections, header)
	}
	if opts.ContentBordered {
		content = m.fullScreenContentBorder(header, status, opts.BorderColor).Render(content)
	}
	sections = append(sections, content)
	if status != "" {
		sections = append(sections, status)
	}

	// Apply main container with full height
	finalContent := strings.Join(sections, "\n")
	totalHeight := m.state.Terminal.Rows
	return mainContainerStyle.Height(totalHeight).Render(finalContent)
}

// fullScreenContentBorder is the rounded border around full-screen content.
// It fills the rows that the header and the status line leave free.
func (m *Model) fullScreenContentBorder(header, status string, borderColor color.Color) lipgloss.Style {
	// lipgloss Height() sets total visual height including borders
	overhead := countLines(header) + countLines(status)
	availableRows := max(1, m.state.Terminal.Rows-overhead)
	contentWidth := max(0, m.state.Terminal.Cols-2) // Adjusted to fill space properly
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Width(contentWidth).
		Height(availableRows).
		PaddingLeft(1).
		PaddingRight(1).
		AlignVertical(lipgloss.Top) // Align content to top for help/everywhere
}

// normalizeLinesToWidth pads or trims each line to an exact width (ANSI-aware)
func normalizeLinesToWidth(s string, width int) string {
	if width <= 0 || s == "" {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		w := lipgloss.Width(line)
		if w < width {
			lines[i] = padRight(line, width)
		} else if w > width {
			// An ellipsis marks the clip so truncation is visible
			lines[i] = clipAnsiToWidth(line, max(0, width-1)) + "…"
		}
	}
	return strings.Join(lines, "\n")
}

// ANSI escape sequence regex for colors/styles
var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Regex to detect background color codes in ANSI sequences. Used by
// tests; the runtime path in segmentHasBgColor parses SGR parameters
// properly to avoid false positives where a trailing truecolor-fg
// blue byte (e.g. ";106m" in `\x1b[38;2;158;206;106m`) accidentally
// looks like the bright-bg pattern `10[0-7]m`.
var bgColorRE = regexp.MustCompile("\x1b\\[(?:[0-9;]*;)?(?:4[0-7]|10[0-7]|48;[25];[0-9;]+)m")

// segmentHasBgColor reports whether the given styled segment contains
// any SGR sequence that sets a background color. It walks the SGR
// parameter list properly (instead of regex-matching the raw byte
// stream) so a truecolor foreground like 38;2;R;G;B isn't confused
// with a bright-bg byte just because B happens to fall in 100-107.
//
// Recognised bg forms:
//   - 40-47       basic bg
//   - 100-107     bright bg
//   - 48;5;N      256-color bg
//   - 48;2;R;G;B  truecolor bg
//
// 38-prefixed (fg) sequences and any other params are skipped over,
// including their parameter tails (38;5;N consumes 3 params,
// 38;2;R;G;B consumes 5).
func segmentHasBgColor(seg string) bool {
	sgrs := ansiRE.FindAllString(seg, -1)
	for _, sgr := range sgrs {
		inner := strings.TrimPrefix(sgr, "\x1b[")
		inner = strings.TrimSuffix(inner, "m")
		if inner == "" {
			continue
		}
		if sgrParamsHaveBg(strings.Split(inner, ";")) {
			return true
		}
	}
	return false
}

// sgrParamsHaveBg walks the parameter list of one SGR sequence and reports
// whether a parameter sets a background color.
func sgrParamsHaveBg(params []string) bool {
	for i := 0; i < len(params); i++ {
		p := params[i]
		switch {
		case isBgColorParam(p):
			return true
		case p == "38":
			// Skip the fg payload so its bytes can't be
			// misread as a bg code.
			i += fgPayloadLen(params[i+1:])
		}
	}
	return false
}

// isBgColorParam reports whether one SGR parameter is 40-47, 100-107 or the
// 48 that starts an extended bg color.
func isBgColorParam(p string) bool {
	switch {
	case len(p) == 2 && p[0] == '4' && p[1] >= '0' && p[1] <= '7':
		return true
	case len(p) == 3 && p[0] == '1' && p[1] == '0' && p[2] >= '0' && p[2] <= '7':
		return true
	}
	return p == "48"
}

// fgPayloadLen returns how many parameters after a 38 belong to it:
// 2 for 38;5;N, 4 for 38;2;R;G;B, 0 otherwise.
func fgPayloadLen(rest []string) int {
	if len(rest) == 0 {
		return 0
	}
	switch rest[0] {
	case "5":
		return 2
	case "2":
		return 4
	}
	return 0
}

// Matches an SGR reset: both `\x1b[0m` and the shorthand `\x1b[m`
// (lipgloss emits the shorthand). Used by desaturateANSI to split a
// styled line into segments.
var resetRE = regexp.MustCompile("\x1b\\[0?m")

// desaturateANSI strips foreground colors from a styled string so a
// popup overlay can sit cleanly on top of a dimmed base. Lines are
// processed per-ANSI-segment (split on SGR reset) so a single styled
// span on a line doesn't cause the whole line to be skipped.
//
// For each segment:
//   - If the segment carries a background color, the styled run is kept
//     intact (bg + original fg). Bg-styled runs are deliberate UI
//     elements — selection highlights, the ":upgrade" token in the
//     status bar, the "Argonaut dev" badge — and dimming their fg
//     would either bleed the bg across nearby unstyled text or change
//     the badge's contrast. Saturated status hues that ride alongside
//     a selection bg are addressed at the source (see
//     renderStatusPartNeutralBG in pkg/tui/treeview).
//   - Segments without a bg are stripped of all ANSI and re-rendered
//     with the dim foreground.
func desaturateANSI(s string) string {
	dim := lipgloss.NewStyle().Foreground(dimColor)
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = desaturateLine(line, dim)
	}
	return strings.Join(lines, "\n")
}

// desaturateLine desaturates one line, segment by segment between SGR resets.
func desaturateLine(line string, dim lipgloss.Style) string {
	if !strings.Contains(line, "\x1b") {
		return dim.Render(line)
	}
	var b strings.Builder
	cursor := 0
	for _, loc := range resetRE.FindAllStringIndex(line, -1) {
		b.WriteString(desaturateSegment(line[cursor:loc[0]], line[loc[0]:loc[1]], dim))
		cursor = loc[1]
	}
	b.WriteString(desaturateSegment(line[cursor:], "", dim))
	return b.String()
}

// desaturateSegment keeps a segment with a bg color and its reset as they
// are, and re-renders any other segment as plain text in the dim style.
func desaturateSegment(seg, reset string, dim lipgloss.Style) string {
	if seg == "" && reset == "" {
		return ""
	}
	if segmentHasBgColor(seg) {
		return seg + reset
	}
	return dim.Render(ansiRE.ReplaceAllString(seg, ""))
}

// padLeft returns s left-padded with spaces to the given visible width (ANSI-aware)
func padLeft(s string, width int) string {
	n := width - lipgloss.Width(s)
	if n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

// padRight returns s right-padded with spaces to the given visible width (ANSI-aware)
func padRight(s string, width int) string {
	n := width - lipgloss.Width(s)
	if n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func (m *Model) getVisibleItems() []interface{} {
	base := m.visibleBaseItems(m.visibleItemsIndex())

	filter := m.state.UI.ActiveFilter
	if m.state.Mode == model.ModeSearch {
		filter = m.state.UI.SearchQuery
	}
	f := strings.ToLower(filter)
	if f == "" {
		return base
	}
	if m.state.Navigation.View == model.ViewApps {
		return filterVisibleApps(base, f)
	}
	return filterVisibleStrings(base, f)
}

// visibleItemsIndex returns the pre-computed app index.
func (m *Model) visibleItemsIndex() *model.AppIndex {
	idx := m.state.Index
	// Defensive: build index lazily if apps exist but index hasn't been built
	if idx == nil && len(m.state.Apps) > 0 {
		idx = model.BuildAppIndex(m.state.Apps)
		m.state.Index = idx
	}
	return idx
}

// visibleBaseItems builds the base list of the current view from the index.
func (m *Model) visibleBaseItems(idx *model.AppIndex) []interface{} {
	sel := &m.state.Selections
	switch m.state.Navigation.View {
	case model.ViewClusters:
		// Pre-computed sorted unique clusters from ALL apps
		return visibleIndexItems(idx, func(i *model.AppIndex) []string { return i.Clusters })
	case model.ViewNamespaces:
		// Unique namespaces from apps filtered by cluster scope
		return visibleIndexItems(idx, func(i *model.AppIndex) []string {
			return i.ScopedNamespaces(m.state.Apps, sel.ScopeClusters)
		})
	case model.ViewProjects:
		// Unique projects from apps filtered by cluster+namespace scopes
		return visibleIndexItems(idx, func(i *model.AppIndex) []string {
			return i.ScopedProjects(m.state.Apps, sel.ScopeClusters, sel.ScopeNamespaces)
		})
	case model.ViewApplicationSets:
		// Pre-computed sorted unique ApplicationSets from ALL apps
		return visibleIndexItems(idx, func(i *model.AppIndex) []string { return i.ApplicationSets })
	case model.ViewApps:
		return m.visibleAppItems(idx)
	case model.ViewContexts:
		return visibleStringItems(m.state.ContextNames)
	}
	return nil
}

// visibleIndexItems lists the values that values reads from the index, or
// nil when there is no index.
func visibleIndexItems(idx *model.AppIndex, values func(*model.AppIndex) []string) []interface{} {
	if idx == nil {
		return nil
	}
	return visibleStringItems(values(idx))
}

// visibleStringItems turns strings into items; no strings give nil.
func visibleStringItems(values []string) []interface{} {
	var items []interface{}
	for _, v := range values {
		items = append(items, v)
	}
	return items
}

// visibleAppItems gets the scoped apps using index-based filtering, then
// sorts a copy, so m.state.Apps keeps its order.
func (m *Model) visibleAppItems(idx *model.AppIndex) []interface{} {
	var apps []model.App
	if idx != nil {
		apps = idx.ScopedApps(m.state.Apps, &m.state.Selections)
	} else {
		apps = m.state.Apps
	}
	appsCopy := make([]model.App, len(apps))
	copy(appsCopy, apps)
	sort.Sort(appsCopy, m.state.UI.Sort)
	var items []interface{}
	for _, app := range appsCopy {
		items = append(items, app)
	}
	return items
}

// filterVisibleApps keeps the apps whose name, sync, health, namespace or
// project contains f.
func filterVisibleApps(items []interface{}, f string) []interface{} {
	filtered := make([]interface{}, 0, len(items))
	for _, it := range items {
		if visibleAppMatches(it.(model.App), f) {
			filtered = append(filtered, it)
		}
	}
	return filtered
}

// visibleAppMatches compares f with each searched field of app in lower case.
func visibleAppMatches(app model.App, f string) bool {
	name := strings.ToLower(app.Name)
	sync := strings.ToLower(app.Sync)
	health := strings.ToLower(app.Health)
	var ns, prj string
	if app.Namespace != nil {
		ns = strings.ToLower(*app.Namespace)
	}
	if app.Project != nil {
		prj = strings.ToLower(*app.Project)
	}
	return strings.Contains(name, f) || strings.Contains(sync, f) || strings.Contains(health, f) || strings.Contains(ns, f) || strings.Contains(prj, f)
}

// filterVisibleStrings keeps the items whose text contains f in lower case.
func filterVisibleStrings(items []interface{}, f string) []interface{} {
	filtered := make([]interface{}, 0, len(items))
	for _, it := range items {
		s := strings.ToLower(fmt.Sprintf("%v", it))
		if strings.Contains(s, f) {
			filtered = append(filtered, it)
		}
	}
	return filtered
}

// sortStrings sorts a slice of strings in-place (lexicographically)
func sortStrings(items []string) {
	// Simple insertion sort to avoid pulling extra deps; lists are small
	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 && items[j-1] > items[j] {
			items[j-1], items[j] = items[j], items[j-1]
			j--
		}
	}
}

func (m *Model) renderAuthRequiredView() string {
	serverText := "—"
	if m.state.Server != nil {
		serverText = m.state.Server.BaseURL
	}

	header := m.renderBanner()
	content := strings.Join(authRequiredSections(serverText), "\n")
	status := statusStyle.Render("Press l to view logs, q to quit.")

	return m.renderFullScreenViewWithOptions(header, content, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     outOfSyncColor, // red border for auth error
	})
}

// authRequiredSections is the content of the auth screen, one entry per line.
// The context line is left out when serverText is the "—" placeholder.
func authRequiredSections(serverText string) []string {
	// Instructions (matches AuthRequiredView.tsx instructions array)
	instructions := []string{
		"1. Run: argocd login <your-argocd-server>",
		"2. Follow prompts to authenticate",
		"3. Re-run argonaut",
	}

	sections := []string{"", authRequiredBadge(), ""}
	sections = append(sections, lipgloss.NewStyle().
		Foreground(outOfSyncColor).
		Bold(true).
		Align(lipgloss.Center).
		Render("Please login to ArgoCD before running argonaut."))
	sections = append(sections, "")
	for _, instruction := range instructions {
		sections = append(sections, statusStyle.Render("- "+instruction))
	}
	sections = append(sections, "")
	if serverText != "—" {
		sections = append(sections, statusStyle.Render("Current context: "+serverText))
	}
	return sections
}

func authRequiredBadge() string {
	badge := lipgloss.NewStyle().
		Background(outOfSyncColor).
		Foreground(textOnDanger).
		Bold(true).
		Render(" AUTHENTICATION REQUIRED ")
	return lipgloss.NewStyle().
		Align(lipgloss.Center).
		Render(badge)
}

func (m *Model) renderOfficeSupplyManager() string {
	return statusStyle.Render("Office supply manager - TODO: implement 1:1")
}
func (m *Model) renderConfirmSyncModal() string {
	if m.state.Modals.ConfirmTarget == nil {
		return ""
	}

	target := *m.state.Modals.ConfirmTarget
	isMulti := target == "__MULTI__"

	if m.state.Modals.ConfirmSyncForcePending {
		return m.renderForceSyncConfirm(target, isMulti)
	}

	// Modal width: compact and centered
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6) // border(2) + padding(2*2)

	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)
	title := center.Render(confirmSyncTitle(m.confirmSyncSubject(target)))
	buttons := center.Render(m.confirmSyncButtons())

	// Left-aligned so the eye scans one column of values; the title and
	// buttons stay centered, because they are not a list.
	aux := renderSyncOptions(m.confirmSyncOptions(), innerWidth)

	// Lines are already centered to innerWidth; avoid re-normalizing which can
	// introduce asymmetric trailing padding.
	body := strings.Join([]string{title, "", aux, "", buttons}, "\n")
	return confirmSyncFrame(body, modalWidth)
}

// confirmSyncSubject is what the modal syncs: the app, or the count of
// selected apps.
func (m *Model) confirmSyncSubject(target string) string {
	if target == "__MULTI__" {
		return fmt.Sprintf("%d application(s)", len(m.state.Selections.SelectedApps))
	}
	return target
}

// confirmSyncTitle de-emphasizes the "Sync" verb and highlights the subject.
func confirmSyncTitle(subject string) string {
	syncPart := statusStyle.Render("Sync ")
	subjectStyled := lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
	qmark := statusStyle.Render("?")
	return syncPart + subjectStyled + qmark
}

// confirmSyncButtons highlights the selected button using stronger contrast.
func (m *Model) confirmSyncButtons() string {
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)
	syncBtn := inactive.Render("Sync")
	cancelBtn := inactive.Render("Cancel")
	if m.state.Modals.ConfirmSyncSelected == 0 {
		syncBtn = active.Render("Sync")
	}
	if m.state.Modals.ConfirmSyncSelected == 1 {
		cancelBtn = active.Render("Cancel")
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, syncBtn, strings.Repeat(" ", 4), cancelBtn)
}

// confirmSyncOptions are the prune, force, dry run and watch toggles.
func (m *Model) confirmSyncOptions() []syncOption {
	// A client-side dry run never touches a live resource, so force cannot
	// delete or recreate anything: say so rather than leaving it looking armed.
	force := syncOption{Key: "f", Label: "Force", On: m.state.Modals.ConfirmSyncForce, Clause: "delete & recreate", Danger: true}
	if m.state.Modals.ConfirmSyncDryRun {
		force.Clause, force.Danger, force.Inert = "inert in dry run", false, true
	}
	return []syncOption{
		{Key: "p", Label: "Prune", On: m.state.Modals.ConfirmSyncPrune, Clause: "removes extras", Danger: true},
		force,
		{Key: "d", Label: "Dry run", On: m.state.Modals.ConfirmSyncDryRun, Clause: "validates only", Info: true},
		{Key: "w", Label: "Watch", On: m.state.Modals.ConfirmSyncWatch},
	}
}

// confirmSyncFrame puts the body in a simple rounded border with a cyan
// accent.
func confirmSyncFrame(body string, modalWidth int) string {
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(modalWidth)

	// Add outer whitespace so the modal doesn't sit directly on top of content
	outer := lipgloss.NewStyle().Padding(1, 1) // 1 blank line top/bottom, 1 space left/right
	return outer.Render(wrapper.Render(body))
}

// renderDiffView - simple pager for diff content
func (m *Model) renderDiffView() string {
	if m.state.Diff == nil {
		return contentBorderStyle.Render("No diff loaded")
	}
	lines := filterDiffLines(m.state.Diff.Content, m.state.Diff.SearchQuery)
	start, end := m.clampDiffOffset(len(lines), diffContentHeight(m.state.Terminal.Rows))
	body := strings.Join(lines[start:end], "\n")

	title := headerStyle.Render(m.state.Diff.Title)
	status := statusStyle.Render(fmt.Sprintf("%d-%d/%d  j/k, g/G, / search, esc/q back", start+1, end, len(lines)))

	// Width should account for main container padding (2) and content border padding (2)
	contentWidth := max(0, m.state.Terminal.Cols-4)

	// Don't set a fixed height on the content border - let it size naturally
	content := contentBorderStyle.Width(contentWidth).Render(body)

	// Join sections and apply main container style WITHOUT fixed height:
	// a fixed height can clip the header, so title and status stay visible
	viewContent := strings.Join([]string{title, content, status}, "\n")
	return mainContainerStyle.Width(m.state.Terminal.Cols).Render(viewContent)
}

// filterDiffLines keeps the lines that contain the query, ignoring case and
// the query's surrounding spaces. A blank query keeps every line.
func filterDiffLines(lines []string, query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return lines
	}
	filtered := make([]string, 0, len(lines))
	for _, ln := range lines {
		if strings.Contains(strings.ToLower(ln), q) {
			filtered = append(filtered, ln)
		}
	}
	return filtered
}

// diffContentHeight is the number of diff lines that fit on a terminal of
// the given rows, at least 3.
func diffContentHeight(rows int) int {
	// Compute viewport height: account for all UI elements like main layout does
	// The diff view structure: title + bordered_content + status
	// contentBorderStyle adds 2 lines (top+bottom border), no vertical padding
	const (
		TITLE_LINES            = 1 // diff title line
		STATUS_LINES           = 1 // diff status line
		BORDER_LINES           = 2 // contentBorderStyle border top+bottom
		MAIN_CONTAINER_PADDING = 1 // main container has some margin
	)
	overhead := TITLE_LINES + STATUS_LINES + BORDER_LINES + MAIN_CONTAINER_PADDING
	return max(3, rows-overhead)
}

// clampDiffOffset keeps the stored diff offset inside the last full page of
// total lines, writes it back to the state, and returns the visible range.
func (m *Model) clampDiffOffset(total, height int) (start, end int) {
	if m.state.Diff.Offset < 0 {
		m.state.Diff.Offset = 0
	}
	if m.state.Diff.Offset > max(0, total-height) {
		m.state.Diff.Offset = max(0, total-height)
	}
	start = m.state.Diff.Offset
	return start, min(total, start+height)
}

// truncateWithEllipsis truncates text to fit width, adding ellipsis if needed
func truncateWithEllipsis(text string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if maxWidth <= 3 {
		// Too narrow even for ellipsis
		return text[:min(len(text), maxWidth)]
	}

	// Use lipgloss.Width to handle ANSI sequences properly
	if lipgloss.Width(text) <= maxWidth {
		return text
	}

	// Need to truncate - reserve 3 characters for "..."
	targetWidth := maxWidth - 3
	if targetWidth <= 0 {
		return "..."
	}

	// Truncate character by character until we fit
	for i := len(text); i > 0; i-- {
		truncated := text[:i]
		if lipgloss.Width(truncated) <= targetWidth {
			return truncated + "..."
		}
	}

	return "..."
}

// readLogContent reads the actual log file content
func (m *Model) readLogContent() string {
	// Try to read the log file path from environment (set by setupLogging)
	logFile := os.Getenv("ARGONAUT_LOG_FILE")
	if strings.TrimSpace(logFile) == "" {
		return "ArgoCD Application Logs\n\nNo log file available.\n\nPress q to return to main view."
	}
	content, err := os.ReadFile(logFile)
	if err != nil {
		return fmt.Sprintf("ArgoCD Application Logs\n\nError reading log file: %v\n\nPress q to return to main view.", err)
	}

	logText := string(content)
	if logText == "" {
		return "ArgoCD Application Logs\n\nNo log entries found.\n\nPress q to return to main view."
	}

	header := "ArgoCD Application Logs\n\nPress q to return to main view.\n\n"
	return header + "--- Log Content ---\n\n" + highlightLogText(logText)
}

// highlightLogText applies syntax highlighting to each log line. Blank lines
// are kept as they are.
func highlightLogText(logText string) string {
	lines := strings.Split(logText, "\n")
	var highlightedLines []string
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			highlightedLines = append(highlightedLines, HighlightLogLine(line))
		} else {
			highlightedLines = append(highlightedLines, line)
		}
	}
	return strings.Join(highlightedLines, "\n")
}

// renderErrorView displays API errors in a user-friendly format
func (m *Model) renderErrorView() string {
	header := m.renderBanner()
	errorContent := m.errorViewBody()

	instructStyle := lipgloss.NewStyle().Foreground(cyanBright)
	instructions := []string{
		"Press Esc to return to main view",
		"Press 'l' to view system logs",
	}
	errorContent += fmt.Sprintf("\n%s", instructStyle.Render(strings.Join(instructions, " | ")))

	status := ""

	return m.renderFullScreenViewWithOptions(header, errorContent, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     outOfSyncColor, // red border for errors
	})
}

// errorViewBody describes the current error. The structured error wins over
// the legacy one.
func (m *Model) errorViewBody() string {
	if m.state.ErrorState != nil && m.state.ErrorState.Current != nil {
		return structuredErrorText(m.state.ErrorState.Current)
	}
	if m.state.CurrentError != nil {
		return legacyErrorText(m.state.CurrentError)
	}
	return "An unknown error occurred."
}

func structuredErrorText(err *apperrors.ArgonautError) string {
	errorContent := structuredErrorTitle(err)

	if err.Code != "" {
		codeStyle := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
		errorContent += fmt.Sprintf("Code: %s\n", codeStyle.Render(err.Code))
	}

	messageStyle := lipgloss.NewStyle().Foreground(whiteBright)
	errorContent += fmt.Sprintf("\nMessage:\n%s\n", messageStyle.Render(err.Message))
	errorContent += structuredErrorHints(err)
	errorContent += errorContextText(err)

	timeStyle := lipgloss.NewStyle().Foreground(unknownColor)
	errorContent += fmt.Sprintf("\nTime: %s\n", timeStyle.Render(err.Timestamp.Format("2006-01-02 15:04:05")))
	return errorContent
}

// structuredErrorTitle is the error category in title case, "Error" when
// the category is empty.
func structuredErrorTitle(err *apperrors.ArgonautError) string {
	titleStyle := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	errorTitle := string(err.Category)
	if errorTitle == "" {
		errorTitle = "Error"
	}
	return titleStyle.Render(titleWords(strings.ReplaceAll(errorTitle, "_", " "))) + "\n\n"
}

// structuredErrorHints is the suggestion and the underlying cause of a
// wrapped error, each when present.
func structuredErrorHints(err *apperrors.ArgonautError) string {
	hints := ""
	if err.UserAction != "" {
		actionStyle := lipgloss.NewStyle().Foreground(cyanBright)
		hints += fmt.Sprintf("\nSuggestion:\n%s\n", actionStyle.Render(err.UserAction))
	}
	if err.Cause != nil {
		causeStyle := lipgloss.NewStyle().Foreground(yellowBright)
		hints += fmt.Sprintf("\nCause:\n%s\n", causeStyle.Render(err.Cause.Error()))
	}
	return hints
}

// errorContextText lists the error's context, in map order. The header shows
// whenever the map has entries, even if every entry is skipped.
func errorContextText(err *apperrors.ArgonautError) string {
	if len(err.Context) == 0 {
		return ""
	}
	text := "\nContext:\n"
	for key, value := range err.Context {
		text += errorContextLine(err.Message, key, value)
	}
	return text
}

// errorContextLine is one context entry, or "" for an entry that would only
// repeat the message or add noise.
func errorContextLine(message, key string, value interface{}) string {
	// Skip timeout in context if it's already in the message
	if key == "timeout" && strings.Contains(message, fmt.Sprintf("%v", value)) {
		return ""
	}
	if key == "statusCode" {
		codeStyle := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
		return fmt.Sprintf("  HTTP Status: %s\n", codeStyle.Render(fmt.Sprintf("%v", value)))
	}
	if key == "url" || key == "method" { // Skip URL and method as they're often verbose
		return ""
	}
	contextStyle := lipgloss.NewStyle().Foreground(unknownColor)
	return fmt.Sprintf("  %s: %s\n", contextStyle.Render(key), contextStyle.Render(fmt.Sprintf("%v", value)))
}

// legacyErrorText describes an error of the legacy ApiError structure.
func legacyErrorText(err *model.ApiError) string {
	titleStyle := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	errorContent := titleStyle.Render("API Error") + "\n\n"
	errorContent += legacyErrorCodes(err)

	messageStyle := lipgloss.NewStyle().Foreground(whiteBright)
	errorContent += fmt.Sprintf("\nMessage:\n%s\n", messageStyle.Render(err.Message))

	if err.Details != "" {
		detailStyle := lipgloss.NewStyle().Foreground(unknownColor)
		errorContent += fmt.Sprintf("\nDetails:\n%s\n", detailStyle.Render(err.Details))
	}

	timeStyle := lipgloss.NewStyle().Foreground(unknownColor)
	timeStr := time.Unix(err.Timestamp, 0).Format("2006-01-02 15:04:05")
	errorContent += fmt.Sprintf("\nTime: %s\n", timeStyle.Render(timeStr))
	return errorContent
}

// legacyErrorCodes is the status code and the error code, each when above 0.
func legacyErrorCodes(err *model.ApiError) string {
	codes := ""
	codeStyle := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
	if err.StatusCode > 0 {
		codes += fmt.Sprintf("Status Code: %s\n", codeStyle.Render(fmt.Sprintf("%d", err.StatusCode)))
	}
	if err.ErrorCode > 0 {
		codes += fmt.Sprintf("Error Code: %s\n", codeStyle.Render(fmt.Sprintf("%d", err.ErrorCode)))
	}
	return codes
}

// renderConnectionErrorView displays connection error in a user-friendly format
func (m *Model) renderConnectionErrorView() string {
	header := m.renderBanner()
	errorContent := connectionErrorText()

	status := ""

	return m.renderFullScreenViewWithOptions(header, errorContent, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     outOfSyncColor, // red border for connection errors
	})
}

func connectionErrorText() string {
	titleStyle := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	errorContent := titleStyle.Render("Connection Error") + "\n\n"

	messageStyle := lipgloss.NewStyle().Foreground(whiteBright)
	errorContent += messageStyle.Render("Unable to connect to Argo CD server.\n\nPlease check that:\n• Argo CD server is running\n• Network connection is available\n• Server URL and port are correct") + "\n\n"

	// Tip: encourage checking the current context and re-auth
	tipStyle := lipgloss.NewStyle().Foreground(cyanBright)
	tip := "Tip: Ensure you are using the correct Argo CD context. You can switch or re-authenticate with: argocd login <server>"
	errorContent += tipStyle.Render(tip) + "\n\n"

	instructStyle := lipgloss.NewStyle().Foreground(cyanBright)
	instructions := []string{
		"Press 'q' to exit",
		"Press 'l' to view system logs",
		"Press Esc to retry",
	}
	return errorContent + instructStyle.Render(strings.Join(instructions, " | "))
}

// renderCoreDetectedView displays helpful instructions for ArgoCD core installations
func (m *Model) renderCoreDetectedView() string {
	header := m.renderBanner()
	errorContent := strings.Join(coreDetectedSections(), "\n")
	status := statusStyle.Render("Press q or Esc to exit")

	return m.renderFullScreenViewWithOptions(header, errorContent, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     yellowBright, // yellow border for warnings
	})
}

// coreDetectedSections is the content of the core screen, one entry per line.
func coreDetectedSections() []string {
	titleStyle := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
	messageStyle := lipgloss.NewStyle().Foreground(whiteBright)
	sections := []string{
		titleStyle.Render("ArgoCD Core Installation Detected"),
		"",
		messageStyle.Render("Core mode doesn't include the API server required by argonaut. As a workaround, you can run the dashboard locally:"),
		"",
	}
	return append(sections, coreDetectedSteps()...)
}

// coreDetectedSteps are the commands that run the dashboard locally.
func coreDetectedSteps() []string {
	codeStyle := lipgloss.NewStyle().Foreground(syncedColor)
	commentStyle := lipgloss.NewStyle().Foreground(dimColor)
	return []string{
		commentStyle.Render("# 1. Get admin password"),
		codeStyle.Render(`ADMIN_PASS="$(kubectl -n argocd get secret argocd-initial-admin-secret \`),
		codeStyle.Render(`  -o jsonpath="{.data.password}" | base64 -d)"`),
		"",
		commentStyle.Render("# 2. Start dashboard & login"),
		codeStyle.Render("argocd admin dashboard --namespace argocd --port 8080 &"),
		codeStyle.Render(`argocd login localhost:8080 --insecure --username admin --password $ADMIN_PASS`),
		"",
		commentStyle.Render("# 3. Run argonaut"),
		codeStyle.Render("argonaut"),
	}
}

// titleWords upper-cases the first letter of each space-separated word.
// Error categories are ASCII identifiers, so this replaces the deprecated
// strings.Title without pulling in x/text.
func titleWords(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
