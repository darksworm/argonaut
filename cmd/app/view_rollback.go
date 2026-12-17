package main

// The rollback view: a full-width deployment history list (capped at 10
// rows) over a detail pane that tracks the row under the cursor. Both panes
// reuse the tree view's frame chrome.

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/humantime"
	"github.com/darksworm/argonaut/pkg/model"
)

// rollbackListMaxRows caps the history list's height; Argo CD's default
// revisionHistoryLimit is 10, and the detail pane needs the rest.
const rollbackListMaxRows = 10

// renderRollbackLayout composes banner + history list + detail pane + status
// line. Always a horizontal split: the list is as tall as the history
// (capped), the full-width detail pane gets the remaining height.
func (m *Model) renderRollbackLayout() string {
	header := m.renderBanner()
	l := m.rollbackPaneLayout(header)

	sections := []string{header}
	if m.state.Terminal.Cols > 100 {
		sections = append(sections, "")
	}
	if bar := m.renderEnhancedCommandBar(); bar != "" {
		sections = append(sections, bar)
	}
	sections = append(sections, m.renderRollbackList(l), m.renderRollbackDetail(l))
	sections = append(sections, m.renderStatusLine())
	base := mainContainerStyle.Render(strings.Join(sections, "\n"))

	rb := m.state.Rollback
	if rb == nil || rb.Mode != "confirm" || rb.Loading {
		return base
	}
	modal := m.renderRollbackConfirmModal()
	return m.composeOverlay(
		lipgloss.NewLayer(desaturateANSI(base)),
		lipgloss.NewLayer(modal).
			X((m.state.Terminal.Cols-lipgloss.Width(modal))/2).
			Y((m.state.Terminal.Rows-lipgloss.Height(modal))/2).
			Z(1),
	)
}

// renderRollbackConfirmModal is the centered confirmation box shown over
// the desaturated rollback view, in the same visual language as the sync
// confirmation modal.
func (m *Model) renderRollbackConfirmModal() string {
	rb := m.state.Rollback
	row := rb.SelectedRow()
	if row == nil {
		return ""
	}

	c := m.rollbackConfirmContent(rb, row)
	modalWidth := m.rollbackConfirmWidth(c)
	innerWidth := max(0, modalWidth-6) // borders(2) + padding(2+2); Width includes the borders
	lines := rollbackConfirmLines(c, innerWidth)

	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cyanBright).
		Padding(1, 2).
		Width(modalWidth)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(strings.Join(lines, "\n")))
}

// rollbackConfirm is the confirm modal's content before it is centered.
type rollbackConfirm struct {
	rb         *model.RollbackState
	verb       string
	title      string
	transition string
	subject    string
}

func (m *Model) rollbackConfirmContent(rb *model.RollbackState, row *model.RollbackRow) rollbackConfirm {
	dim := lipgloss.NewStyle().Foreground(dimColor)

	verb := "Rollback"
	if rb.IsRedeploy() {
		verb = "Redeploy"
	}
	title := dim.Render(verb+" ") +
		lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(rb.AppName) +
		dim.Render("?")

	transition := rollbackShaText(rb.CurrentRevision) + dim.Render(" (current) → ") + rollbackShaText(row.Revision)
	if row.DeployedAt != nil {
		transition += dim.Render(fmt.Sprintf(" (%s)", humantime.Ago(*row.DeployedAt, m.now())))
	}

	maxSubject := min(56, m.state.Terminal.Cols-18)
	subject := truncateWithEllipsis(commitSubject(*row), maxSubject)
	return rollbackConfirm{rb: rb, verb: verb, title: title, transition: transition, subject: subject}
}

func rollbackShaText(revision string) string {
	s := shortRevision(revision)
	return lipgloss.NewStyle().Foreground(currentPalette.ShaColor(s)).Render(s)
}

// rollbackConfirmWidth sizes the modal to its content: the widest line plus
// generous side margins, clamped to the terminal. The margin also hides the
// centering rounding, which drops its spare cell on one side.
func (m *Model) rollbackConfirmWidth(c rollbackConfirm) int {
	naturalWidth := max(lipgloss.Width(c.title), lipgloss.Width(c.transition))
	naturalWidth = max(naturalWidth, lipgloss.Width(c.subject))
	return min(max(56, naturalWidth+12), m.state.Terminal.Cols-6)
}

func rollbackConfirmLines(c rollbackConfirm, innerWidth int) []string {
	dim := lipgloss.NewStyle().Foreground(dimColor)
	// Center by hand: lipgloss puts the odd spare cell on the left, which
	// reads as uneven padding; the wrapper pads the right edge for us
	center := func(s string) string {
		return strings.Repeat(" ", max(0, (innerWidth-lipgloss.Width(s))/2)) + s
	}

	lines := []string{center(c.title), "", center(c.transition)}
	if c.subject != "" {
		lines = append(lines, center(dim.Render(c.subject)))
	}
	if c.rb.AutoSyncEnabled {
		warn := lipgloss.NewStyle().Foreground(yellowBright)
		lines = append(lines, "", center(warn.Render("⚠ Auto-sync on — will be disabled first")))
	}
	lines = append(lines, "", center(rollbackConfirmButtons(c.verb, c.rb.ConfirmSelected)))
	return append(lines, "", center(rollbackConfirmOptions(c.rb)))
}

// rollbackConfirmButtons gives the selected action strong contrast, like
// the sync modal.
func rollbackConfirmButtons(verb string, selected int) string {
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(magentaBright).Foreground(textOnAccent).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)
	actionBtn := inactive.Render(verb + " (y)")
	cancelBtn := inactive.Render("Cancel")
	if selected == 0 {
		actionBtn = active.Render(verb + " (y)")
	} else {
		cancelBtn = active.Render("Cancel")
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, actionBtn, strings.Repeat(" ", 4), cancelBtn)
}

// rollbackConfirmOptions renders the options piecewise, like the sync modal.
func rollbackConfirmOptions(rb *model.RollbackState) string {
	dim := lipgloss.NewStyle().Foreground(dimColor)
	on := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
	onOff := func(v bool) string {
		if v {
			return on.Render("On")
		}
		return dim.Render("Off")
	}
	return dim.Render("p: Prune ") + onOff(rb.Prune) + dim.Render(" • w: Watch ") + onOff(rb.Watch)
}

// rollbackPaneLayout computes the stacked split under the given banner.
func (m *Model) rollbackPaneLayout(header string) paneLayout {
	cols := m.state.Terminal.Cols
	gap := 0
	if cols > 100 {
		gap = 1
	}
	// banner + gap + command bar + list frame (body+2) + detail frame
	// (body+2) + status
	barLines := 0
	if bar := m.renderEnhancedCommandBar(); bar != "" {
		barLines = countLines(bar)
	}
	availableBody := m.state.Terminal.Rows - countLines(header) - gap - barLines - 1 - 4
	listEntries := 1
	if rb := m.state.Rollback; rb != nil && len(rb.Rows) > 0 {
		listEntries = min(len(rb.Rows), rollbackListMaxRows)
	}
	return paneLayout{
		paneBoxWidth:  max(0, cols-2),
		paneBodyWidth: max(1, cols-6),
		treeBoxWidth:  cols,
		treeBodyRows:  listEntries, // flush frame: one body row per entry
		paneBodyRows:  max(3, availableBody-listEntries),
	}
}

// rollbackListGeometry returns the list frame's outer width and body rows.
// The box follows the tree panel convention of rendering 2 cells narrower
// than its allotted width so rows stay flush with the status line.
func rollbackListGeometry(l paneLayout) (width, bodyRows int) {
	return l.treeBoxWidth - 2, l.treeBodyRows
}

// rollbackInitiator names who triggered a deployment; the viewing user
// reads as "you", like the events pane.
func rollbackInitiator(row model.RollbackRow, selfUser string) string {
	switch {
	case row.InitiatedBy != "" && row.InitiatedBy == selfUser:
		return "you"
	case row.InitiatedBy != "":
		return row.InitiatedBy
	case row.Automated:
		return "automated"
	}
	return ""
}

// commitSubject is the first line of a commit message, or "" while the
// metadata is still loading.
func commitSubject(row model.RollbackRow) string {
	if row.Message == nil {
		return ""
	}
	return strings.SplitN(*row.Message, "\n", 2)[0]
}

// renderRollbackList renders the deployment history list pane, windowed
// around the cursor.
func (m *Model) renderRollbackList(l paneLayout) string {
	rb := m.state.Rollback
	width, bodyRows := rollbackListGeometry(l)
	frame := paneFrame{Title: "Deployment history", Width: width, BodyRows: bodyRows, Flush: true}
	body := m.rollbackListBody(&frame, max(1, width-4))
	if rb != nil {
		frame.Title += " " + rb.AppName
	}
	return renderPaneFrame(frame, body)
}

func (m *Model) rollbackListBody(frame *paneFrame, bodyWidth int) []string {
	rb := m.state.Rollback
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	var body []string
	switch {
	case rb == nil || rb.Loading:
		body = append(body, dim.Render("Loading deployment history…"))
	case rb.Error != "":
		for _, part := range wrapAnsiToWidth(rb.Error, bodyWidth) {
			body = append(body, lipgloss.NewStyle().Foreground(currentPalette.Danger).Render(part))
		}
	case len(rb.Rows) == 0:
		body = append(body, dim.Render("No deployment history."))
	default:
		body = m.rollbackWindowRows(frame, bodyWidth)
	}
	return body
}

// rollbackWindowRows renders the rows in the window around the cursor and
// marks the frame when rows are hidden above or below.
func (m *Model) rollbackWindowRows(frame *paneFrame, bodyWidth int) []string {
	rb := m.state.Rollback
	start, end := rollbackVisibleWindow(rb.SelectedIdx, len(rb.Rows), frame.BodyRows)
	frame.MoreAbove, frame.MoreBelow = start > 0, end < len(rb.Rows)

	cols := m.rollbackColumnWidths(rb.Rows[start:end], bodyWidth)
	var body []string
	for i := start; i < end; i++ {
		body = append(body, m.rollbackHistoryRow(i, cols))
	}
	return body
}

const rollbackIDShaWidth, rollbackAgeWidth, rollbackByWidth, rollbackBadgeWidth = 14, 8, 3, 8

// rollbackColumns holds the history table's widths.
type rollbackColumns struct {
	bodyWidth    int
	subjectWidth int
	maxInitiator int
}

// rollbackColumnWidths sizes a left-packed table: the subject and initiator
// columns are sized to the widest visible value, so the metadata sits right
// next to the text it describes instead of drifting to the far edge of a wide
// terminal.
func (m *Model) rollbackColumnWidths(visible []model.RollbackRow, bodyWidth int) rollbackColumns {
	maxSubject, maxInitiator := 0, 0
	for _, row := range visible {
		maxSubject = max(maxSubject, lipgloss.Width(commitSubject(row)))
		maxInitiator = max(maxInitiator, lipgloss.Width(rollbackInitiator(row, m.currentUsername)))
	}
	fixed := rollbackIDShaWidth + rollbackAgeWidth + rollbackByWidth + rollbackBadgeWidth + 2
	subjectWidth := min(maxSubject, max(0, bodyWidth-fixed-maxInitiator))
	if subjectWidth < 8 {
		subjectWidth = 0 // a sliver of subject is just noise
	}
	return rollbackColumns{bodyWidth: bodyWidth, subjectWidth: subjectWidth, maxInitiator: maxInitiator}
}

// rollbackRowParts are the unstyled pieces of one history row.
type rollbackRowParts struct {
	left            string
	initiator       string
	initiatorPadded string
	badge           string
}

func (m *Model) rollbackHistoryRow(i int, cols rollbackColumns) string {
	rb := m.state.Rollback
	row := rb.Rows[i]
	initiator := rollbackInitiator(row, m.currentUsername)
	p := rollbackRowParts{
		left:            m.rollbackRowLeft(row, initiator, cols.subjectWidth),
		initiator:       initiator,
		initiatorPadded: fmt.Sprintf("%-*s", cols.maxInitiator, initiator),
	}
	if i == 0 {
		p.badge = "  current"
	}
	if i == rb.SelectedIdx {
		return rollbackSelectedRow(p, cols)
	}
	return rollbackUnselectedRow(p, i)
}

func (m *Model) rollbackRowLeft(row model.RollbackRow, initiator string, subjectWidth int) string {
	age := ""
	if row.DeployedAt != nil {
		age = humantime.Ago(*row.DeployedAt, m.now())
	}
	by := "by "
	if initiator == "" {
		by = "   "
	}
	subject := ""
	if subjectWidth > 0 {
		subject = truncateWithEllipsis(commitSubject(row), subjectWidth)
	}
	return fmt.Sprintf("#%-3d %-8s %-*s  %-*s %s",
		row.ID, shortRevision(row.Revision), subjectWidth, subject, rollbackAgeWidth, age, by)
}

func rollbackSelectedRow(p rollbackRowParts, cols rollbackColumns) string {
	pad := strings.Repeat(" ", max(0, cols.bodyWidth-lipgloss.Width(p.left)-cols.maxInitiator-lipgloss.Width(p.badge)))
	return selectedStyle.Render(p.left) + selectedStyle.Bold(p.initiator == "you").Render(p.initiatorPadded) + selectedStyle.Render(p.badge+pad)
}

func rollbackUnselectedRow(p rollbackRowParts, i int) string {
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	text := lipgloss.NewStyle().Foreground(currentPalette.Text)
	style := dim
	if i == 0 {
		style = text
	}
	// "you" stays bright even on dim rows, like the events pane
	initiatorStyle := style
	if p.initiator == "you" {
		initiatorStyle = text.Bold(true)
	}
	return style.Render(p.left) + initiatorStyle.Render(p.initiatorPadded) +
		lipgloss.NewStyle().Foreground(currentPalette.Success).Render(p.badge)
}

// renderRollbackDetail renders the right pane: details for the row under the
// cursor, or the confirmation when one is pending.
func (m *Model) renderRollbackDetail(l paneLayout) string {
	rb := m.state.Rollback
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)

	frame := paneFrame{Width: l.paneBoxWidth, BodyRows: l.paneBodyRows}
	var body []string
	switch {
	case rb == nil || rb.Loading || rb.Error != "" || len(rb.Rows) == 0:
		frame.Title = "Deployment"
	default:
		body = m.rollbackSelectedDetail(&frame, l.paneBodyWidth)
	}
	if len(body) == 0 {
		body = append(body, dim.Render("Nothing to show."))
	}
	if rb != nil {
		body = rollbackScrollDetail(rb, &frame, body)
	}
	return renderPaneFrame(frame, body)
}

func (m *Model) rollbackSelectedDetail(frame *paneFrame, width int) []string {
	rb := m.state.Rollback
	row := rb.SelectedRow()
	frame.Title = fmt.Sprintf("#%d %s", row.ID, shortRevision(row.Revision))
	if row.DeployedAt != nil {
		frame.Status = "deployed " + humantime.Ago(*row.DeployedAt, m.now())
	}
	var body []string
	if rb.Notice != "" {
		warn := lipgloss.NewStyle().Foreground(currentPalette.Warning)
		for _, part := range wrapAnsiToWidth(rb.Notice, max(1, width)) {
			body = append(body, warn.Render(part))
		}
		body = append(body, "")
	}
	return append(body, m.renderRollbackDetailBody(width)...)
}

// rollbackScrollDetail clamps the stored detail offset to the body and
// returns the rows that fit in the frame.
func rollbackScrollDetail(rb *model.RollbackState, frame *paneFrame, body []string) []string {
	capacity := max(0, frame.BodyRows-1)
	rb.DetailOffset = min(max(0, rb.DetailOffset), max(0, len(body)-capacity))
	frame.MoreAbove = rb.DetailOffset > 0
	frame.MoreBelow = rb.DetailOffset+capacity < len(body)
	return body[rb.DetailOffset:min(rb.DetailOffset+capacity, len(body))]
}

// renderRollbackDetailBody formats the selected deployment as DEPLOYMENT /
// COMMIT / SOURCE label-value sections.
func (m *Model) renderRollbackDetailBody(width int) []string {
	rb := m.state.Rollback
	row := rb.SelectedRow()
	w := &rollbackDetailWriter{
		width:  width,
		now:    m.now(),
		user:   m.currentUsername,
		dim:    lipgloss.NewStyle().Foreground(currentPalette.Dim),
		text:   lipgloss.NewStyle().Foreground(currentPalette.Text),
		danger: lipgloss.NewStyle().Foreground(currentPalette.Danger),
	}
	w.deployment(rb)
	w.lines = append(w.lines, "")
	w.commit(row)
	w.source(row)
	return w.lines
}

const rollbackLabelWidth = 15

// rollbackDetailWriter collects the detail body's label-value lines.
type rollbackDetailWriter struct {
	width  int
	now    time.Time
	user   string
	dim    lipgloss.Style
	text   lipgloss.Style
	danger lipgloss.Style
	lines  []string
}

func (w *rollbackDetailWriter) deployment(rb *model.RollbackState) {
	row := rb.SelectedRow()
	w.lines = append(w.lines, w.dim.Render("DEPLOYMENT"))
	if row.DeployedAt != nil {
		w.field("Deployed", fmt.Sprintf("%s · %s", humantime.Ago(*row.DeployedAt, w.now), row.DeployedAt.Format("2006-01-02 15:04")), w.text)
	}
	if row.DeployStartedAt != nil && row.DeployedAt != nil {
		w.field("Time to deploy", humantime.Duration(row.DeployedAt.Sub(*row.DeployStartedAt)), w.text)
	}
	w.initiator(row)
	if activeFor := rollbackActiveFor(rb, w.now); activeFor != "" {
		w.field("Active for", activeFor, w.text)
	}
}

func (w *rollbackDetailWriter) field(name, value string, style lipgloss.Style) {
	for i, part := range wrapAnsiToWidth(value, max(1, w.width-rollbackLabelWidth)) {
		if i == 0 {
			w.lines = append(w.lines, w.dim.Render(fmt.Sprintf("%-*s", rollbackLabelWidth, name))+style.Render(part))
		} else {
			w.lines = append(w.lines, strings.Repeat(" ", rollbackLabelWidth)+style.Render(part))
		}
	}
}

func (w *rollbackDetailWriter) initiator(row *model.RollbackRow) {
	switch {
	case row.InitiatedBy != "" && row.InitiatedBy == w.user:
		w.field("Initiated by", "you", w.text.Bold(true))
	case row.InitiatedBy != "":
		w.field("Initiated by", row.InitiatedBy, w.text)
	case row.Automated:
		w.field("Initiated by", "automated sync policy", w.text)
	}
}

func (w *rollbackDetailWriter) commit(row *model.RollbackRow) {
	sha := shortRevision(row.Revision)
	w.lines = append(w.lines, w.dim.Render("COMMIT         ")+lipgloss.NewStyle().Foreground(currentPalette.ShaColor(sha)).Render(row.Revision))
	switch {
	case row.MetaError != nil:
		w.field("Metadata", *row.MetaError, w.danger)
	case row.Author == nil:
		w.lines = append(w.lines, w.dim.Render("Loading commit metadata…"))
	default:
		w.commitMeta(row)
	}
}

func (w *rollbackDetailWriter) commitMeta(row *model.RollbackRow) {
	w.field("Author", *row.Author, w.text)
	if row.Date != nil {
		w.field("Date", fmt.Sprintf("%s · %s", humantime.Ago(*row.Date, w.now), row.Date.Format("2006-01-02 15:04")), w.text)
	}
	if row.Message != nil {
		w.lines = append(w.lines, "")
		w.lines = append(w.lines, wrapMessageLines(*row.Message, w.width, w.text)...)
	}
}

func (w *rollbackDetailWriter) source(row *model.RollbackRow) {
	if row.Source == nil {
		return
	}
	w.lines = append(w.lines, "", w.dim.Render("SOURCE"))
	w.field("Repo", row.Source.RepoURL, w.text)
	w.field("Path", row.Source.Path, w.text)
	w.field("Target rev", row.Source.TargetRevision, w.text)
}

// wrapMessageLines renders a possibly multi-line commit message as one body
// row per terminal line — a row with an embedded newline breaks the pane
// frame's height math.
func wrapMessageLines(message string, width int, style lipgloss.Style) []string {
	var out []string
	for _, raw := range strings.Split(message, "\n") {
		if raw == "" {
			out = append(out, "")
			continue
		}
		for _, part := range wrapAnsiToWidth(raw, max(1, width)) {
			out = append(out, style.Render(part))
		}
	}
	return out
}

// rollbackActiveFor is how long the selected deployment was (or has been)
// the live one: until the next-newer deployment, or until now for the newest.
func rollbackActiveFor(rb *model.RollbackState, now time.Time) string {
	row := rb.SelectedRow()
	if row.DeployedAt == nil {
		return ""
	}
	if rb.SelectedIdx == 0 {
		return humantime.Duration(now.Sub(*row.DeployedAt)) + " — still active"
	}
	newer := rb.Rows[rb.SelectedIdx-1]
	if newer.DeployedAt == nil {
		return ""
	}
	return humantime.Duration(newer.DeployedAt.Sub(*row.DeployedAt))
}
