package main

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/humantime"
	"github.com/darksworm/argonaut/pkg/model"
)

const paneSideMinCols = 100

const (
	paneSideMinBoxWidth   = 50
	paneSideMaxBoxWidth   = 100
	treePreferredBoxWidth = 82
)

type paneLayout struct {
	side          bool
	paneBoxWidth  int
	paneBodyWidth int
	treeBoxWidth  int
	paneBodyRows  int
	treeBodyRows  int
}

func (l paneLayout) paneContentRows() int {
	return max(0, l.paneBodyRows-1)
}

func (m *Model) paneLayout(availableRows int) paneLayout {
	cols := m.state.Terminal.Cols
	if cols >= paneSideMinCols {
		return sidePaneLayout(cols, availableRows)
	}
	return bottomPaneLayout(cols, availableRows)
}

func sidePaneLayout(cols, availableRows int) paneLayout {
	paneBox := min(max(cols-treePreferredBoxWidth, paneSideMinBoxWidth), paneSideMaxBoxWidth)
	return paneLayout{
		side:          true,
		paneBoxWidth:  paneBox,
		paneBodyWidth: paneBox - 4,
		treeBoxWidth:  cols - paneBox,
		paneBodyRows:  max(0, availableRows-1),
		treeBodyRows:  availableRows,
	}
}

func bottomPaneLayout(cols, availableRows int) paneLayout {
	paneRows := min(max(availableRows-6, 3), 12)
	paneBox := max(0, cols-2)
	return paneLayout{
		side:          false,
		paneBoxWidth:  paneBox,
		paneBodyWidth: paneBox - 4,
		treeBoxWidth:  cols,
		paneBodyRows:  paneRows,
		treeBodyRows:  max(0, availableRows-paneRows-2),
	}
}

func statusGlyph(status string) (string, color.Color) {
	switch status {
	case "Failed", "Error", "SyncFailed", "Terminating":
		return "✖", currentPalette.Danger
	case "Running":
		return "◌", currentPalette.Progress
	case "Pruned", "PruneSkipped":
		return "–", currentPalette.Dim
	default:
		return "✔", currentPalette.Success
	}
}

var messageTokenRE = regexp.MustCompile(`\b(?:[0-9a-f]{7,40}|you)\b`)

func styleMessageLine(line string) string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	var b strings.Builder
	last := 0
	for _, loc := range messageTokenRE.FindAllStringIndex(line, -1) {
		token := line[loc[0]:loc[1]]
		var style lipgloss.Style
		switch {
		case token == "you":
			style = lipgloss.NewStyle().Foreground(currentPalette.Text).Bold(true)
		case strings.ContainsAny(token, "abcdef") && strings.ContainsAny(token, "0123456789"):
			style = lipgloss.NewStyle().Foreground(currentPalette.ShaColor(token))
		default:
			continue
		}
		b.WriteString(dim.Render(line[last:loc[0]]))
		b.WriteString(style.Render(token))
		last = loc[1]
	}
	b.WriteString(dim.Render(line[last:]))
	return b.String()
}

func selfToYou(message, selfUser string) string {
	if selfUser == "" {
		return message
	}
	return strings.ReplaceAll(message, selfUser+" initiated", "you initiated")
}

func renderEventCards(events []model.ResourceEvent, width int, now time.Time, selfUser string) []string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)

	var lines []string
	for i, e := range events {
		if i > 0 {
			lines = append(lines, "")
		}
		reasonStyle := lipgloss.NewStyle().Foreground(currentPalette.Text)
		if e.Type == "Warning" {
			reasonStyle = lipgloss.NewStyle().Foreground(currentPalette.Danger)
		}
		meta := fmt.Sprintf("x%d · %s", e.Count, humantime.Ago(e.LastSeen, now))
		gap := max(1, width-lipgloss.Width(e.Reason)-lipgloss.Width(meta))
		lines = append(lines, reasonStyle.Render(e.Reason)+strings.Repeat(" ", gap)+dim.Render(meta))
		for _, part := range wrapAnsiToWidth(selfToYou(e.Message, selfUser), max(1, width-2)) {
			lines = append(lines, "  "+styleMessageLine(part))
		}
	}
	return lines
}

func renderSyncStatusBody(details *model.SyncStatusDetails, width int, now time.Time, selfUser string) []string {
	fields := &paneFields{width: width}
	addSyncOperationFields(fields, details)
	addSyncTimingFields(fields, details, now)
	addSyncOriginFields(fields, details, selfUser)
	return append(fields.lines, syncResultRows(details.Resources, width)...)
}

func addSyncOperationFields(fields *paneFields, details *model.SyncStatusDetails) {
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	_, phaseColor := statusGlyph(details.Phase)
	operation := details.Operation
	if operation == "" {
		operation = "Sync"
	}
	if details.OperationNote != "" {
		fields.row("Operation", operation+" ("+details.OperationNote+")", text)
	} else {
		fields.row("Operation", operation, text)
	}
	terminateHint := ""
	if details.Phase == "Running" {
		terminateHint = "[t] terminate"
	}
	fields.add(paneField{name: "Phase", value: details.Phase, style: lipgloss.NewStyle().Foreground(phaseColor), suffix: terminateHint})
	if details.AwaitingPruneConfirmation {
		fields.add(paneField{name: "Waiting on", value: "prune confirmation", style: lipgloss.NewStyle().Foreground(currentPalette.Warning), suffix: "[c] confirm", suffixMayWrap: true})
	}
}

func addSyncTimingFields(fields *paneFields, details *model.SyncStatusDetails, now time.Time) {
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	fields.row("Started", humantime.AgoLong(details.StartedAt, now), text)
	duration := details.FinishedAt.Sub(details.StartedAt)
	if details.FinishedAt.IsZero() {
		duration = now.Sub(details.StartedAt)
	}
	fields.row("Duration", humantime.Duration(duration), text)
	if details.Revision != "" {
		revision := details.Revision
		if len(revision) > 8 {
			revision = revision[:8]
		}
		fields.row("Revision", revision, lipgloss.NewStyle().Foreground(currentPalette.ShaColor(revision)))
	}
}

func addSyncOriginFields(fields *paneFields, details *model.SyncStatusDetails, selfUser string) {
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	switch {
	case details.InitiatedBy != "" && details.InitiatedBy == selfUser:
		fields.row("Initiated by", "you", text.Bold(true))
	case details.InitiatedBy != "":
		fields.row("Initiated by", details.InitiatedBy, text)
	case details.Automated:
		fields.row("Initiated by", "automated sync policy", text)
	}
	if details.Message != "" {
		fields.row("Message", details.Message, lipgloss.NewStyle().Foreground(currentPalette.Dim))
	}
}

const paneLabelWidth = 14

type paneFields struct {
	lines []string
	width int
}

type paneField struct {
	name          string
	value         string
	style         lipgloss.Style
	suffix        string
	suffixMayWrap bool
}

func (p *paneFields) row(name, value string, style lipgloss.Style) {
	p.add(paneField{name: name, value: value, style: style})
}

func (p *paneFields) add(f paneField) {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	trailer := p.trailer(f)
	for i, part := range wrapAnsiToWidth(f.value, max(1, p.width-paneLabelWidth-lipgloss.Width(trailer))) {
		label := strings.Repeat(" ", paneLabelWidth)
		if i == 0 {
			label = dim.Render(fmt.Sprintf("%-*s", paneLabelWidth, f.name))
		}
		p.lines = append(p.lines, label+f.style.Render(part))
	}
	if trailer != "" && len(p.lines) > 0 {
		p.lines[len(p.lines)-1] += dim.Render(trailer)
	}
	if trailer == "" && f.suffixMayWrap {
		p.lines = append(p.lines, strings.Repeat(" ", paneLabelWidth)+dim.Render(f.suffix))
	}
}

func (p *paneFields) trailer(f paneField) string {
	if f.suffix == "" {
		return ""
	}
	trailer := "  " + f.suffix
	if paneLabelWidth+lipgloss.Width(f.value)+lipgloss.Width(trailer) > p.width {
		return ""
	}
	return trailer
}

func syncResultRows(resources []model.SyncResourceResult, width int) []string {
	if len(resources) == 0 {
		return nil
	}
	lines := []string{"", lipgloss.NewStyle().Foreground(currentPalette.Dim).Render("RESULT")}
	for _, r := range resources {
		lines = append(lines, syncResultRow(r, width)...)
	}
	return lines
}

func syncResultRow(r model.SyncResourceResult, width int) []string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	glyph, glyphColor := statusGlyph(r.Status)
	glyphStyle := lipgloss.NewStyle().Foreground(glyphColor)
	name := r.Name
	if r.Namespace != "" {
		name = r.Namespace + "/" + r.Name
	}
	kind := r.Kind
	if lipgloss.Width(kind) > 13 {
		kind = clipAnsiToWidth(kind, 12) + "…"
	}
	maxName := width - lipgloss.Width(fmt.Sprintf("%s %-13s", glyph, kind)) - lipgloss.Width(r.Status) - 1
	if lipgloss.Width(name) > maxName {
		name = clipAnsiToWidth(name, max(0, maxName-1)) + "…"
	}
	left := fmt.Sprintf("%s %-13s%s", glyph, kind, name)
	gap := max(1, width-lipgloss.Width(left)-lipgloss.Width(r.Status))
	row := glyphStyle.Render(glyph) + " " + text.Render(fmt.Sprintf("%-13s", kind)) + dim.Render(name) +
		strings.Repeat(" ", gap) + glyphStyle.Render(r.Status)
	return append([]string{row}, paneMessageLines(r.Message, width)...)
}

func paneMessageLines(message string, width int) []string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	var lines []string
	for _, part := range wrapAnsiToWidth(message, max(1, width-2)) {
		if part != "" {
			lines = append(lines, "  "+dim.Render(part))
		}
	}
	return lines
}

func renderResourceStatusBody(status *model.ResourceStatusSummary, details *model.SyncStatusDetails, target model.EventsResource, width int, now time.Time) []string {
	fields := &paneFields{width: width}
	if status != nil {
		addResourceStatusFields(fields, status, now)
	}
	if r := findSyncResult(details, target); r != nil {
		fields.row("Last sync", r.Status, lipgloss.NewStyle().Foreground(severityColor(r.Status)))
		fields.lines = append(fields.lines, paneMessageLines(r.Message, width)...)
	}
	return fields.lines
}

func addResourceStatusFields(fields *paneFields, status *model.ResourceStatusSummary, now time.Time) {
	if status.Health != "" {
		fields.row("Health", status.Health, lipgloss.NewStyle().Foreground(severityColor(status.Health)))
	}
	if status.Sync != "" {
		fields.row("Sync", status.Sync, lipgloss.NewStyle().Foreground(severityColor(status.Sync)))
	}
	if !status.CreatedAt.IsZero() {
		fields.row("Age", humantime.Age(status.CreatedAt, now), lipgloss.NewStyle().Foreground(currentPalette.Text))
	}
	if status.HealthMessage != "" {
		fields.row("Message", status.HealthMessage, lipgloss.NewStyle().Foreground(currentPalette.Dim))
	}
}

func severityColor(status string) color.Color {
	return currentPalette.StatusColor(status)
}

func findSyncResult(details *model.SyncStatusDetails, target model.EventsResource) *model.SyncResourceResult {
	if details == nil {
		return nil
	}
	for i := range details.Resources {
		r := &details.Resources[i]
		if r.Kind == target.Kind && r.Namespace == target.Namespace && r.Name == target.Name {
			return r
		}
	}
	return nil
}

func (m *Model) paneOpen() bool {
	return m.state.Events != nil
}

func (m *Model) renderSidePane(l paneLayout) string {
	st := m.state.Events
	if st == nil {
		return ""
	}
	title := sidePaneTitle(st.Target)
	body := m.sidePaneStatusSection(st, l.paneBodyWidth)
	if len(body) > 0 {
		body = append(body, "")
	}
	body = append(body, m.sidePaneEventsSection(st, l.paneBodyWidth)...)
	body = append(body, m.sidePaneSyncPolicySection(st, l.paneBodyWidth)...)
	frameStatus := m.sidePaneFrameStatus(st)

	capacity := l.paneContentRows()
	st.Offset = min(max(0, st.Offset), max(0, len(body)-capacity))
	visible := body[st.Offset:min(st.Offset+capacity, len(body))]
	return renderPaneFrame(paneFrame{
		Title:     title,
		Width:     l.paneBoxWidth,
		BodyRows:  l.paneBodyRows,
		MoreAbove: st.Offset > 0,
		MoreBelow: st.Offset+capacity < len(body),
		Status:    frameStatus,
	}, visible)
}

func sidePaneTitle(target model.EventsTarget) string {
	if paneTargetsApp(target) {
		return "Application " + target.AppName
	}
	return fmt.Sprintf("%s %s", target.Resource.Kind, target.Resource.Name)
}

func paneTargetsApp(target model.EventsTarget) bool {
	return target.Resource == (model.EventsResource{})
}

func (m *Model) sidePaneStatusSection(st *model.EventsState, width int) []string {
	if !paneTargetsApp(st.Target) {
		return renderResourceStatusBody(st.ResourceStatus, st.Details, st.Target.Resource, width, m.now())
	}
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	switch {
	case st.DetailsLoading:
		return []string{dim.Render("Loading sync status…")}
	case st.DetailsError != "":
		return paneWrapStyled(st.DetailsError, width, lipgloss.NewStyle().Foreground(currentPalette.Danger))
	case st.Details == nil:
		return []string{dim.Render("This application has never been synced.")}
	}
	return renderSyncStatusBody(st.Details, width, m.now(), m.currentUsername)
}

func paneWrapStyled(text string, width int, style lipgloss.Style) []string {
	var lines []string
	for _, part := range wrapAnsiToWidth(text, max(1, width)) {
		lines = append(lines, style.Render(part))
	}
	return lines
}

func (m *Model) sidePaneEventsSection(st *model.EventsState, width int) []string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	lines := []string{dim.Render("EVENTS")}
	switch {
	case st.Notice != "":
		return append(lines, paneWrapStyled(st.Notice, width, dim)...)
	case st.Loading:
		return append(lines, dim.Render("Loading events…"))
	case st.Error != "":
		return append(lines, paneWrapStyled(st.Error, width, lipgloss.NewStyle().Foreground(currentPalette.Danger))...)
	case len(st.Items) == 0:
		return append(lines, dim.Render("No events."))
	}
	return append(lines, renderEventCards(st.Items, width, m.now(), m.currentUsername)...)
}

func (m *Model) sidePaneSyncPolicySection(st *model.EventsState, width int) []string {
	if !paneTargetsApp(st.Target) {
		return nil
	}
	lines := renderAppSyncPolicyLines(m.findAppByNameAndNamespace(st.Target.AppName, st.Target.AppNamespace), width)
	if len(lines) == 0 {
		return nil
	}
	heading := lipgloss.NewStyle().Foreground(currentPalette.Dim).Render("SYNC POLICY")
	return append([]string{"", heading}, lines...)
}

func (m *Model) sidePaneFrameStatus(st *model.EventsState) string {
	interval := m.config.GetEventsRefreshInterval()
	if interval <= 0 {
		return ""
	}
	if st.LastRefreshed.IsZero() {
		return "⟳ " + interval.String()
	}
	return "⟳ updated " + humantime.Ago(st.LastRefreshed, m.now())
}

type paneFrame struct {
	Title     string
	Width     int
	BodyRows  int
	Flush     bool
	MoreAbove bool
	MoreBelow bool
	Status    string
}

func renderPaneFrame(f paneFrame, body []string) string {
	return paneFrameTop(f) + "\n" + paneFrameBody(f, body) + paneFrameBottom(f)
}

func paneFrameTop(f paneFrame) string {
	borderStyle := lipgloss.NewStyle().Foreground(currentPalette.Border)
	titleStyle := lipgloss.NewStyle().Foreground(currentPalette.Text)
	topRight, topRightWidth := paneFrameTopRight(f)
	title := f.Title
	maxTitle := f.Width - 6 - topRightWidth
	if lipgloss.Width(title) > maxTitle {
		title = clipAnsiToWidth(title, max(0, maxTitle-1)) + "…"
	}
	fill := f.Width - lipgloss.Width(title) - 5 - topRightWidth
	return borderStyle.Render("╭─ ") + titleStyle.Render(title) +
		borderStyle.Render(" "+strings.Repeat("─", max(0, fill))) + topRight + borderStyle.Render("╮")
}

func paneFrameTopRight(f paneFrame) (string, int) {
	borderStyle := lipgloss.NewStyle().Foreground(currentPalette.Border)
	topRight := ""
	topRightWidth := 0
	if f.Status != "" {
		statusStyle := lipgloss.NewStyle().Foreground(currentPalette.Dim)
		topRight = borderStyle.Render(" ") + statusStyle.Render(f.Status) + borderStyle.Render(" ─")
		topRightWidth += lipgloss.Width(" " + f.Status + " ─")
	}
	if f.MoreAbove {
		topRight += lipgloss.NewStyle().Foreground(currentPalette.Info).Render(" ▲ more above ") + borderStyle.Render("─")
		topRightWidth += lipgloss.Width(" ▲ more above ─")
	}
	return topRight, topRightWidth
}

func paneFrameBody(f paneFrame, body []string) string {
	borderStyle := lipgloss.NewStyle().Foreground(currentPalette.Border)
	bodyWidth := max(0, f.Width-4)
	pad := 1
	if f.Flush {
		pad = 0
	}
	var b strings.Builder
	for i := 0; i < f.BodyRows; i++ {
		line := strings.Repeat(" ", bodyWidth)
		if i >= pad && i-pad < len(body) && body[i-pad] != "" {
			line = normalizeLinesToWidth(body[i-pad], bodyWidth)
		}
		b.WriteString(borderStyle.Render("│") + " " + line + " " + borderStyle.Render("│"))
		b.WriteString("\n")
	}
	return b.String()
}

func paneFrameBottom(f paneFrame) string {
	borderStyle := lipgloss.NewStyle().Foreground(currentPalette.Border)
	bottomFill := f.Width - 2
	bottomRight := ""
	if f.MoreBelow {
		bottomFill -= lipgloss.Width(" ▼ more below ─")
		bottomRight = lipgloss.NewStyle().Foreground(currentPalette.Info).Render(" ▼ more below ") + borderStyle.Render("─")
	}
	return borderStyle.Render("╰") + borderStyle.Render(strings.Repeat("─", max(0, bottomFill))) + bottomRight + borderStyle.Render("╯")
}
