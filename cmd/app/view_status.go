package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// renderStatusLine - 1:1 mapping from MainLayout status Box
func (m *Model) renderStatusLine() string {
	leftText := m.statusLeftText()
	position := m.statusPosition()
	rightText := m.statusRightText(leftText, position)
	statusText := m.statusReadyText(position)
	if hints := m.statusHints(); hints != "" && rightText == "" {
		statusText = m.fitStatusHints(leftText, hints, statusText)
	}
	return m.renderStatusBarLine(leftText, rightText+statusText)
}

// statusRightText is the right side of the status line before "Ready": the
// upgrade notification, else the what's new notification, else the delta tip.
func (m *Model) statusRightText(leftText, position string) string {
	switch {
	case m.state.UI.IsVersionOutdated && m.shouldShowUpgradeNotification():
		return upgradeNoticeText(m.statusNoticeRoom(leftText, position))
	case m.state.UI.ShowWhatsNew && m.shouldShowWhatsNewNotification():
		return whatsNewNoticeText(m.statusNoticeRoom(leftText, position))
	case m.deltaHintVisible():
		if tip := deltaHintText(m.deltaHint, m.deltaHintWidth()); tip != "" {
			return styleDeltaHint(tip, m.deltaHint) + " • "
		}
	}
	return ""
}

// statusNoticeRoom is the space left for a notification beside the left
// text, "Ready" and the position.
func (m *Model) statusNoticeRoom(leftText, position string) int {
	available := max(0, m.state.Terminal.Cols-2)
	baseWidth := lipgloss.Width(leftText) + len("Ready") + 10 // rough estimate for spacing
	if position != "" {
		baseWidth += len(position) + 3 // " • " + position
	}
	return available - baseWidth
}

// upgradeNoticeText shortens the upgrade notification progressively to fit
// remainingSpace.
func upgradeNoticeText(remainingSpace int) string {
	upgradeCmd := commandChip(":upgrade")
	switch {
	case remainingSpace >= len("New version available, run ")+10: // +10 for styled command
		return fmt.Sprintf("New version available, run %s • ", upgradeCmd)
	case remainingSpace >= len("please ")+10:
		return fmt.Sprintf("please %s • ", upgradeCmd)
	case remainingSpace >= len("pls ")+10:
		return fmt.Sprintf("pls %s • ", upgradeCmd)
	case remainingSpace >= 10:
		return fmt.Sprintf("%s • ", upgradeCmd)
	}
	// If even that doesn't fit, the notification is removed entirely
	return ""
}

// whatsNewNoticeText shortens the what's new notification progressively to
// fit remainingSpace.
func whatsNewNoticeText(remainingSpace int) string {
	changelogCmd := commandChip(":changelog")
	switch {
	case remainingSpace >= len("Upgraded to vX.Y.Z, run ")+15: // +15 for styled command
		return fmt.Sprintf("Upgraded! Run %s to see what's new • ", changelogCmd)
	case remainingSpace >= len("what's new: ")+15:
		return fmt.Sprintf("What's new: %s • ", changelogCmd)
	case remainingSpace >= 15:
		return fmt.Sprintf("%s • ", changelogCmd)
	}
	// If even that doesn't fit, the notification is removed entirely
	return ""
}

// statusReadyText is "Ready" with the transient notices before it and the
// position after it. Status messages are ignored.
func (m *Model) statusReadyText(position string) string {
	statusText := "Ready"

	// Show "Copied!" briefly after text selection copy
	if m.state.UI.SelectionCopied {
		copiedStyle := lipgloss.NewStyle().Foreground(syncedColor) // Green
		statusText = copiedStyle.Render("Copied!") + " • " + statusText
	}

	// Transient hint (refusals and similar user feedback)
	if m.state.UI.FooterNotice != "" {
		noticeStyle := lipgloss.NewStyle().Foreground(yellowBright)
		statusText = noticeStyle.Render(m.state.UI.FooterNotice) + " • " + statusText
	}

	if position != "" {
		statusText += fmt.Sprintf(" • %s", position)
	}
	return statusText
}

// statusHints advertises the side-pane hotkeys in the tree view and the
// rollback keys. The caller drops them for upgrade/changelog notices and in
// narrow terminals.
func (m *Model) statusHints() string {
	hints := ""
	if m.state.Navigation.View == model.ViewTree && m.state.Mode == model.ModeNormal {
		hints = "e: events"
		if m.paneOpen() {
			hints = "u/i: scroll events"
		}
	}
	if m.state.Mode == model.ModeRollback && m.state.Rollback != nil {
		hints = "enter: select • d: diff • u/i: scroll • esc: close"
		if m.state.Rollback.Mode == "confirm" {
			hints = "p: prune • w: watch • h/l: choose • enter: confirm • esc: back"
		}
	}
	return hints
}

// fitStatusHints puts hints before statusText when the whole line fits.
func (m *Model) fitStatusHints(leftText, hints, statusText string) string {
	available := max(0, m.state.Terminal.Cols-2)
	if lipgloss.Width(leftText)+lipgloss.Width(hints)+lipgloss.Width(statusText)+len(" • ")+2 <= available {
		return hints + " • " + statusText
	}
	return statusText
}

// statusLeftText is the left side of the status line: view and filter info.
func (m *Model) statusLeftText() string {
	leftText := fmt.Sprintf("<%s>", m.state.Navigation.View)
	// Show ApplicationSet scope in the breadcrumb when filtering apps by ApplicationSet
	if m.state.Navigation.View == model.ViewApps && len(m.state.Selections.ScopeApplicationSets) > 0 {
		leftText = m.appSetScopeText()
	} else if m.state.UI.ActiveFilter != "" && m.state.Navigation.View == model.ViewApps {
		leftText = fmt.Sprintf("<%s:%s>", m.state.Navigation.View, m.state.UI.ActiveFilter)
	}
	// Show tree filter info if active
	if m.state.Navigation.View == model.ViewTree && m.treeView != nil && m.treeView.GetFilter() != "" {
		leftText = m.treeFilterText()
	}
	return leftText
}

// appSetScopeText names the first ApplicationSet in scope, with the active
// filter if there is one.
func (m *Model) appSetScopeText() string {
	// Get ApplicationSet names sorted for deterministic display
	appsetNames := make([]string, 0, len(m.state.Selections.ScopeApplicationSets))
	for name := range m.state.Selections.ScopeApplicationSets {
		appsetNames = append(appsetNames, name)
	}
	sort.Strings(appsetNames)
	appsetName := appsetNames[0] // Use first name alphabetically
	if m.state.UI.ActiveFilter != "" {
		return fmt.Sprintf("<apps in %s:%s>", appsetName, m.state.UI.ActiveFilter)
	}
	return fmt.Sprintf("<apps in %s>", appsetName)
}

// treeFilterText shows the tree filter's current match and match count.
func (m *Model) treeFilterText() string {
	matchCount := m.treeView.MatchCount()
	currentMatch := m.treeView.CurrentMatchIndex()
	if matchCount > 0 {
		return fmt.Sprintf("<%s> [%d/%d matches]", m.state.Navigation.View, currentMatch, matchCount)
	}
	return fmt.Sprintf("<%s> [no matches]", m.state.Navigation.View)
}

// statusPosition is the cursor position shown on the right of the status line.
func (m *Model) statusPosition() string {
	// For tree view, use treeView counts; otherwise use list counts.
	position := ""
	if m.state.Mode == model.ModeRollback && m.state.Rollback != nil {
		position = fmt.Sprintf("%d/%d", min(m.state.Rollback.SelectedIdx+1, len(m.state.Rollback.Rows)), len(m.state.Rollback.Rows))
	} else if m.state.Navigation.View == model.ViewTree && m.treeView != nil {
		total := m.treeView.VisibleCount()
		if total > 0 {
			position = fmt.Sprintf("%d/%d", m.treeView.SelectedIndex()+1, total)
		}
	} else {
		// Keep old behavior for list views: show 0/0 when empty
		visibleItems := m.getVisibleItems()
		if len(visibleItems) > 0 {
			position = fmt.Sprintf("%d/%d", m.state.Navigation.SelectedIdx+1, len(visibleItems))
		} else {
			position = "0/0"
		}
	}
	return position
}

// deltaHintWidth is the room the status line leaves for the delta tip.
func (m *Model) deltaHintWidth() int {
	available := max(0, m.state.Terminal.Cols-2)
	baseWidth := lipgloss.Width(m.statusLeftText()) + len("Ready") + 10
	if position := m.statusPosition(); position != "" {
		baseWidth += len(position) + 3
	}
	// A footer notice sits beside "Ready" and must stay visible. ("Copied!"
	// fits in the estimate's spare room.)
	if m.state.UI.FooterNotice != "" {
		baseWidth += lipgloss.Width(m.state.UI.FooterNotice + " • ")
	}
	return available - baseWidth - lipgloss.Width(" • ")
}

// commandChip renders a command or key the user can type, highlighted on the
// muted background (":upgrade", ":changelog", the delta install command).
func commandChip(text string) string {
	return lipgloss.NewStyle().
		Background(mutedBG).
		Foreground(ensureContrastingForeground(mutedBG, whiteBright)).
		Render(text)
}

// renderStatusBarLine lays out the status line's two sides with
// space-between justification, padded/clipped to the container width.
func (m *Model) renderStatusBarLine(leftText, fullRightText string) string {
	leftStyled := statusStyle.Render(leftText)
	rightStyled := statusStyle.Render(fullRightText)

	// Available width inside main container (accounts for its padding)
	available := max(0, m.state.Terminal.Cols-2)
	// Use lipgloss.Width for accurate spacing
	gap := max(0, available-lipgloss.Width(leftText)-lipgloss.Width(fullRightText))
	line := lipgloss.JoinHorizontal(
		lipgloss.Center,
		leftStyled,
		strings.Repeat(" ", gap),
		rightStyled,
	)
	// Ensure the status line exactly fits the available width
	w := lipgloss.Width(line)
	if w < available {
		line = padRight(line, available)
	} else if w > available {
		line = clipAnsiToWidth(line, available)
	}
	return line
}

// Helper functions matching TypeScript utilities

func (m *Model) getSyncIcon(sync string) string {
	switch sync {
	case "Synced":
		return checkIcon
	case "OutOfSync":
		return deltaIcon
	case "Unknown":
		return questIcon
	default:
		return warnIcon
	}
}

func (m *Model) getHealthIcon(health string) string {
	switch health {
	case "Healthy":
		return checkIcon
	case "Missing":
		return questIcon
	case "Degraded":
		return warnIcon
	case "Progressing":
		return dotIcon
	default:
		return questIcon
	}
}

func (m *Model) getColorForStatus(status string) lipgloss.Style {
	switch status {
	case "Synced", "Healthy":
		return lipgloss.NewStyle().Foreground(syncedColor)
	case "OutOfSync", "Degraded":
		return lipgloss.NewStyle().Foreground(outOfSyncColor)
	case "Progressing":
		return lipgloss.NewStyle().Foreground(progressColor)
	default:
		return lipgloss.NewStyle().Foreground(unknownColor)
	}
}

const (
	// upgradeNotificationTimeout defines how long the upgrade notification stays visible
	upgradeNotificationTimeout = 30 * time.Second
	// whatsNewNotificationTimeout defines how long the what's new notification stays visible
	whatsNewNotificationTimeout = 30 * time.Second
)

// shouldShowUpgradeNotification checks if the upgrade notification should be shown
// Returns false if the notification has been shown for more than the timeout duration
func (m *Model) shouldShowUpgradeNotification() bool {
	if m.state.UI.UpdateInfo == nil || m.state.UI.UpdateInfo.NotificationShownAt == nil {
		return true // Show if we haven't started timing yet
	}

	elapsed := time.Since(*m.state.UI.UpdateInfo.NotificationShownAt)
	return elapsed < upgradeNotificationTimeout
}

// shouldShowWhatsNewNotification checks if the what's new notification should be shown
// Returns false if the notification has been shown for more than the timeout duration
func (m *Model) shouldShowWhatsNewNotification() bool {
	if m.state.UI.WhatsNewShownAt == nil {
		return true // Show if we haven't started timing yet
	}

	elapsed := time.Since(*m.state.UI.WhatsNewShownAt)
	return elapsed < whatsNewNotificationTimeout
}
