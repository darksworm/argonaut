package main

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/humantime"
	"github.com/darksworm/argonaut/pkg/model"
)

const (
	pruneDialogSidePadding = 3
	pruneDialogFrameRows   = 4
	pruneNameColumn        = 20
	pruneMaxKindColumn     = 16
	pruneMinListRows       = 3
	pruneMarkWidth         = 2
	pruneDetailsMinCols    = 72
	pruneNamespaceNote     = "deletes all inside it"
)

type pruneDialogShape struct {
	width   int
	rows    int
	details bool
	blanks  bool
}

func (s pruneDialogShape) inner() int {
	return max(1, s.width-2-2*pruneDialogSidePadding)
}

func (s pruneDialogShape) verticalPadding() int {
	if s.blanks {
		return 1
	}
	return 0
}

func (s pruneDialogShape) blank() []string {
	if s.blanks {
		return []string{""}
	}
	return nil
}

func (m *Model) pruneDialogShapes() []pruneDialogShape {
	cols, rows := m.state.Terminal.Cols, m.state.Terminal.Rows-pruneDialogFrameRows
	width := min(min(max(36, cols*2/3), 72), cols-6)
	shapes := []pruneDialogShape{
		{width: width, rows: rows - 2, blanks: true},
		{width: width, rows: rows},
	}
	if cols < pruneDetailsMinCols {
		return shapes
	}
	return append([]pruneDialogShape{{width: width, rows: rows - 2, blanks: true, details: true}}, shapes...)
}

type pruneListLine struct {
	text string
	item int
}

type pruneDialogLayout struct {
	shape  pruneDialogShape
	top    []string
	list   []pruneListLine
	bottom []string
}

func (l pruneDialogLayout) listRoom() int {
	return l.shape.rows - len(l.top) - len(l.bottom)
}

func (l pruneDialogLayout) fits() bool {
	return l.listRoom() >= min(len(l.list), pruneMinListRows)
}

func (l pruneDialogLayout) shownListLines() int {
	if len(l.list) <= l.listRoom() {
		return len(l.list)
	}
	return min(len(l.list), max(1, l.listRoom()-1))
}

func (l pruneDialogLayout) startsItem(line int) bool {
	return line == 0 || line == len(l.list) || l.list[line].item != l.list[line-1].item
}

func (l pruneDialogLayout) maxScroll() int {
	lastPage := len(l.list) - l.shownListLines()
	for line := lastPage; line < len(l.list); line++ {
		if l.startsItem(line) {
			return line
		}
	}
	return lastPage
}

func (l pruneDialogLayout) scrollDown(from int) int {
	next := from + 1
	for next < len(l.list) && !l.startsItem(next) {
		next++
	}
	if next-from > l.shownListLines() {
		next = from + 1
	}
	return min(next, l.maxScroll())
}

func (l pruneDialogLayout) scrollUp(from int) int {
	from = min(from, l.maxScroll())
	previous := max(0, from-1)
	for !l.startsItem(previous) {
		previous--
	}
	if from-previous > l.shownListLines() {
		return from - 1
	}
	return previous
}

func (l pruneDialogLayout) pageEnd(start int) int {
	fullPage := min(start+l.shownListLines(), len(l.list))
	for end := fullPage; end > start; end-- {
		if l.startsItem(end) {
			return end
		}
	}
	return fullPage
}

func (l pruneDialogLayout) visibleList(scroll int) []string {
	start := min(scroll, l.maxScroll())
	end := l.pageEnd(start)
	lines := make([]string, 0, len(l.list))
	for _, line := range l.list[start:end] {
		lines = append(lines, line.text)
	}
	if len(lines) == len(l.list) {
		return lines
	}
	lines = append(lines, statusStyle.Render(l.scrollHint(start, end)))
	return append(lines, make([]string, max(0, l.listRoom()-len(lines)))...)
}

func (l pruneDialogLayout) scrollHint(start, end int) string {
	above, below := 0, 0
	if start > 0 {
		above = l.list[start-1].item + 1
	}
	if end < len(l.list) {
		below = l.list[len(l.list)-1].item + 1 - l.list[end].item
	}
	return pruneScrollHint(above, below)
}

func pruneScrollHint(above, below int) string {
	switch {
	case above == 0:
		return fmt.Sprintf("▼ %d more · j/k scroll", below)
	case below == 0:
		return fmt.Sprintf("▲ %d more · j/k scroll", above)
	default:
		return fmt.Sprintf("▲ %d ▼ %d · j/k scroll", above, below)
	}
}

func (m *Model) renderPruneConfirmModal() string {
	st := m.state.Modals.PruneConfirm
	if st == nil {
		return ""
	}
	layout := m.pruneDialogLayout(st)
	lines := slices.Concat(layout.top, layout.visibleList(st.Scroll), layout.bottom)
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(layout.shape.verticalPadding(), pruneDialogSidePadding).
		Width(layout.shape.width)
	return lipgloss.NewStyle().Padding(1, 1).Render(wrapper.Render(strings.Join(lines, "\n")))
}

func (m *Model) wholePruneDialogIsVisible(st *model.PruneConfirmState) bool {
	width, height := lipgloss.Size(m.renderPruneConfirmModal())
	return m.pruneDialogLayout(st).fits() && width <= m.state.Terminal.Cols && height <= m.state.Terminal.Rows
}

func (m *Model) pruneDialogLayout(st *model.PruneConfirmState) pruneDialogLayout {
	var layout pruneDialogLayout
	for _, shape := range m.pruneDialogShapes() {
		layout = m.pruneDialogInShape(*st, shape)
		if layout.fits() {
			return layout
		}
	}
	shortened := *st
	shortened.Failure.Reason = cutToFit(st.Failure.Reason, func(reason string) bool {
		shortened.Failure.Reason = reason
		return m.pruneDialogInShape(shortened, layout.shape).fits()
	})
	return m.pruneDialogInShape(shortened, layout.shape)
}

func (m *Model) pruneDialogInShape(st model.PruneConfirmState, shape pruneDialogShape) pruneDialogLayout {
	bright := lipgloss.NewStyle().Foreground(whiteBright).Bold(true)
	title := pruneParagraph("Confirm prune in "+qualifiedAppName(st.Target)+"?", shape, bright)
	layout := pruneDialogLayout{shape: shape, top: append(title, shape.blank()...)}
	switch st.Step {
	case model.PruneDialogLoading:
		layout.top = append(layout.top, m.pruneSpinnerLines("Loading what Argo CD marks for deletion…", shape)...)
		layout.bottom = append(shape.blank(), statusStyle.Render("esc cancel"))
	case model.PruneDialogStopped:
		layout.top = append(layout.top, pruneFailureLines(st.Failure, shape)...)
		layout.bottom = append(shape.blank(), pruneButtonRow(shape, pruneButton("Close", true))...)
	default:
		layout.top = slices.Concat(title, pruneParagraph(m.pruneOrigin(st.Review, shape), shape, statusStyle), shape.blank(), pruneListHeading(st.Review, shape))
		layout.list = pruneListLines(st.Review, shape)
		layout.bottom = m.pruneReviewFoot(st, shape)
	}
	return layout
}

func pruneParagraph(text string, shape pruneDialogShape, style lipgloss.Style) []string {
	lines := strings.Split(lipgloss.Wrap(text, shape.inner(), ""), "\n")
	for i, line := range lines {
		lines[i] = style.Render(strings.TrimRight(line, " "))
	}
	return lines
}

func (m *Model) pruneSpinnerLines(text string, shape pruneDialogShape) []string {
	return pruneParagraph(m.spinner.View()+" "+text, shape, statusStyle)
}

func pruneFailureLines(failure model.PruneFailure, shape pruneDialogShape) []string {
	var lines []string
	for _, text := range []string{failure.Reason, failure.Advice} {
		if text != "" {
			lines = append(lines, pruneParagraph(text, shape, lipgloss.NewStyle().Foreground(outOfSyncColor))...)
		}
	}
	return lines
}

func (m *Model) pruneOrigin(review model.PruneReview, shape pruneDialogShape) string {
	host := "—"
	if m.state.Server != nil {
		host = hostFromURL(m.state.Server.BaseURL)
	}
	if !shape.details {
		return "on " + host
	}
	return fmt.Sprintf("on %s · sync started %s%s", host, humantime.AgoLong(review.SyncStartedAt, m.now()), m.pruneInitiator(review))
}

func (m *Model) pruneInitiator(review model.PruneReview) string {
	switch {
	case review.InitiatedBy != "" && review.InitiatedBy == m.currentUsername:
		return " by you"
	case review.InitiatedBy != "":
		return " by " + review.InitiatedBy
	case review.Automated:
		return " by auto-sync"
	}
	return ""
}

func pruneListHeading(review model.PruneReview, shape pruneDialogShape) []string {
	bright := lipgloss.NewStyle().Foreground(whiteBright)
	count := len(review.Resources)
	switch {
	case count == 0 && strings.TrimSpace(review.Message) == "":
		return pruneParagraph("Argonaut cannot list what this sync will delete.", shape, bright)
	case count == 0:
		return append(pruneParagraph("Argonaut cannot list what this sync will delete.", shape, bright), pruneParagraph("Its message:", shape, bright)...)
	case !shape.details:
		return pruneParagraph(fmt.Sprintf("Marked for deletion: %d", count), shape, bright)
	case count == 1:
		return pruneParagraph("Argo CD marks 1 resource for deletion:", shape, bright)
	}
	return pruneParagraph(fmt.Sprintf("Argo CD marks %d resources for deletion:", count), shape, bright)
}

func pruneListLines(review model.PruneReview, shape pruneDialogShape) []pruneListLine {
	var lines []pruneListLine
	if len(review.Resources) == 0 {
		message := strings.Join(strings.Fields(review.Message), " ")
		for i, line := range pruneParagraph(message, shape, statusStyle) {
			lines = append(lines, pruneListLine{text: line, item: i})
		}
		return lines
	}
	kindColumn := pruneKindColumn(review.Resources, shape)
	for i, row := range pruneRows(review.Resources) {
		for _, text := range pruneRowLines(row, kindColumn, shape) {
			lines = append(lines, pruneListLine{text: text, item: i})
		}
	}
	return lines
}

func pruneKindColumn(resources []model.PrunedResource, shape pruneDialogShape) int {
	longest := 0
	for _, resource := range resources {
		longest = max(longest, len(resource.Kind))
	}
	if !shape.details || longest > pruneMaxKindColumn {
		return 0
	}
	return longest + 1
}

type pruneRow struct {
	resource model.PrunedResource
	name     string
}

func pruneRows(resources []model.PrunedResource) []pruneRow {
	sameLook := map[model.PrunedResource]int{}
	for _, resource := range resources {
		sameLook[withoutGroup(resource)]++
	}
	rows := make([]pruneRow, len(resources))
	for i, resource := range resources {
		rows[i] = pruneRow{resource: resource, name: namespacedName(resource)}
		if resource.Group != "" && sameLook[withoutGroup(resource)] > 1 {
			rows[i].name += " (" + resource.Group + ")"
		}
	}
	return rows
}

func withoutGroup(resource model.PrunedResource) model.PrunedResource {
	return model.PrunedResource{Kind: resource.Kind, Namespace: resource.Namespace, Name: resource.Name}
}

func namespacedName(resource model.PrunedResource) string {
	if resource.Namespace == "" {
		return resource.Name
	}
	return resource.Namespace + "/" + resource.Name
}

func pruneRowLines(row pruneRow, kindColumn int, shape pruneDialogShape) []string {
	resource, name := row.resource, row.name
	room := max(1, shape.inner()-pruneMarkWidth)
	texts := wrapAnsiToWidth(fmt.Sprintf("%-*s %s", kindColumn, resource.Kind, name), room)
	if resource.IsNamespace() {
		withNote := fmt.Sprintf("%-*s %-*s%s", kindColumn, resource.Kind, pruneNameColumn, name+" ", pruneNamespaceNote)
		if shape.details && lipgloss.Width(withNote) <= room {
			texts = []string{withNote}
		} else {
			texts = append(texts, wrapAnsiToWidth(pruneNamespaceNote, room)...)
		}
	}
	bright := lipgloss.NewStyle().Foreground(whiteBright)
	for i, text := range texts {
		texts[i] = strings.Repeat(" ", pruneMarkWidth) + bright.Render(text)
	}
	if resource.AskedForConfirmation {
		texts[0] = lipgloss.NewStyle().Foreground(yellowBright).Render("!") + texts[0][1:]
	}
	return texts
}

func (m *Model) pruneReviewFoot(st model.PruneConfirmState, shape pruneDialogShape) []string {
	if st.Step == model.PruneDialogConfirming {
		return append(shape.blank(), m.pruneSpinnerLines("Confirming prune…", shape)...)
	}
	var lines []string
	if shape.details && pruneAsksForConfirmation(st.Review) {
		lines = pruneParagraph("! asked for this confirmation", shape, statusStyle)
	}
	lines = slices.Concat(lines, shape.blank(), pruneReviewButtons(st, shape))
	switch {
	case st.Failure != model.PruneFailure{}:
		return slices.Concat(lines, shape.blank(), pruneFailureLines(st.Failure, shape))
	case shape.details:
		return slices.Concat(lines, shape.blank(), pruneParagraph("←/→ choose · enter select · esc cancel", shape, statusStyle))
	}
	return lines
}

func pruneAsksForConfirmation(review model.PruneReview) bool {
	for _, resource := range review.Resources {
		if resource.AskedForConfirmation {
			return true
		}
	}
	return false
}

func pruneReviewButtons(st model.PruneConfirmState, shape pruneDialogShape) []string {
	confirm := "Confirm prune"
	if count := len(st.Review.Resources); count > 0 {
		confirm = fmt.Sprintf("Delete %d", count)
	}
	return pruneButtonRow(shape, pruneButton(confirm, st.DeleteFocused), pruneButton("Cancel", !st.DeleteFocused))
}

func pruneButton(label string, focused bool) string {
	styles := newConfirmButtonStyles(outOfSyncColor)
	if !focused {
		return " " + styles.inactive.Padding(0, 1).Render(label) + " "
	}
	edge := lipgloss.NewStyle().Foreground(outOfSyncColor)
	return edge.Render("▐") + styles.active.Padding(0, 1).Render(label) + edge.Render("▌")
}

func pruneButtonRow(shape pruneDialogShape, buttons ...string) []string {
	center := lipgloss.NewStyle().Width(shape.inner()).Align(lipgloss.Center)
	for _, gap := range []string{"    ", " "} {
		if row := strings.Join(buttons, gap); lipgloss.Width(row) <= shape.inner() {
			return []string{center.Render(row)}
		}
	}
	rows := make([]string, len(buttons))
	for i, button := range buttons {
		rows[i] = center.Render(button)
	}
	return rows
}
