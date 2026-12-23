package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) renderStatusLine() string {
	leftText := m.statusLeftText()
	position := m.statusPosition()
	rightText := m.statusRightText(leftText, position)
	statusText := m.statusReadyText(position)
	if rightText == "" {
		statusText = m.statusTextWithHints(leftText, statusText)
	}
	return m.renderStatusBarLine(leftText, rightText+statusText)
}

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

func (m *Model) statusNoticeRoom(leftText, position string) int {
	available := max(0, m.state.Terminal.Cols-2)
	baseWidth := lipgloss.Width(leftText) + len("Ready") + 10
	if position != "" {
		baseWidth += len(position) + 3
	}
	return available - baseWidth
}

func upgradeNoticeText(remainingSpace int) string {
	upgradeCmd := commandChip(":upgrade")
	switch {
	case remainingSpace >= len("New version available, run ")+10:
		return fmt.Sprintf("New version available, run %s • ", upgradeCmd)
	case remainingSpace >= len("please ")+10:
		return fmt.Sprintf("please %s • ", upgradeCmd)
	case remainingSpace >= len("pls ")+10:
		return fmt.Sprintf("pls %s • ", upgradeCmd)
	case remainingSpace >= 10:
		return fmt.Sprintf("%s • ", upgradeCmd)
	}
	return ""
}

func whatsNewNoticeText(remainingSpace int) string {
	changelogCmd := commandChip(":changelog")
	switch {
	case remainingSpace >= len("Upgraded to vX.Y.Z, run ")+15:
		return fmt.Sprintf("Upgraded! Run %s to see what's new • ", changelogCmd)
	case remainingSpace >= len("what's new: ")+15:
		return fmt.Sprintf("What's new: %s • ", changelogCmd)
	case remainingSpace >= 15:
		return fmt.Sprintf("%s • ", changelogCmd)
	}
	return ""
}

func (m *Model) statusReadyText(position string) string {
	statusText := "Ready"

	if m.state.UI.SelectionCopied {
		copiedStyle := lipgloss.NewStyle().Foreground(syncedColor)
		statusText = copiedStyle.Render("Copied!") + " • " + statusText
	}

	if m.state.UI.FooterNotice != "" {
		noticeStyle := lipgloss.NewStyle().Foreground(yellowBright)
		statusText = noticeStyle.Render(m.state.UI.FooterNotice) + " • " + statusText
	}

	if position != "" {
		statusText += fmt.Sprintf(" • %s", position)
	}
	return statusText
}

func (m *Model) offersPruneConfirm() bool {
	if m.state.Mode != model.ModeNormal || m.state.UI.FooterNotice != "" {
		return false
	}
	_, waits := m.pruneWaitTarget()
	return waits
}

func (m *Model) statusTextWithHints(leftText, statusText string) string {
	if m.offersPruneConfirm() {
		withPruneKey := "c: confirm prune • " + statusText
		if lipgloss.Width(leftText)+lipgloss.Width(withPruneKey)+4 <= m.state.Terminal.Cols {
			return withPruneKey
		}
		return statusText
	}
	if hints := m.statusHints(); hints != "" {
		return m.fitStatusHints(leftText, hints, statusText)
	}
	return statusText
}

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

func (m *Model) fitStatusHints(leftText, hints, statusText string) string {
	available := max(0, m.state.Terminal.Cols-2)
	if lipgloss.Width(leftText)+lipgloss.Width(hints)+lipgloss.Width(statusText)+len(" • ")+2 <= available {
		return hints + " • " + statusText
	}
	return statusText
}

func (m *Model) statusLeftText() string {
	leftText := fmt.Sprintf("<%s>", m.state.Navigation.View)
	if m.state.Navigation.View == model.ViewApps && len(m.state.Selections.ScopeApplicationSets) > 0 {
		leftText = m.appSetScopeText()
	} else if m.state.UI.ActiveFilter != "" && m.state.Navigation.View == model.ViewApps {
		leftText = fmt.Sprintf("<%s:%s>", m.state.Navigation.View, m.state.UI.ActiveFilter)
	}
	if m.state.Navigation.View == model.ViewTree && m.treeView != nil && m.treeView.GetFilter() != "" {
		leftText = m.treeFilterText()
	}
	return leftText
}

func (m *Model) appSetScopeText() string {
	appsetNames := make([]string, 0, len(m.state.Selections.ScopeApplicationSets))
	for name := range m.state.Selections.ScopeApplicationSets {
		appsetNames = append(appsetNames, name)
	}
	sort.Strings(appsetNames)
	appsetName := appsetNames[0]
	if m.state.UI.ActiveFilter != "" {
		return fmt.Sprintf("<apps in %s:%s>", appsetName, m.state.UI.ActiveFilter)
	}
	return fmt.Sprintf("<apps in %s>", appsetName)
}

func (m *Model) treeFilterText() string {
	matchCount := m.treeView.MatchCount()
	currentMatch := m.treeView.CurrentMatchIndex()
	if matchCount > 0 {
		return fmt.Sprintf("<%s> [%d/%d matches]", m.state.Navigation.View, currentMatch, matchCount)
	}
	return fmt.Sprintf("<%s> [no matches]", m.state.Navigation.View)
}

func (m *Model) statusPosition() string {
	position := ""
	if m.state.Mode == model.ModeRollback && m.state.Rollback != nil {
		position = fmt.Sprintf("%d/%d", min(m.state.Rollback.SelectedIdx+1, len(m.state.Rollback.Rows)), len(m.state.Rollback.Rows))
	} else if m.state.Navigation.View == model.ViewTree && m.treeView != nil {
		total := m.treeView.VisibleCount()
		if total > 0 {
			position = fmt.Sprintf("%d/%d", m.treeView.SelectedIndex()+1, total)
		}
	} else {
		visibleItems := m.getVisibleItems()
		if len(visibleItems) > 0 {
			position = fmt.Sprintf("%d/%d", m.state.Navigation.SelectedIdx+1, len(visibleItems))
		} else {
			position = "0/0"
		}
	}
	return position
}

func (m *Model) deltaHintWidth() int {
	available := max(0, m.state.Terminal.Cols-2)
	baseWidth := lipgloss.Width(m.statusLeftText()) + len("Ready") + 10
	if position := m.statusPosition(); position != "" {
		baseWidth += len(position) + 3
	}
	if m.state.UI.FooterNotice != "" {
		baseWidth += lipgloss.Width(m.state.UI.FooterNotice + " • ")
	}
	return available - baseWidth - lipgloss.Width(" • ")
}

func commandChip(text string) string {
	return lipgloss.NewStyle().
		Background(mutedBG).
		Foreground(ensureContrastingForeground(mutedBG, whiteBright)).
		Render(text)
}

func (m *Model) renderStatusBarLine(leftText, fullRightText string) string {
	leftStyled := statusStyle.Render(leftText)
	rightStyled := statusStyle.Render(fullRightText)

	available := max(0, m.state.Terminal.Cols-2)
	gap := max(0, available-lipgloss.Width(leftText)-lipgloss.Width(fullRightText))
	line := lipgloss.JoinHorizontal(
		lipgloss.Center,
		leftStyled,
		strings.Repeat(" ", gap),
		rightStyled,
	)
	w := lipgloss.Width(line)
	if w < available {
		line = padRight(line, available)
	} else if w > available {
		line = clipAnsiToWidth(line, available)
	}
	return line
}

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
	upgradeNotificationTimeout  = 30 * time.Second
	whatsNewNotificationTimeout = 30 * time.Second
)

func (m *Model) shouldShowUpgradeNotification() bool {
	if m.state.UI.UpdateInfo == nil || m.state.UI.UpdateInfo.NotificationShownAt == nil {
		return true
	}

	elapsed := time.Since(*m.state.UI.UpdateInfo.NotificationShownAt)
	return elapsed < upgradeNotificationTimeout
}

func (m *Model) shouldShowWhatsNewNotification() bool {
	if m.state.UI.WhatsNewShownAt == nil {
		return true
	}

	elapsed := time.Since(*m.state.UI.WhatsNewShownAt)
	return elapsed < whatsNewNotificationTimeout
}
