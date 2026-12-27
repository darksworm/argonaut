package main

import (
	"fmt"
	"image/color"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/sort"
)

var (
	magentaBright = lipgloss.Color("13")
	yellowBright  = lipgloss.Color("11")
	dimColor      = lipgloss.Color("8")

	syncedColor    = lipgloss.Color("10")
	outOfSyncColor = lipgloss.Color("9")
	progressColor  = lipgloss.Color("11")
	unknownColor   = lipgloss.Color("8")
	cyanBright     = lipgloss.Color("14")
	whiteBright    = lipgloss.Color("15")

	redColor = lipgloss.Color("9")
)

func HighlightLogLine(line string) string {
	if strings.TrimSpace(line) == "" {
		return line
	}

	parts, err := parseLogLineParts(line)
	if err != nil || len(parts) < 3 {
		return line
	}

	var highlighted strings.Builder
	partIndex := writeLogLinePrefix(&highlighted, parts)
	writeLogLineBody(&highlighted, parts[partIndex:])
	return highlighted.String()
}

func writeLogLinePrefix(highlighted *strings.Builder, parts []string) int {
	partIndex := 0

	if partIndex < len(parts) && looksLikeTimestamp(parts[partIndex]) {
		highlighted.WriteString(lipgloss.NewStyle().Foreground(dimColor).Render(parts[partIndex]))
		highlighted.WriteString(" ")
		partIndex++
	}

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

func writeLogLineBody(highlighted *strings.Builder, parts []string) {
	for i, part := range parts {
		highlighted.WriteString(highlightLogPart(part))
		if i < len(parts)-1 {
			highlighted.WriteString(" ")
		}
	}
}

func highlightLogPart(part string) string {
	if strings.Contains(part, "=") {
		return highlightLogKeyValue(part)
	}
	if isLikelyComponent(part) {
		return lipgloss.NewStyle().Foreground(syncedColor).Render(part)
	}
	return lipgloss.NewStyle().Foreground(whiteBright).Render(part)
}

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

func parseLogLineParts(line string) ([]string, error) {
	var splitter logLineSplitter
	for i := 0; i < len(line); i++ {
		splitter.add(line[i])
	}
	splitter.flush()
	return splitter.parts, nil
}

type logLineSplitter struct {
	parts     []string
	current   strings.Builder
	inQuotes  bool
	quoteChar byte
}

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

func (s *logLineSplitter) flush() {
	if s.current.Len() > 0 {
		s.parts = append(s.parts, s.current.String())
		s.current.Reset()
	}
}

func looksLikeTimestamp(s string) bool {
	timestampPatterns := []string{
		`^\d{4}/\d{2}/\d{2}$`,
		`^\d{2}:\d{2}:\d{2}`,
		`^\d{4}-\d{2}-\d{2}`,
		`^\d{4}/\d{2}/\d{2}T\d{2}:\d{2}:\d{2}`,
	}

	for _, pattern := range timestampPatterns {
		if matched, _ := regexp.MatchString(pattern, s); matched {
			return true
		}
	}
	return false
}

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

func looksLikeTime(s string) bool {
	timePattern := `^\d{2}:\d{2}:\d{2}$`
	matched, _ := regexp.MatchString(timePattern, s)
	return matched
}

func isLikelyComponent(s string) bool {
	if strings.ContainsAny(s, " \t\n\r\"'()[]{}<>,;:!@#$%^&*+-=|\\") {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
			break
		}
	}
	return hasLetter && len(s) > 1 && len(s) < 50
}

var (
	mainContainerStyle = lipgloss.NewStyle().
				PaddingLeft(1).
				PaddingRight(1)

	contentBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(magentaBright).
				PaddingLeft(1).
				PaddingRight(1)

	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(yellowBright)

	selectedStyle = lipgloss.NewStyle().
			Background(magentaBright)
	cursorOnSelectedStyle = lipgloss.NewStyle().
				Background(cyanBright)
	refreshFlashStyle = lipgloss.NewStyle().
				Background(syncedColor)

	statusStyle = lipgloss.NewStyle().
			Foreground(dimColor)
)

const (
	checkIcon = "V"
	warnIcon  = "!"
	questIcon = "?"
	deltaIcon = "^"
	dotIcon   = "."
)

func (m *Model) View() tea.View {
	m.renderCount++

	content := m.viewScreen()

	m.storeRenderedContent(content)

	content = m.applySelectionHighlight(content)

	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

func (m *Model) viewScreen() string {
	if !m.ready && m.state.Mode != model.ModeNormal {
		return statusStyle.Render("Starting…")
	}
	return m.viewModeScreen()
}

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

func (m *Model) viewCommandScreen() string {
	if m.state.Rollback != nil {
		return m.renderRollbackLayout()
	}
	return m.renderMainLayout()
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

type FullScreenViewOptions struct {
	ContentBordered bool
	BorderColor     color.Color
}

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

	finalContent := strings.Join(sections, "\n")
	totalHeight := m.state.Terminal.Rows
	return mainContainerStyle.Height(totalHeight).Render(finalContent)
}

func (m *Model) fullScreenContentBorder(header, status string, borderColor color.Color) lipgloss.Style {
	overhead := countLines(header) + countLines(status)
	availableRows := max(1, m.state.Terminal.Rows-overhead)
	contentWidth := max(0, m.state.Terminal.Cols-2)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Width(contentWidth).
		Height(availableRows).
		PaddingLeft(1).
		PaddingRight(1).
		AlignVertical(lipgloss.Top)
}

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
			lines[i] = clipAnsiToWidth(line, max(0, width-1)) + "…"
		}
	}
	return strings.Join(lines, "\n")
}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

var bgColorRE = regexp.MustCompile("\x1b\\[(?:[0-9;]*;)?(?:4[0-7]|10[0-7]|48;[25];[0-9;]+)m")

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

func sgrParamsHaveBg(params []string) bool {
	for i := 0; i < len(params); i++ {
		p := params[i]
		switch {
		case isBgColorParam(p):
			return true
		case p == "38":
			i += fgPayloadLen(params[i+1:])
		}
	}
	return false
}

func isBgColorParam(p string) bool {
	switch {
	case len(p) == 2 && p[0] == '4' && p[1] >= '0' && p[1] <= '7':
		return true
	case len(p) == 3 && p[0] == '1' && p[1] == '0' && p[2] >= '0' && p[2] <= '7':
		return true
	}
	return p == "48"
}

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

var resetRE = regexp.MustCompile("\x1b\\[0?m")

func desaturateANSI(s string) string {
	dim := lipgloss.NewStyle().Foreground(dimColor)
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = desaturateLine(line, dim)
	}
	return strings.Join(lines, "\n")
}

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

func desaturateSegment(seg, reset string, dim lipgloss.Style) string {
	if seg == "" && reset == "" {
		return ""
	}
	if segmentHasBgColor(seg) {
		return seg + reset
	}
	return dim.Render(ansiRE.ReplaceAllString(seg, ""))
}

func padLeft(s string, width int) string {
	n := width - lipgloss.Width(s)
	if n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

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

func (m *Model) visibleItemsIndex() *model.AppIndex {
	if m.state.Index == nil && len(m.state.Apps) > 0 {
		m.setApps(m.state.Apps)
	}
	return m.state.Index
}

func (m *Model) visibleBaseItems(idx *model.AppIndex) []interface{} {
	sel := &m.state.Selections
	switch m.state.Navigation.View {
	case model.ViewClusters:
		return visibleIndexItems(idx, func(i *model.AppIndex) []string { return i.Clusters })
	case model.ViewNamespaces:
		return visibleIndexItems(idx, func(i *model.AppIndex) []string {
			return i.ScopedNamespaces(m.state.Apps, sel.ScopeClusters)
		})
	case model.ViewProjects:
		return visibleIndexItems(idx, func(i *model.AppIndex) []string {
			return i.ScopedProjects(m.state.Apps, sel.ScopeClusters, sel.ScopeNamespaces)
		})
	case model.ViewApplicationSets:
		return visibleIndexItems(idx, func(i *model.AppIndex) []string { return i.ApplicationSets })
	case model.ViewApps:
		return m.visibleAppItems(idx)
	case model.ViewContexts:
		return visibleStringItems(m.state.ContextNames)
	}
	return nil
}

func visibleIndexItems(idx *model.AppIndex, values func(*model.AppIndex) []string) []interface{} {
	if idx == nil {
		return nil
	}
	return visibleStringItems(values(idx))
}

func visibleStringItems(values []string) []interface{} {
	var items []interface{}
	for _, v := range values {
		items = append(items, v)
	}
	return items
}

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

func filterVisibleApps(items []interface{}, f string) []interface{} {
	filtered := make([]interface{}, 0, len(items))
	for _, it := range items {
		if visibleAppMatches(it.(model.App), f) {
			filtered = append(filtered, it)
		}
	}
	return filtered
}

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

func sortStrings(items []string) {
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
	content := strings.Join(m.authRequiredSections(serverText), "\n")
	status := statusStyle.Render("Press l to view logs, q to quit.")

	return m.renderFullScreenViewWithOptions(header, content, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     outOfSyncColor,
	})
}

func (m *Model) authRequiredSections(serverText string) []string {
	if m.login.browser != nil {
		return m.login.browser.screenSections(m.contentInnerWidth())
	}
	if m.login.offer != nil {
		return append(m.login.offer.screenSections(serverText), m.login.problemSections(m.contentInnerWidth())...)
	}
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

	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6)

	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)
	title := center.Render(confirmSyncTitle(m.confirmSyncSubject(target)))
	buttons := center.Render(m.confirmSyncButtons())

	aux := renderSyncOptions(m.confirmSyncOptions(), innerWidth)

	body := strings.Join([]string{title, "", aux, "", buttons}, "\n")
	return confirmSyncFrame(body, modalWidth)
}

func (m *Model) confirmSyncSubject(target string) string {
	if target == "__MULTI__" {
		return fmt.Sprintf("%d application(s)", len(m.state.Selections.SelectedApps))
	}
	return qualifiedAppName(model.AppActionTarget{AppName: target, AppNamespace: m.state.Modals.ConfirmTargetNamespace})
}

func confirmSyncTitle(subject string) string {
	syncPart := statusStyle.Render("Sync ")
	subjectStyled := lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
	qmark := statusStyle.Render("?")
	return syncPart + subjectStyled + qmark
}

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

func (m *Model) confirmSyncOptions() []syncOption {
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

func confirmSyncFrame(body string, modalWidth int) string {
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(modalWidth)

	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(body))
}

func (m *Model) renderDiffView() string {
	if m.state.Diff == nil {
		return contentBorderStyle.Render("No diff loaded")
	}
	lines := filterDiffLines(m.state.Diff.Content, m.state.Diff.SearchQuery)
	start, end := m.clampDiffOffset(len(lines), diffContentHeight(m.state.Terminal.Rows))
	body := strings.Join(lines[start:end], "\n")

	title := headerStyle.Render(m.state.Diff.Title)
	status := statusStyle.Render(fmt.Sprintf("%d-%d/%d  j/k, g/G, / search, esc/q back", start+1, end, len(lines)))

	contentWidth := max(0, m.state.Terminal.Cols-4)

	content := contentBorderStyle.Width(contentWidth).Render(body)

	viewContent := strings.Join([]string{title, content, status}, "\n")
	return mainContainerStyle.Width(m.state.Terminal.Cols).Render(viewContent)
}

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

func diffContentHeight(rows int) int {
	const (
		TITLE_LINES            = 1
		STATUS_LINES           = 1
		BORDER_LINES           = 2
		MAIN_CONTAINER_PADDING = 1
	)
	overhead := TITLE_LINES + STATUS_LINES + BORDER_LINES + MAIN_CONTAINER_PADDING
	return max(3, rows-overhead)
}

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

func truncateWithEllipsis(text string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if maxWidth <= 3 {
		return text[:min(len(text), maxWidth)]
	}

	if lipgloss.Width(text) <= maxWidth {
		return text
	}

	targetWidth := maxWidth - 3
	if targetWidth <= 0 {
		return "..."
	}

	for i := len(text); i > 0; i-- {
		if i < len(text) && !utf8.RuneStart(text[i]) {
			continue
		}
		truncated := text[:i]
		if lipgloss.Width(truncated) <= targetWidth {
			return truncated + "..."
		}
	}

	return "..."
}

func (m *Model) readLogContent() string {
	logFile := os.Getenv(logFileEnvVar)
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
		BorderColor:     outOfSyncColor,
	})
}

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

func structuredErrorTitle(err *apperrors.ArgonautError) string {
	titleStyle := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	errorTitle := string(err.Category)
	if errorTitle == "" {
		errorTitle = "Error"
	}
	return titleStyle.Render(titleWords(strings.ReplaceAll(errorTitle, "_", " "))) + "\n\n"
}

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

func errorContextText(err *apperrors.ArgonautError) string {
	if len(err.Context) == 0 {
		return ""
	}
	text := "\nContext:\n"
	for _, key := range slices.Sorted(maps.Keys(err.Context)) {
		text += errorContextLine(err.Message, key, err.Context[key])
	}
	return text
}

func errorContextLine(message, key string, value interface{}) string {
	if key == "timeout" && strings.Contains(message, fmt.Sprintf("%v", value)) {
		return ""
	}
	if key == "statusCode" {
		codeStyle := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
		return fmt.Sprintf("  HTTP Status: %s\n", codeStyle.Render(fmt.Sprintf("%v", value)))
	}
	if key == "url" || key == "method" {
		return ""
	}
	contextStyle := lipgloss.NewStyle().Foreground(unknownColor)
	return fmt.Sprintf("  %s: %s\n", contextStyle.Render(key), contextStyle.Render(fmt.Sprintf("%v", value)))
}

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

func (m *Model) renderConnectionErrorView() string {
	header := m.renderBanner()
	errorContent := connectionErrorText()

	status := ""

	return m.renderFullScreenViewWithOptions(header, errorContent, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     outOfSyncColor,
	})
}

func connectionErrorText() string {
	titleStyle := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	errorContent := titleStyle.Render("Connection Error") + "\n\n"

	messageStyle := lipgloss.NewStyle().Foreground(whiteBright)
	errorContent += messageStyle.Render("Unable to connect to Argo CD server.\n\nPlease check that:\n• Argo CD server is running\n• Network connection is available\n• Server URL and port are correct") + "\n\n"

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

func (m *Model) renderCoreDetectedView() string {
	header := m.renderBanner()
	errorContent := strings.Join(coreDetectedSections(), "\n")
	status := statusStyle.Render("Press q or Esc to exit")

	return m.renderFullScreenViewWithOptions(header, errorContent, status, FullScreenViewOptions{
		ContentBordered: true,
		BorderColor:     yellowBright,
	})
}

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

func titleWords(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
