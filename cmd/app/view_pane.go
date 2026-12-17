package main

// Geometry and framing for the tree view's side panes (events, sync status).
// All pane measurements live here so the layout math cannot drift between
// the renderers and the scroll/viewport calculations.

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

// paneSideMinCols is the narrowest terminal that fits the tree and the pane
// side by side; below it the pane drops to the bottom, spending height
// instead of width.
const paneSideMinCols = 100

// The pane's outer width in side-by-side mode scales with the terminal:
// tree width has diminishing returns past ~80 rendered columns, so growth
// beyond that goes to the pane until it reaches its own useful maximum.
const (
	paneSideMinBoxWidth   = 50 // matches the design mock at 100 cols
	paneSideMaxBoxWidth   = 100
	treePreferredBoxWidth = 82 // tree renders 2 narrower: ~80 columns
)

// paneLayout describes how the tree box and the pane box share the screen.
type paneLayout struct {
	side          bool // side-by-side (wide) vs stacked bottom pane (narrow)
	paneBoxWidth  int  // pane outer width, borders included
	paneBodyWidth int  // pane content columns inside the frame
	treeBoxWidth  int  // tree box outer width
	paneBodyRows  int  // pane content rows inside the frame
	treeBodyRows  int  // tree content rows
}

// paneContentRows is how many body lines fit below the frame's fixed top
// padding row (see renderPaneFrame).
func (l paneLayout) paneContentRows() int {
	return max(0, l.paneBodyRows-1)
}

// paneLayout computes the split for the given row budget (the rows the tree
// body alone would get with no pane open).
func (m *Model) paneLayout(availableRows int) paneLayout {
	cols := m.state.Terminal.Cols
	if cols >= paneSideMinCols {
		return sidePaneLayout(cols, availableRows)
	}
	return bottomPaneLayout(cols, availableRows)
}

// sidePaneLayout puts the tree and the pane side by side.
func sidePaneLayout(cols, availableRows int) paneLayout {
	// renderTreePanel renders 2 cells narrower than the width it is
	// given (the full-width call passes cols and renders cols-2), so
	// the tree box gets cols-pane for a rendered row of exactly
	// cols-2 — flush with the status line and command bar.
	paneBox := min(max(cols-treePreferredBoxWidth, paneSideMinBoxWidth), paneSideMaxBoxWidth)
	return paneLayout{
		side:          true,
		paneBoxWidth:  paneBox,
		paneBodyWidth: paneBox - 4, // borders + one space padding each side
		treeBoxWidth:  cols - paneBox,
		paneBodyRows:  max(0, availableRows-1), // frame total == tree box total height
		treeBodyRows:  availableRows,
	}
}

// bottomPaneLayout stacks the pane under the tree: it spends height instead
// of width; the tree keeps full width.
func bottomPaneLayout(cols, availableRows int) paneLayout {
	// (treeBoxWidth carries the legacy renderTreePanel convention where the
	// rendered box comes out 2 cells narrower than the given width.)
	paneRows := min(max(availableRows-6, 3), 12)
	paneBox := max(0, cols-2)
	return paneLayout{
		side:          false,
		paneBoxWidth:  paneBox,
		paneBodyWidth: paneBox - 4,
		treeBoxWidth:  cols,
		paneBodyRows:  paneRows,
		treeBodyRows:  max(0, availableRows-paneRows-2), // pane borders come out of the budget
	}
}

// statusGlyph maps a phase or sync-result code to its glyph and color.
func statusGlyph(status string) (string, color.Color) {
	switch status {
	case "Failed", "Error", "SyncFailed", "Terminating":
		return "✖", currentPalette.Danger
	case "Running":
		return "◌", currentPalette.Progress
	case "Pruned", "PruneSkipped":
		return "–", currentPalette.Dim
	default: // Succeeded, Synced, Healthy
		return "✔", currentPalette.Success
	}
}

// messageTokenRE finds highlightable tokens in message text: hex object
// names (shortened git shas, pod-template hashes) and the substituted "you".
// The digit+letter guard below avoids coloring date-like numbers.
var messageTokenRE = regexp.MustCompile(`\b(?:[0-9a-f]{7,40}|you)\b`)

// styleMessageLine dims a wrapped message line, giving embedded shas their
// identity color (so repeats are spottable) and "you" a highlight.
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
			continue // digits or letters alone are likelier words/numbers
		}
		b.WriteString(dim.Render(line[last:loc[0]]))
		b.WriteString(style.Render(token))
		last = loc[1]
	}
	b.WriteString(dim.Render(line[last:]))
	return b.String()
}

// selfToYou rewrites "<selfUser> initiated …" as "you initiated …" when the
// message names the session's own user.
func selfToYou(message, selfUser string) string {
	if selfUser == "" {
		return message
	}
	return strings.ReplaceAll(message, selfUser+" initiated", "you initiated")
}

// renderEventCards formats normalized events as display lines: a header row
// (warning marker + reason left, "xN · age" right) and the wrapped message
// indented beneath, with a blank line between cards.
func renderEventCards(events []model.ResourceEvent, width int, now time.Time, selfUser string) []string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)

	var lines []string
	for i, e := range events {
		if i > 0 {
			lines = append(lines, "")
		}
		// Warnings are marked by color alone; reasons stay flush left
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

// renderSyncStatusBody formats the last operation's state as display lines:
// a label/value block followed by the per-resource RESULT rows.
func renderSyncStatusBody(details *model.SyncStatusDetails, width int, now time.Time, selfUser string) []string {
	fields := &paneFields{width: width}
	addSyncOperationFields(fields, details)
	addSyncTimingFields(fields, details, now)
	addSyncOriginFields(fields, details, selfUser)
	return append(fields.lines, syncResultRows(details.Resources, width)...)
}

// addSyncOperationFields adds the operation, its phase and what it waits on.
func addSyncOperationFields(fields *paneFields, details *model.SyncStatusDetails) {
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	_, phaseColor := statusGlyph(details.Phase)
	operation := details.Operation
	if operation == "" {
		operation = "Sync"
	}
	// The qualifier is the whole point: Argo CD gives a dry run and a
	// resource-scoped sync the same phase as a full one.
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
	// Argo CD parks the operation in Running with no message when a resource
	// carries Prune=confirm, so the reason has to come from the resource list.
	if details.AwaitingPruneConfirmation {
		fields.row("Waiting on", "prune confirmation", lipgloss.NewStyle().Foreground(currentPalette.Warning))
	}
}

// addSyncTimingFields adds when the operation started, how long it ran and
// the revision it synced to.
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

// addSyncOriginFields adds who started the operation and its message.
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

// paneLabelWidth is the label column of a pane's label/value rows.
const paneLabelWidth = 14

// paneFields collects the label/value rows of a pane's status block.
type paneFields struct {
	lines []string
	width int
}

// paneField is one label/value row. suffix trails the value dimmed — the
// terminate hint has to sit beside the phase it acts on, not at the far
// edge of the pane.
type paneField struct {
	name   string
	value  string
	style  lipgloss.Style
	suffix string
}

// row adds a field with no suffix.
func (p *paneFields) row(name, value string, style lipgloss.Style) {
	p.add(paneField{name: name, value: value, style: style})
}

// add wraps the value beside its label and appends the suffix to the last
// line.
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
}

// trailer is the suffix as it rides on the value's line. It has to be paid
// for before wrapping — otherwise a narrow pane overflows.
func (p *paneFields) trailer(f paneField) string {
	if f.suffix == "" {
		return ""
	}
	trailer := "  " + f.suffix
	// Dropped rather than wrapped when the row cannot hold both: a
	// hint on its own line reads as a field, not as part of the value.
	if paneLabelWidth+lipgloss.Width(f.value)+lipgloss.Width(trailer) > p.width {
		return ""
	}
	return trailer
}

// syncResultRows renders the RESULT section: one row per resource.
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

// syncResultRow renders one resource's result row and its message lines.
func syncResultRow(r model.SyncResourceResult, width int) []string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	glyph, glyphColor := statusGlyph(r.Status)
	glyphStyle := lipgloss.NewStyle().Foreground(glyphColor)
	name := r.Name
	if r.Namespace != "" {
		name = r.Namespace + "/" + r.Name
	}
	// The status must survive at the row's end; the kind stays in
	// its 13-cell column and the name yields the rest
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

// paneMessageLines wraps a result message, indented, skipping empty parts.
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

// severityColor mirrors the tree rows' status coloring for the pane's
// status fields.
func severityColor(s string) color.Color {
	switch strings.ToLower(s) {
	case "healthy", "running", "synced", "succeeded":
		return currentPalette.Success
	case "progressing", "pending":
		return currentPalette.Progress
	case "degraded", "error", "crashloop", "failed", "syncfailed":
		return currentPalette.Danger
	default:
		return currentPalette.Unknown
	}
}

// renderResourceStatusBody formats a resource row's status block: the tree's
// local knowledge (health, sync, age, health message) plus the resource's
// own row from the app's last sync RESULT. Unknown fields are skipped.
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

// addResourceStatusFields adds the tree's known health, sync, age and health
// message.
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

// findSyncResult returns the first RESULT row for the target, or nil.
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

// paneOpen reports whether the side pane is open.
func (m *Model) paneOpen() bool {
	return m.state.Events != nil
}

// renderSidePane renders the open pane at the given geometry, clamping its
// scroll offset to the content (the diff pager pattern). Application rows
// show the last sync operation's status block above the events.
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

// sidePaneTitle names the pane's target in the frame's top border.
func sidePaneTitle(target model.EventsTarget) string {
	if paneTargetsApp(target) {
		return "Application " + target.AppName
	}
	return fmt.Sprintf("%s %s", target.Resource.Kind, target.Resource.Name)
}

// paneTargetsApp reports whether the pane is open on an application row
// rather than on one of its resources.
func paneTargetsApp(target model.EventsTarget) bool {
	return target.Resource == (model.EventsResource{})
}

// sidePaneStatusSection renders the status block above the events: the
// last sync operation on application rows, the resource status otherwise.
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

// paneWrapStyled wraps text to the pane body and styles each line.
func paneWrapStyled(text string, width int, style lipgloss.Style) []string {
	var lines []string
	for _, part := range wrapAnsiToWidth(text, max(1, width)) {
		lines = append(lines, style.Render(part))
	}
	return lines
}

// sidePaneEventsSection renders the EVENTS heading and the events, or why
// there are none.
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

// sidePaneSyncPolicySection renders the app's sync policy below the events
// on application rows.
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

// sidePaneFrameStatus is the auto-refresh cadence, or the data age once
// data has landed; empty when auto-refresh is off.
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

// paneFrame describes the frame around a pane body.
type paneFrame struct {
	Title     string
	Width     int  // outer width, borders included
	BodyRows  int  // body rows to render (padded with blanks)
	Flush     bool // skip the blank breathing row under the title
	MoreAbove bool
	MoreBelow bool
	// Status is anchored at the top border's right edge (the pane's
	// auto-refresh cadence and data age)
	Status string
}

// renderPaneFrame draws a manually-composed rounded frame: the title lives
// in the top border with the status at its right edge, scroll markers anchor
// at fixed spots in the borders (▲ top-right, ▼ bottom-right) so users learn
// where to look.
func renderPaneFrame(f paneFrame, body []string) string {
	return paneFrameTop(f) + "\n" + paneFrameBody(f, body) + paneFrameBottom(f)
}

// paneFrameTop draws the top border: ╭─ Title ────[ status ─][ ▲ more above ─]╮
func paneFrameTop(f paneFrame) string {
	borderStyle := lipgloss.NewStyle().Foreground(currentPalette.Border)
	titleStyle := lipgloss.NewStyle().Foreground(currentPalette.Text)
	topRight, topRightWidth := paneFrameTopRight(f)
	title := f.Title
	maxTitle := f.Width - 6 - topRightWidth // "╭─ " + " " + filler + "╮"
	if lipgloss.Width(title) > maxTitle {
		title = clipAnsiToWidth(title, max(0, maxTitle-1)) + "…"
	}
	fill := f.Width - lipgloss.Width(title) - 5 - topRightWidth // "╭─ " + " " + "╮"
	return borderStyle.Render("╭─ ") + titleStyle.Render(title) +
		borderStyle.Render(" "+strings.Repeat("─", max(0, fill))) + topRight + borderStyle.Render("╮")
}

// paneFrameTopRight renders the status and the ▲ marker for the top border's
// right edge, with their width in cells.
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

// paneFrameBody draws the body rows, padded to the frame's height and width.
// Unless Flush, the first row is blank — breathing room between the title
// and the content.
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

// paneFrameBottom draws the bottom border: ╰────[ ▼ more below ─]╯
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
