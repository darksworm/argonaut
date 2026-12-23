package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

const syncPolicyWideFrom = 9

// renderListView - custom list/table rendering with fixed inner width
func (m *Model) renderListView(availableRows int) string {
	table := m.renderListTable(m.getVisibleItems(), availableRows)
	if table == "" {
		return m.renderEmptyListBox(availableRows)
	}

	// Non-empty content: let height auto-size to content to avoid tmux line-wrapping issues
	return contentBorderStyle.Render(normalizeLinesToWidth(table, m.contentInnerWidth()))
}

func (m *Model) renderEmptyListBox(availableRows int) string {
	boxWidth := max(0, m.state.Terminal.Cols-2)
	return contentBorderStyle.Width(boxWidth).Height(availableRows + 1).AlignVertical(lipgloss.Center).Render("")
}

func (m *Model) renderListTable(items []interface{}, availableRows int) string {
	if len(items) == 0 {
		return ""
	}
	window := m.listWindowOver(len(items), listWindowHeight(availableRows))
	var rows []string
	switch m.state.Navigation.View {
	case model.ViewApps:
		rows = m.renderAppRows(items, window)
	case model.ViewClusters, model.ViewNamespaces, model.ViewProjects, model.ViewApplicationSets, model.ViewContexts:
		rows = m.renderSimpleRows(items, window)
	default:
		return ""
	}
	return joinListTable(m.renderListHeader(), rows, window.height)
}

type listWindow struct {
	start, end, cursor, height int
}

func listWindowHeight(availableRows int) int {
	const minTableHeight, headerHeight = 3, 1
	tableHeight := max(minTableHeight, availableRows-headerHeight)
	return tableHeight - headerHeight
}

func (m *Model) listWindowOver(total, height int) listWindow {
	lastPageStart := max(0, total-height)
	start := min(max(0, m.listNav.ScrollOffset()), lastPageStart)
	return listWindow{
		start:  start,
		end:    min(total, start+height),
		cursor: min(max(0, m.state.Navigation.SelectedIdx), total-1),
		height: height,
	}
}

func (m *Model) renderAppRows(items []interface{}, window listWindow) []string {
	var rows []string
	for i := window.start; i < window.end; i++ {
		rows = append(rows, m.renderAppRow(items[i].(model.App), i == window.cursor))
	}
	return rows
}

func (m *Model) renderSimpleRows(items []interface{}, window listWindow) []string {
	var rows []string
	for i := window.start; i < window.end; i++ {
		rows = append(rows, m.renderSimpleRow(fmt.Sprintf("%v", items[i]), i == window.cursor))
	}
	return rows
}

func joinListTable(header string, rows []string, height int) string {
	blankRows := strings.Repeat("\n", height-len(rows))
	return header + "\n" + strings.Join(rows, "\n") + blankRows
}

// renderListHeader - matches ListView header row with responsive widths
func (m *Model) renderListHeader() string {
	contentWidth := m.contentInnerWidth()
	if m.state.Navigation.View == model.ViewApps {
		return m.renderAppListHeader(appListWidthsFor(contentWidth))
	}
	return fitListLine(headerStyle.Render("NAME"), contentWidth)
}

func (m *Model) renderAppListHeader(widths appListWidths) string {
	sort := m.state.UI.Sort
	name := appListSortMarker(sort, model.SortFieldName) + "NAME"
	sync := appListHeaderText{appListSortMarker(sort, model.SortFieldSync), "SYNC", 5}
	health := appListHeaderText{appListSortMarker(sort, model.SortFieldHealth), "HEALTH", 7}
	syncPolicy := appListHeaderText{"", "AUTO-SYNC", syncPolicyWideFrom}

	cells := []string{
		padRight(clipAnsiToWidth(headerStyle.Render(name), widths.name), widths.name),
		// Align headers with content: status cells use padLeft (right-aligned)
		rightAlignListCell(headerStyle.Render(sync.forWidth(widths.sync)), widths.sync),
		rightAlignListCell(headerStyle.Render(health.forWidth(widths.health)), widths.health),
		rightAlignListCell(headerStyle.Render(syncPolicy.forWidth(widths.syncPolicy)), widths.syncPolicy),
	}
	// Use same width calculation as rows to ensure perfect alignment
	return fitListLine(strings.Join(cells, " "), widths.fullRow())
}

type appListWidths struct {
	name, sync, health, syncPolicy int
}

func appListWidthsFor(contentWidth int) appListWidths {
	name, sync, health, syncPolicy := calculateColumnWidths(contentWidth)
	return appListWidths{name: name, sync: sync, health: health, syncPolicy: syncPolicy}
}

func (w appListWidths) fullRow() int {
	const columnSeparators = 3
	return w.name + w.sync + w.health + w.syncPolicy + columnSeparators
}

func appListSortMarker(sort model.SortConfig, field model.SortField) string {
	if sort.Field != field {
		return ""
	}
	return sort.Direction.Indicator()
}

type appListHeaderText struct {
	sortMarker, label string
	wideFrom          int
}

func (h appListHeaderText) forWidth(width int) string {
	firstLetter := h.label[:1]
	switch {
	case width >= h.wideFrom:
		return h.sortMarker + h.label
	case h.sortMarker != "":
		return h.sortMarker + firstLetter
	}
	return firstLetter + " "
}

func rightAlignListCell(text string, width int) string {
	return padLeft(clipAnsiToWidth(text, width), width)
}

func fitListLine(line string, width int) string {
	if lipgloss.Width(line) < width {
		return padRight(line, width)
	}
	return clipAnsiToWidth(line, width)
}

// renderAppRow - matches ListView app row rendering
func (m *Model) renderAppRow(app model.App, isCursor bool) string {
	// While a desaturating modal is up, suppress the cursor-only highlight
	// so unrelated rows don't appear bright behind the popup. Truly
	// selected rows still keep their bg so the user can see what's
	// being acted on.
	desaturating := m.willDesaturateBase()
	highlight := appRowHighlight{
		cursor:   isCursor && !desaturating,
		selected: m.state.Selections.HasSelectedApp(app.CheckKey()),
		// Check if this app should flash (refresh feedback). Suppress
		// flash highlight while a desaturating modal is up — a transient
		// success-color flash on an unrelated row reads as "this random
		// app is highlighted" against the dimmed base.
		flashing: m.state.UI.RefreshFlashApps[app.Name] && !desaturating,
	}

	// Prepare texts and widths using same responsive logic as header
	widths := appListWidthsFor(m.contentInnerWidth())
	cells := m.renderAppRowCells(app, widths, highlight)
	row := highlight.render(fitListLine(strings.Join(cells, " "), widths.fullRow()))
	// After styling, clip again defensively (some terminals render bold differently)
	return clipAnsiToWidth(row, widths.fullRow())
}

type appRowHighlight struct {
	cursor, selected, flashing bool
}

func (h appRowHighlight) render(row string) string {
	switch {
	case h.flashing:
		return refreshFlashStyle.Render(row)
	case h.cursor && h.selected:
		return cursorOnSelectedStyle.Render(row)
	case h.active():
		return selectedStyle.Render(row)
	}
	return row
}

func (h appRowHighlight) active() bool {
	return h.cursor || h.selected
}

func (m *Model) renderAppRowCells(app model.App, widths appListWidths, highlight appRowHighlight) []string {
	cells := []string{padRight(truncateWithEllipsis(app.Name, widths.name), widths.name)}
	for _, cell := range m.appStatusCells(app, widths) {
		text := cell.text
		// Active row: avoid inner color styles so background highlight spans the whole row
		if !highlight.active() {
			text = cell.color.Render(text)
		}
		cells = append(cells, rightAlignListCell(text, cell.width))
	}
	return cells
}

type appStatusCell struct {
	text  string
	color lipgloss.Style
	width int
}

func (m *Model) appStatusCells(app model.App, widths appListWidths) []appStatusCell {
	syncText, syncStyle := m.appSyncCell(app)
	healthText := m.getHealthIcon(app.Health) + " " + app.Health
	syncPolicyText := syncPolicyColumnText(app.AutoSyncEnabled, widths.syncPolicy >= syncPolicyWideFrom)
	return []appStatusCell{
		{syncText, syncStyle, widths.sync},
		{healthText, m.getColorForStatus(app.Health), widths.health},
		{syncPolicyText, syncPolicyColumnStyle(app.AutoSyncEnabled), widths.syncPolicy},
	}
}

func (m *Model) appSyncCell(app model.App) (string, lipgloss.Style) {
	if app.SyncOp != nil && app.SyncOp.AwaitingPruneConfirmation {
		return treeview.PruneWaitGlyph + " Waiting", lipgloss.NewStyle().Foreground(yellowBright)
	}
	return m.getSyncIcon(app.Sync) + " " + app.Sync, m.getColorForStatus(app.Sync)
}

// renderSimpleRow - matches ListView non-app row rendering
func (m *Model) renderSimpleRow(label string, isCursor bool) string {
	// Check if selected based on view (matches ListView isChecked logic)
	isSelected := false
	switch m.state.Navigation.View {
	case model.ViewClusters:
		isSelected = m.state.Selections.HasCluster(label)
	case model.ViewNamespaces:
		isSelected = m.state.Selections.HasNamespace(label)
	case model.ViewProjects:
		isSelected = m.state.Selections.HasProject(label)
	}

	if m.willDesaturateBase() {
		isCursor = false
	}
	active := isCursor || isSelected

	// Calculate available width for simple rows (full content width minus padding)
	contentWidth := m.contentInnerWidth()

	// Truncate and pad label to full width
	truncatedLabel := truncateWithEllipsis(label, contentWidth)
	row := padRight(truncatedLabel, contentWidth)

	// Apply selection highlight if active
	if active {
		return selectedStyle.Render(row)
	}
	return row
}
