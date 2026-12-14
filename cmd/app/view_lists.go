package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// renderListView - custom list/table rendering with fixed inner width
func (m *Model) renderListView(availableRows int) string {
	visibleItems := m.getVisibleItems()

	contentWidth := max(0, m.contentInnerWidth())
	// Leave room for the table header row inside the bordered area
	tableHeight := max(3, availableRows-1)

	// Prepare data and update the appropriate table directly
	var tableView string

	// Handle empty state - let it flow through normal rendering but with empty tableView
	if len(visibleItems) == 0 {
		tableView = "" // Empty table view will render clean empty space
	} else {

		switch m.state.Navigation.View {
		case model.ViewApps:
			// Custom-render apps list to restore full-row selection highlight and per-cell colors
			// Use edge-based scrolling with ListNavigator
			total := len(visibleItems)
			visibleRows := max(0, tableHeight-1) // leave 1 line for header
			if visibleRows <= 0 {
				visibleRows = 0
			}
			cursor := m.state.Navigation.SelectedIdx
			if cursor < 0 {
				cursor = 0
			}
			if cursor >= total {
				cursor = max(0, total-1)
			}

			// Use the list navigator's scroll offset
			start := m.listNav.ScrollOffset()
			// Clamp start to valid range
			if start < 0 {
				start = 0
			}
			if start > max(0, total-visibleRows) {
				start = max(0, total-visibleRows)
			}
			end := min(total, start+visibleRows)

			// Build header + rows
			var b strings.Builder
			b.WriteString(m.renderListHeader())
			b.WriteString("\n")
			for i := start; i < end; i++ {
				app := visibleItems[i].(model.App)
				isCursor := (i == cursor)
				b.WriteString(m.renderAppRow(app, isCursor))
				if i < end-1 {
					b.WriteString("\n")
				}
			}
			// Pad remaining lines to maintain fixed height inside border
			for pad := end - start; pad < visibleRows; pad++ {
				b.WriteString("\n")
			}
			tableView = b.String()

		case model.ViewClusters, model.ViewNamespaces, model.ViewProjects, model.ViewApplicationSets, model.ViewContexts:
			// Custom-render single-column lists with full-row highlight
			total := len(visibleItems)
			visibleRows := max(0, tableHeight-1)
			cursor := m.state.Navigation.SelectedIdx
			if cursor < 0 {
				cursor = 0
			}
			if cursor >= total {
				cursor = max(0, total-1)
			}

			// Use the list navigator's scroll offset
			start := m.listNav.ScrollOffset()
			// Clamp start to valid range
			if start < 0 {
				start = 0
			}
			if start > max(0, total-visibleRows) {
				start = max(0, total-visibleRows)
			}
			end := min(total, start+visibleRows)

			var b strings.Builder
			b.WriteString(m.renderListHeader())
			b.WriteString("\n")
			for i := start; i < end; i++ {
				label := fmt.Sprintf("%v", visibleItems[i])
				isCursor := (i == cursor)
				b.WriteString(m.renderSimpleRow(label, isCursor))
				if i < end-1 {
					b.WriteString("\n")
				}
			}
			for pad := end - start; pad < visibleRows; pad++ {
				b.WriteString("\n")
			}
			tableView = b.String()
		}
	}

	// Render the table/content ensuring each line fits the content width
	var content strings.Builder
	content.WriteString(normalizeLinesToWidth(tableView, contentWidth))

	// Apply border style with proper width. For empty content, set fixed height to fill space
	if tableView == "" {
		// Empty state: use fixed height to fill available space like other views
		// Adjust width to properly fill horizontal space
		adjustedWidth := max(0, m.state.Terminal.Cols-2) // Expand width to fill space
		return contentBorderStyle.Width(adjustedWidth).Height(availableRows + 1).AlignVertical(lipgloss.Center).Render(content.String())
	}

	// Non-empty content: let height auto-size to content to avoid tmux line-wrapping issues
	return contentBorderStyle.Render(content.String())
}

// renderListHeader - matches ListView header row with responsive widths
func (m *Model) renderListHeader() string {
	if m.state.Navigation.View == model.ViewApps {
		// Responsive widths matching row rendering
		contentWidth := m.contentInnerWidth()
		nameWidth, syncWidth, syncStatusWidth, healthWidth, syncPolicyWidth := calculateColumnWidths(contentWidth)

		// Get sort indicator for the active column
		sortIndicator := m.state.UI.Sort.Direction.Indicator()

		// Build header text with sort indicator on active column
		var nameText, syncText, healthText string
		switch m.state.UI.Sort.Field {
		case model.SortFieldName:
			nameText = sortIndicator + "NAME"
			syncText = "SYNC"
			healthText = "HEALTH"
		case model.SortFieldSync:
			nameText = "NAME"
			syncText = sortIndicator + "SYNC"
			healthText = "HEALTH"
		case model.SortFieldHealth:
			nameText = "NAME"
			syncText = "SYNC"
			healthText = sortIndicator + "HEALTH"
		default:
			nameText = "NAME"
			syncText = "SYNC"
			healthText = "HEALTH"
		}

		nameHeader := headerStyle.Render(nameText)
		// Responsive headers based on column width
		var syncHeader, healthHeader string
		if syncWidth >= 5 {
			syncHeader = headerStyle.Render(syncText)
		} else {
			// In narrow mode, show indicator + first letter
			if m.state.UI.Sort.Field == model.SortFieldSync {
				syncHeader = headerStyle.Render(sortIndicator + "S")
			} else {
				syncHeader = headerStyle.Render("S ")
			}
		}
		if healthWidth >= 7 {
			healthHeader = headerStyle.Render(healthText)
		} else {
			// In narrow mode, show indicator + first letter
			if m.state.UI.Sort.Field == model.SortFieldHealth {
				healthHeader = headerStyle.Render(sortIndicator + "H")
			} else {
				healthHeader = headerStyle.Render("H ")
			}
		}
		var syncStatusHeader string
		if syncStatusWidth >= 6 {
			syncStatusHeader = headerStyle.Render("STATUS")
		} else {
			syncStatusHeader = headerStyle.Render("ST")
		}
		var syncPolicyHeader string
		if syncPolicyWidth >= 9 {
			syncPolicyHeader = headerStyle.Render("AUTO-SYNC")
		} else {
			syncPolicyHeader = headerStyle.Render("A ")
		}

		nameCell := padRight(clipAnsiToWidth(nameHeader, nameWidth), nameWidth)
		// Align headers with content: status cells use padLeft (right-aligned)
		syncCell := padLeft(clipAnsiToWidth(syncHeader, syncWidth), syncWidth)
		syncStatusCell := padLeft(clipAnsiToWidth(syncStatusHeader, syncStatusWidth), syncStatusWidth)
		healthCell := padLeft(clipAnsiToWidth(healthHeader, healthWidth), healthWidth)
		syncPolicyCell := padLeft(clipAnsiToWidth(syncPolicyHeader, syncPolicyWidth), syncPolicyWidth)

		header := fmt.Sprintf("%s %s %s %s %s", nameCell, syncCell, syncStatusCell, healthCell, syncPolicyCell)
		// Use same width calculation as rows to ensure perfect alignment
		fullRowWidth := nameWidth + syncWidth + syncStatusWidth + healthWidth + syncPolicyWidth + 4 // +4 for separators
		headerWidth := lipgloss.Width(header)
		if headerWidth < fullRowWidth {
			header = padRight(header, fullRowWidth)
		} else if headerWidth > fullRowWidth {
			header = clipAnsiToWidth(header, fullRowWidth)
		}
		return header
	}

	// Simple header for other views padded to full content width
	contentWidth := m.contentInnerWidth()
	hdr := headerStyle.Render("NAME")
	if lipgloss.Width(hdr) < contentWidth {
		hdr = padRight(hdr, contentWidth)
	} else if lipgloss.Width(hdr) > contentWidth {
		hdr = clipAnsiToWidth(hdr, contentWidth)
	}
	return hdr
}

// renderAppRow - matches ListView app row rendering
func (m *Model) renderAppRow(app model.App, isCursor bool) string {
	// Selection checking (matches ListView isChecked logic)
	isSelected := m.state.Selections.HasSelectedApp(app.Name)
	// While a desaturating modal is up, suppress the cursor-only highlight
	// so unrelated rows don't appear bright behind the popup. Truly
	// selected rows still keep their bg so the user can see what's
	// being acted on.
	desaturating := m.willDesaturateBase()
	if desaturating {
		isCursor = false
	}
	active := isCursor || isSelected

	// Prepare texts and widths using same responsive logic as header
	syncIcon := m.getSyncIcon(app.Sync)
	healthIcon := m.getHealthIcon(app.Health)

	contentWidth := m.contentInnerWidth() // Match header/content inner width
	nameWidth, syncWidth, syncStatusWidth, healthWidth, syncPolicyWidth := calculateColumnWidths(contentWidth)

	// Generate text based on available width (either full text or icons only)
	// Colored status strings with icons (as before)
	syncText := fmt.Sprintf("%s %s", syncIcon, app.Sync)
	healthText := fmt.Sprintf("%s %s", healthIcon, app.Health)
	syncStatusText := syncStatusColumnText(syncStatusPhase(app), syncStatusWidth)

	// Truncate app name with ellipsis if it's too long
	truncatedName := truncateWithEllipsis(app.Name, nameWidth)

	syncPolicyText := syncPolicyColumnText(app.AutoSyncEnabled, syncPolicyWidth >= 9)

	var nameCell, syncCell, syncStatusCell, healthCell, syncPolicyCell string
	// Build cells with clipping to assigned widths to prevent wrapping
	nameCell = padRight(truncateWithEllipsis(truncatedName, nameWidth), nameWidth)

	if isCursor || isSelected {
		// Active row: avoid inner color styles so background highlight spans the whole row
		if lipgloss.Width(syncText) > syncWidth {
			syncText = clipAnsiToWidth(syncText, syncWidth)
		}
		if lipgloss.Width(syncStatusText) > syncStatusWidth {
			syncStatusText = clipAnsiToWidth(syncStatusText, syncStatusWidth)
		}
		if lipgloss.Width(healthText) > healthWidth {
			healthText = clipAnsiToWidth(healthText, healthWidth)
		}
		if lipgloss.Width(syncPolicyText) > syncPolicyWidth {
			syncPolicyText = clipAnsiToWidth(syncPolicyText, syncPolicyWidth)
		}
		syncCell = padLeft(syncText, syncWidth)
		syncStatusCell = padLeft(syncStatusText, syncStatusWidth)
		healthCell = padLeft(healthText, healthWidth)
		syncPolicyCell = padLeft(syncPolicyText, syncPolicyWidth)
	} else {
		// Inactive row: apply color styles to sync/health then clip if needed
		syncStyled := m.getColorForStatus(app.Sync).Render(syncText)
		syncStatusStyled := syncStatusColumnStyle(syncStatusPhase(app)).Render(syncStatusText)
		healthStyled := m.getColorForStatus(app.Health).Render(healthText)
		syncPolicyStyled := syncPolicyColumnStyle(app.AutoSyncEnabled).Render(syncPolicyText)
		if lipgloss.Width(syncStyled) > syncWidth {
			syncStyled = clipAnsiToWidth(syncStyled, syncWidth)
		}
		if lipgloss.Width(syncStatusStyled) > syncStatusWidth {
			syncStatusStyled = clipAnsiToWidth(syncStatusStyled, syncStatusWidth)
		}
		if lipgloss.Width(healthStyled) > healthWidth {
			healthStyled = clipAnsiToWidth(healthStyled, healthWidth)
		}
		if lipgloss.Width(syncPolicyStyled) > syncPolicyWidth {
			syncPolicyStyled = clipAnsiToWidth(syncPolicyStyled, syncPolicyWidth)
		}
		syncCell = padLeft(syncStyled, syncWidth)
		syncStatusCell = padLeft(syncStatusStyled, syncStatusWidth)
		healthCell = padLeft(healthStyled, healthWidth)
		syncPolicyCell = padLeft(syncPolicyStyled, syncPolicyWidth)
	}

	row := fmt.Sprintf("%s %s %s %s %s", nameCell, syncCell, syncStatusCell, healthCell, syncPolicyCell)

	// Ensure row is exactly the content width to avoid wrapping
	fullRowWidth := nameWidth + syncWidth + syncStatusWidth + healthWidth + syncPolicyWidth + 4 // +4 for separators
	if lipgloss.Width(row) < fullRowWidth {
		row = padRight(row, fullRowWidth)
	} else if lipgloss.Width(row) > fullRowWidth {
		row = clipAnsiToWidth(row, fullRowWidth)
	}

	// Check if this app should flash (refresh feedback). Suppress
	// flash highlight while a desaturating modal is up — a transient
	// success-color flash on an unrelated row reads as "this random
	// app is highlighted" against the dimmed base.
	isFlashing := m.state.UI.RefreshFlashApps != nil && m.state.UI.RefreshFlashApps[app.Name] && !desaturating

	// Apply highlight: use a distinct style when cursor overlaps a selected row
	if isFlashing {
		row = refreshFlashStyle.Render(row)
	} else if isCursor && isSelected {
		row = cursorOnSelectedStyle.Render(row)
	} else if active { // cursor or selected
		row = selectedStyle.Render(row)
	}
	// After styling, clip again defensively (some terminals render bold differently)
	if lipgloss.Width(row) > fullRowWidth {
		row = clipAnsiToWidth(row, fullRowWidth)
	}

	return row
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
