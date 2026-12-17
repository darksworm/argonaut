package main

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m *Model) renderHelpModal() string {

	// Layout toggle (match earlier TS threshold)
	isWide := m.state.Terminal.Cols >= 60

	// Small keycap style to make keys pop
	keycapFG := ensureContrastingForeground(keycapBG, whiteBright)
	keycap := func(s string) string {
		return lipgloss.NewStyle().Background(keycapBG).Foreground(keycapFG).Padding(0, 1).Render(s)
	}
	mono := func(s string) string { return lipgloss.NewStyle().Foreground(cyanBright).Render(s) }
	bullet := func() string { return lipgloss.NewStyle().Foreground(dimColor).Render("•") }

	// GENERAL
	general := strings.Join([]string{
		mono(":"), " command ", bullet(), " ", mono("/"), " search ", bullet(), " ", mono("?"), " help",
	}, "")

	// NAVIGATION
	navigation := strings.Join([]string{
		mono("j/k"), " up/down ", bullet(), " ", keycap("Space"), " select ", bullet(), " ", keycap("Enter"), " drill down ", bullet(), " ", keycap("Esc"), " clear/up",
		"\n",
		keycap("PgUp"), "/", keycap("PgDn"), " page up/down",
	}, "")

	// VIEWS
	views := strings.Join([]string{
		mono(":cls"), "|", mono(":clusters"), " ", bullet(), " ", mono(":ns"), "|", mono(":namespaces"), " ", bullet(), " ", mono(":proj"), "|", mono(":projects"), " ", bullet(), " ", mono(":apps"),
		"\n",
		mono(":appsets"), "|", mono(":applicationsets"), " ", bullet(), " ", mono(":theme"), " ", bullet(), " ", mono(":logs"),
		"\n",
		mono(":context"), "|", mono(":contexts"), "|", mono(":ctx"), "|", mono(":argocd"), " [name] ",
	}, "")

	// COMMANDS
	commands := strings.Join([]string{
		mono(":events"), " on|off [always] ", bullet(), " ", mono(":q"), " (to exit, google how to exit vim)",
		"\n",
		"diffs: ", m.helpDiffTool(bullet), " ", bullet(), " ", mono(":delta-hint"), " on|off",
	}, "")

	// APPS VIEW - hotkeys and commands specific to apps view
	appsView := strings.Join([]string{
		keycap("s"), " sync ", bullet(), " ", keycap("t"), " terminate ", bullet(), " ", keycap("R"), " rollback ", bullet(), " ", keycap("r"), " resources ", bullet(), " ", keycap("d"), " diff",
		"\n",
		keycap("K"), " open in k9s ", bullet(), " ", keycap("Ctrl+S"), " sync policy ", bullet(), " ", keycap("Ctrl+D"), " delete",
		"\n",
		mono(":diff"), " [app] ", bullet(), " ", mono(":sync"), " [app] ", bullet(), " ", mono(":syncpolicy"), " [app] ", bullet(), " ", mono(":rollback"), " [app] ", bullet(), " ", mono(":delete"), " [app]",
		"\n",
		mono(":refresh"), " [app] ", bullet(), " ", mono(":refresh!"), " [app] (hard) ", bullet(), " ", mono(":terminate"),
		"\n",
		mono(":sort"), " health|sync asc|desc",
		"\n",
		mono(":resources"), " [app] ", bullet(), " ", mono(":up"), " ", bullet(), " ", mono(":all"),
	}, "")

	// TREE VIEW - hotkeys specific to tree/resources view
	treeView := strings.Join([]string{
		mono("/"), " filter ", bullet(), " ", mono("n"), "/", mono("N"), " next/prev match ", bullet(), " ", keycap("d"), " diff ", bullet(), " ", mono("K"), " open in k9s",
		"\n",
		keycap("Space"), " select ", bullet(), " ", keycap("s"), " sync ", bullet(), " ", keycap("a"), " actions (Rollouts) ", bullet(), " ", keycap("Ctrl+D"), " delete",
		"\n",
		keycap("e"), " toggle events ", bullet(), " ", keycap("t"), " terminate ", bullet(), " ", keycap("u"), "/", keycap("i"), " or ", keycap("⇧↓"), "/", keycap("⇧↑"), " scroll events",
		"\n",
		keycap("Ctrl+S"), " sync policy",
		"\n",
		mono(":refresh"), "|", mono(":refresh!"), " ", bullet(), " ", mono(":up"),
	}, "")

	var helpSections []string
	// Add a blank line between sections
	helpSections = append(helpSections, m.renderHelpSection("GENERAL", general, isWide))
	helpSections = append(helpSections, "")
	helpSections = append(helpSections, m.renderHelpSection("NAVIGATION", navigation, isWide))
	helpSections = append(helpSections, "")
	helpSections = append(helpSections, m.renderHelpSection("VIEWS", views, isWide))
	helpSections = append(helpSections, "")
	helpSections = append(helpSections, m.renderHelpSection("APPS VIEW", appsView, isWide))
	helpSections = append(helpSections, "")
	helpSections = append(helpSections, m.renderHelpSection("TREE VIEW", treeView, isWide))
	helpSections = append(helpSections, "")
	helpSections = append(helpSections, m.renderHelpSection("COMMANDS", commands, isWide))
	helpSections = append(helpSections, "")
	helpSections = append(helpSections, statusStyle.Render("Press ?, q or Esc to close"))

	body := "\n" + strings.Join(helpSections, "\n") + "\n"
	// No header: occupy full screen with the help box and status line
	return m.renderFullScreenViewWithOptions("", body, m.renderStatusLine(), FullScreenViewOptions{ContentBordered: true, BorderColor: magentaBright})
}

func (m *Model) renderDiffLoadingSpinner() string {
	spinnerContent := fmt.Sprintf("%s Loading diff...", m.spinner.View())
	spinnerStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(yellowBright).
		Padding(1, 2).
		Bold(true).
		Align(lipgloss.Center)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(spinnerStyle.Render(spinnerContent))
}

// renderTreeLoadingSpinner displays a centered loading spinner for resources/tree operations
func (m *Model) renderTreeLoadingSpinner() string {
	spinnerContent := fmt.Sprintf("%s Loading resources...", m.spinner.View())
	spinnerStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cyanBright).
		Padding(1, 2).
		Bold(true).
		Align(lipgloss.Center)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(spinnerStyle.Render(spinnerContent))
}

func (m *Model) renderSyncLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Syncing…"))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cyanBright).
		Padding(1, 2)
	minW := 24
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

func (m *Model) renderChangelogLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Fetching changelog…"))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cyanBright).
		Padding(1, 2)
	minW := 28
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

func (m *Model) renderInitialLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Loading..."))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(magentaBright).
		Padding(1, 2)
	minW := 32
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

func (m *Model) renderNoServerModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Connecting to Argo CD..."))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(magentaBright).
		Padding(1, 2)
	minW := 40
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderUpgradeConfirmModal renders the upgrade confirmation modal
func (m *Model) renderUpgradeConfirmModal() string {
	if m.state.UI.UpdateInfo == nil {
		return ""
	}

	updateInfo := m.state.UI.UpdateInfo

	// Modal styling with reduced padding for smaller terminals
	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(68).
		AlignHorizontal(lipgloss.Center)

	// Title with icon
	title := lipgloss.NewStyle().
		Foreground(cyanBright).
		Bold(true).
		Render("🚀 Upgrade Available")

	// Version info with styling (clean up version strings)
	cleanCurrent := strings.TrimPrefix(updateInfo.CurrentVersion, "v")
	cleanLatest := strings.TrimPrefix(updateInfo.LatestVersion, "v")

	currentVersion := lipgloss.NewStyle().
		Foreground(dimColor).
		Render(cleanCurrent)

	latestVersion := lipgloss.NewStyle().
		Foreground(cyanBright).
		Bold(true).
		Render(cleanLatest)

	arrow := lipgloss.NewStyle().
		Foreground(yellowBright).
		Render("→")

	versionInfo := fmt.Sprintf("Current: %s %s Latest: %s",
		currentVersion, arrow, latestVersion)

	// Package manager notice
	notice := lipgloss.NewStyle().
		Foreground(dimColor).
		Render("If you installed argonaut using a package manager\nplease use it to upgrade instead of this in-app upgrade.")

	// Fixed button styling with consistent dimensions
	baseButtonStyle := lipgloss.NewStyle().
		Padding(0, 2).
		Width(12).
		AlignHorizontal(lipgloss.Center)

	neutralFG := ensureContrastingForeground(neutralBG, dimColor)
	var upgradeButton, cancelButton string
	if m.state.Modals.UpgradeSelected == 0 {
		// Upgrade button selected
		upgradeButton = baseButtonStyle.
			Background(cyanBright).
			Foreground(textOnInfo).
			Bold(true).
			Render("Upgrade")
		cancelButton = baseButtonStyle.
			Background(neutralBG).
			Foreground(neutralFG).
			Render("Cancel")
	} else {
		// Cancel button selected
		upgradeButton = baseButtonStyle.
			Background(neutralBG).
			Foreground(neutralFG).
			Render("Upgrade")
		cancelButton = baseButtonStyle.
			Background(redColor).
			Foreground(textOnDanger).
			Bold(true).
			Render("Cancel")
	}

	// Build modal content with better spacing
	var content strings.Builder
	content.WriteString(title)
	content.WriteString("\n\n")
	content.WriteString(versionInfo)
	content.WriteString("\n")
	content.WriteString(notice)
	content.WriteString("\n\n")

	// Join buttons horizontally with proper spacing
	buttonsRow := lipgloss.JoinHorizontal(lipgloss.Top, upgradeButton, "    ", cancelButton)
	// Center the buttons within the modal content area
	content.WriteString(lipgloss.NewStyle().
		AlignHorizontal(lipgloss.Center).
		Render(buttonsRow))

	return modalStyle.Render(content.String())
}

// renderUpgradeLoadingModal renders the upgrade loading modal
func (m *Model) renderUpgradeLoadingModal() string {
	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(50).
		AlignHorizontal(lipgloss.Center)

	title := lipgloss.NewStyle().
		Foreground(cyanBright).
		Bold(true).
		Render("Upgrading...")

	spinner := m.spinner.View()

	content := fmt.Sprintf("%s\n\n%s Downloading and installing update...\n\nPlease wait...",
		title, spinner)

	return modalStyle.Render(content)
}

// renderUpgradeErrorModal renders the upgrade error modal with manual installation instructions
func (m *Model) renderUpgradeErrorModal() string {
	if m.state.Modals.UpgradeError == nil {
		return ""
	}

	errorMsg := *m.state.Modals.UpgradeError

	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(redColor).
		Padding(1, 2).
		Width(80).
		AlignHorizontal(lipgloss.Center)

	title := lipgloss.NewStyle().
		Foreground(redColor).
		Bold(true).
		Render("Upgrade Failed")

	// Format the error message nicely
	content := fmt.Sprintf("%s\n\n%s\n\nPress Enter or Esc to close", title, errorMsg)

	return modalStyle.Render(content)
}

// renderUpgradeSuccessModal renders the upgrade success modal
func (m *Model) renderUpgradeSuccessModal() string {
	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(60).
		AlignHorizontal(lipgloss.Center)

	// Title with icon
	title := lipgloss.NewStyle().
		Foreground(syncedColor).
		Bold(true).
		Render("🎉 Upgrade Complete!")

	// Success checkmark
	checkmark := lipgloss.NewStyle().
		Foreground(syncedColor).
		Bold(true).
		Render("✓")

	// Success message
	successMsg := lipgloss.NewStyle().
		Foreground(whiteBright).
		Render("Successfully upgraded to the latest version")

	// Restart instruction with emphasis
	restartLabel := lipgloss.NewStyle().
		Foreground(yellowBright).
		Bold(true).
		Render("Next step:")

	restartMsg := lipgloss.NewStyle().
		Foreground(whiteBright).
		Render("Restart argonaut to use the new version")

	// Action instruction with styling
	actionMsg := lipgloss.NewStyle().
		Foreground(cyanBright).
		Bold(true).
		Render("Press Enter or Esc to exit")

	// Build content with better spacing and structure
	var content strings.Builder
	content.WriteString(title)
	content.WriteString("\n\n")
	content.WriteString(fmt.Sprintf("%s %s", checkmark, successMsg))
	content.WriteString("\n\n")
	content.WriteString(restartLabel)
	content.WriteString("\n")
	content.WriteString(restartMsg)
	content.WriteString("\n\n")
	content.WriteString(actionMsg)

	return modalStyle.Render(content.String())
}

// renderAppDeleteConfirmModal renders the application delete confirmation modal
func (m *Model) renderAppDeleteConfirmModal() string {
	if m.state.Modals.DeleteAppName == nil {
		return ""
	}

	appName := *m.state.Modals.DeleteAppName
	isMulti := appName == "__MULTI__"

	// Modal width: compact and centered (like sync modal)
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6) // border(2) + padding(2*2)

	// Message: make all title text bright and readable
	var titleLine string
	{
		// Build parts with consistent bright styling
		deletePart := lipgloss.NewStyle().Foreground(whiteBright).Render("Delete ")
		var subject string
		if isMulti {
			subject = fmt.Sprintf("%d application(s)", len(m.state.Selections.SelectedApps))
		} else {
			subject = appName
		}
		subjectStyled := lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
		qmark := lipgloss.NewStyle().Foreground(whiteBright).Render("?")
		titleLine = deletePart + subjectStyled + qmark
	}

	// Delete button shows confirmation requirement and state
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(outOfSyncColor).Foreground(textOnDanger).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)

	var deleteBtn string
	if m.state.Modals.DeleteConfirmationKey == "y" || m.state.Modals.DeleteConfirmationKey == "Y" {
		deleteBtn = active.Render("Delete")
	} else {
		deleteBtn = inactive.Render("Delete (y)")
	}

	// Simple rounded border with red accent for danger
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(1, 2).
		Width(modalWidth)

	// Center helpers
	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)

	title := center.Render(titleLine)

	buttons := center.Render(deleteBtn)

	// Options line for cascade toggle and propagation policy
	dim := lipgloss.NewStyle().Foreground(dimColor)
	on := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)

	// Cascade option
	var cascadeLine strings.Builder
	cascadeLine.WriteString(dim.Render("c: Cascade "))
	if m.state.Modals.DeleteCascade {
		cascadeLine.WriteString(on.Render("On"))
		cascadeLine.WriteString(dim.Render(" (all resources deleted)"))
	} else {
		cascadeLine.WriteString(dim.Render("Off"))
		cascadeLine.WriteString(dim.Render(" (resources orphaned)"))
	}

	// Propagation policy option
	var policyLine strings.Builder
	policyLine.WriteString(dim.Render("p: Policy "))
	policyLine.WriteString(on.Render(m.state.Modals.DeletePropagationPolicy))
	switch m.state.Modals.DeletePropagationPolicy {
	case "foreground":
		policyLine.WriteString(dim.Render(" (wait for cleanup)"))
	case "background":
		policyLine.WriteString(dim.Render(" (async cleanup)"))
	case "orphan":
		policyLine.WriteString(dim.Render(" (no cleanup)"))
	}

	cascadeStr := center.Render(cascadeLine.String())
	policyStr := center.Render(policyLine.String())
	aux := cascadeStr + "\n" + policyStr

	// Lines are already centered to innerWidth
	body := strings.Join([]string{title, "", buttons, "", aux}, "\n")

	// Error display if any
	if m.state.Modals.DeleteError != nil {
		errorMsg := center.Render(lipgloss.NewStyle().
			Foreground(outOfSyncColor).
			Render("Error: " + *m.state.Modals.DeleteError))
		body += "\n\n" + errorMsg
	}

	// Add outer whitespace so the modal doesn't sit directly on top of content
	outer := lipgloss.NewStyle().Padding(1, 1) // 1 blank line top/bottom, 1 space left/right
	return outer.Render(wrapper.Render(body))
}

// renderAppDeleteLoadingModal renders the loading state during application deletion
func (m *Model) renderAppDeleteLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Deleting application..."))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(1, 2)
	minW := 32
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderResourceDeleteConfirmModal renders the resource delete confirmation modal
func (m *Model) renderResourceDeleteConfirmModal() string {
	if m.state.Modals.ResourceDeleteAppName == nil {
		return ""
	}

	targets := m.state.Modals.ResourceDeleteTargets
	count := len(targets)

	// Modal width: compact and centered (like sync modal)
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6) // border(2) + padding(2*2)

	// Message: make all title text bright and readable
	var titleLine string
	{
		deletePart := lipgloss.NewStyle().Foreground(whiteBright).Render("Delete ")
		var subject string
		if count == 1 {
			target := targets[0]
			if target.Namespace != "" {
				subject = fmt.Sprintf("%s/%s/%s", target.Kind, target.Namespace, target.Name)
			} else {
				subject = fmt.Sprintf("%s/%s", target.Kind, target.Name)
			}
		} else {
			subject = fmt.Sprintf("%d resource(s)", count)
		}
		subjectStyled := lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
		qmark := lipgloss.NewStyle().Foreground(whiteBright).Render("?")
		titleLine = deletePart + subjectStyled + qmark
	}

	// Delete button shows confirmation requirement and state
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(outOfSyncColor).Foreground(textOnDanger).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)

	var deleteBtn string
	if m.state.Modals.ResourceDeleteConfirmationKey == "y" || m.state.Modals.ResourceDeleteConfirmationKey == "Y" {
		deleteBtn = active.Render("Delete")
	} else {
		deleteBtn = inactive.Render("Delete (y)")
	}

	// Simple rounded border with red accent for danger
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(1, 2).
		Width(modalWidth)

	// Center helpers
	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)

	title := center.Render(titleLine)

	buttons := center.Render(deleteBtn)

	// Options line for cascade toggle and propagation policy
	dim := lipgloss.NewStyle().Foreground(dimColor)
	on := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)

	// Cascade option
	var cascadeLine strings.Builder
	cascadeLine.WriteString(dim.Render("c: Cascade "))
	if m.state.Modals.ResourceDeleteCascade {
		cascadeLine.WriteString(on.Render("On"))
		cascadeLine.WriteString(dim.Render(" (all resources deleted)"))
	} else {
		cascadeLine.WriteString(dim.Render("Off"))
		cascadeLine.WriteString(dim.Render(" (resources orphaned)"))
	}

	// Propagation policy option
	var policyLine strings.Builder
	policyLine.WriteString(dim.Render("p: Policy "))
	policyLine.WriteString(on.Render(m.state.Modals.ResourceDeletePropagationPolicy))
	switch m.state.Modals.ResourceDeletePropagationPolicy {
	case "foreground":
		policyLine.WriteString(dim.Render(" (wait for cleanup)"))
	case "background":
		policyLine.WriteString(dim.Render(" (async cleanup)"))
	case "orphan":
		policyLine.WriteString(dim.Render(" (no cleanup)"))
	}

	// Force option
	var forceLine strings.Builder
	forceLine.WriteString(dim.Render("f: Force "))
	if m.state.Modals.ResourceDeleteForce {
		forceLine.WriteString(on.Render("On"))
		forceLine.WriteString(dim.Render(" (ignore finalizers)"))
	} else {
		forceLine.WriteString(dim.Render("Off"))
	}

	cascadeStr := center.Render(cascadeLine.String())
	policyStr := center.Render(policyLine.String())
	forceStr := center.Render(forceLine.String())
	aux := cascadeStr + "\n" + policyStr + "\n" + forceStr

	// Lines are already centered to innerWidth
	body := strings.Join([]string{title, "", buttons, "", aux}, "\n")

	// Error display if any
	if m.state.Modals.ResourceDeleteError != nil {
		errorMsg := center.Render(lipgloss.NewStyle().
			Foreground(outOfSyncColor).
			Render("Error: " + *m.state.Modals.ResourceDeleteError))
		body += "\n\n" + errorMsg
	}

	// Add outer whitespace so the modal doesn't sit directly on top of content
	outer := lipgloss.NewStyle().Padding(1, 1) // 1 blank line top/bottom, 1 space left/right
	return outer.Render(wrapper.Render(body))
}

// renderResourceDeleteLoadingModal renders the loading state during resource deletion
func (m *Model) renderResourceDeleteLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Deleting resource(s)..."))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(1, 2)
	minW := 32
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderResourceSyncConfirmModal renders the resource sync confirmation modal
func (m *Model) renderResourceSyncConfirmModal() string {
	if m.state.Modals.ResourceSyncAppName == nil {
		return ""
	}

	targets := m.state.Modals.ResourceSyncTargets
	count := len(targets)

	// Modal width: compact and centered (like sync modal)
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6) // border(2) + padding(2*2)

	// Message: make all title text bright and readable
	var titleLine string
	{
		syncPart := lipgloss.NewStyle().Foreground(whiteBright).Render("Sync ")
		var subject string
		if count == 1 {
			target := targets[0]
			if target.Namespace != "" {
				subject = fmt.Sprintf("%s/%s/%s", target.Kind, target.Namespace, target.Name)
			} else {
				subject = fmt.Sprintf("%s/%s", target.Kind, target.Name)
			}
		} else {
			subject = fmt.Sprintf("%d resource(s)", count)
		}
		subjectStyled := lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
		qmark := lipgloss.NewStyle().Foreground(whiteBright).Render("?")
		titleLine = syncPart + subjectStyled + qmark
	}

	// Sync button shows confirmation requirement and state
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)

	var syncBtn, cancelBtn string
	if m.state.Modals.ResourceSyncConfirmSelected == 0 {
		syncBtn = active.Render("Sync")
		cancelBtn = inactive.Render("Cancel")
	} else {
		syncBtn = inactive.Render("Sync")
		cancelBtn = active.Render("Cancel")
	}

	// Simple rounded border with cyan accent for sync
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(modalWidth)

	// Center helpers
	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)

	title := center.Render(titleLine)

	buttons := center.Render(syncBtn + "  " + cancelBtn)

	// Options line for prune and force toggles
	dim := lipgloss.NewStyle().Foreground(dimColor)
	on := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)

	// Prune option
	var pruneLine strings.Builder
	pruneLine.WriteString(dim.Render("p: Prune "))
	if m.state.Modals.ResourceSyncPrune {
		pruneLine.WriteString(on.Render("On"))
		pruneLine.WriteString(dim.Render(" (remove extra resources)"))
	} else {
		pruneLine.WriteString(dim.Render("Off"))
	}

	// Force option
	var forceLine strings.Builder
	forceLine.WriteString(dim.Render("f: Force "))
	if m.state.Modals.ResourceSyncForce {
		forceLine.WriteString(on.Render("On"))
		forceLine.WriteString(dim.Render(" (delete & recreate)"))
	} else {
		forceLine.WriteString(dim.Render("Off"))
	}

	pruneStr := center.Render(pruneLine.String())
	forceStr := center.Render(forceLine.String())
	aux := pruneStr + "\n" + forceStr

	// Lines are already centered to innerWidth
	body := strings.Join([]string{title, "", buttons, "", aux}, "\n")

	// Error display if any
	if m.state.Modals.ResourceSyncError != nil {
		errorMsg := center.Render(lipgloss.NewStyle().
			Foreground(outOfSyncColor).
			Render("Error: " + *m.state.Modals.ResourceSyncError))
		body += "\n\n" + errorMsg
	}

	// Add outer whitespace so the modal doesn't sit directly on top of content
	outer := lipgloss.NewStyle().Padding(1, 1) // 1 blank line top/bottom, 1 space left/right
	return outer.Render(wrapper.Render(body))
}

// syncOption is one toggle row in a sync confirmation modal.
type syncOption struct {
	Key    string
	Label  string
	On     bool
	Mixed  bool   // selected apps disagree, so the row shows Mixed instead of On or Off
	Clause string // dim consequence text, shown beside the value only when on
	Danger bool   // destructive when on, so On reads in Danger rather than Warning
	Info   bool   // on, but with no effect on the cluster
	Inert  bool   // on, but neutralised by another option
}

// The option rows are a fixed three-column grid. The columns do not adapt to
// the longest label: adding an option later must not shift the block.
const (
	optionKeyCol   = 2
	optionLabelCol = 5
	optionValueCol = 15
)

// renderSyncOptions lays the toggles out as a left-aligned table. Centering
// them, as a single run-on line, turns four options into a word cloud.
func renderSyncOptions(opts []syncOption, innerWidth int) string {
	keyStyle := lipgloss.NewStyle().Foreground(yellowBright)
	dim := lipgloss.NewStyle().Foreground(dimColor)

	lines := make([]string, 0, len(opts))
	for _, o := range opts {
		value, valueStyle := "Off", dim
		switch {
		case o.Mixed:
			value = "Mixed"
			valueStyle = lipgloss.NewStyle().Foreground(yellowBright)
		case o.On:
			value = "On"
			valueStyle = lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
			switch {
			case o.Inert:
				valueStyle = dim
			case o.Danger:
				valueStyle = lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
			case o.Info:
				valueStyle = lipgloss.NewStyle().Foreground(cyanBright).Bold(true)
			}
		}

		line := strings.Repeat(" ", optionKeyCol) + keyStyle.Render(o.Key) +
			strings.Repeat(" ", optionLabelCol-optionKeyCol-1) +
			dim.Render(fmt.Sprintf("%-*s", optionValueCol-optionLabelCol, o.Label)) +
			valueStyle.Render(value)

		// The clause is dropped rather than wrapped when the row cannot hold
		// both: a consequence on its own line reads as another option.
		if o.On && !o.Mixed && o.Clause != "" && optionValueCol+len(value)+2+len(o.Clause) <= innerWidth {
			line += "  " + dim.Render(o.Clause)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// renderTwoButtonConfirm renders the shape the confirmation modals in this file
// each re-derive by hand: a title, two buttons, and an optional error. New
// confirmations should build on this instead of copying one of the older ones.
func (m *Model) renderTwoButtonConfirm(title string, accent color.Color, confirmLabel string, selected int, errMsg string) string {
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6) // border(2) + padding(2*2)

	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(accent).Foreground(textOnDanger).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)

	confirmBtn, cancelBtn := active.Render(confirmLabel), inactive.Render("Cancel")
	if selected == 1 {
		confirmBtn, cancelBtn = inactive.Render(confirmLabel), active.Render("Cancel")
	}

	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)
	body := strings.Join([]string{center.Render(title), "", center.Render(confirmBtn + "  " + cancelBtn)}, "\n")

	if errMsg != "" {
		body += "\n\n" + center.Render(lipgloss.NewStyle().Foreground(outOfSyncColor).Render("Error: "+errMsg))
	}

	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Padding(1, 2).
		Width(modalWidth)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(body))
}

// renderForceSyncConfirm is the second step of a forced sync. Force bypasses
// graceful deletion, so it is confirmed on its own rather than riding along
// on the sync confirmation.
func (m *Model) renderForceSyncConfirm(target string, isMulti bool) string {
	subject := target
	if isMulti {
		subject = fmt.Sprintf("%d applications", len(m.state.Selections.SelectedApps))
	}

	bright := lipgloss.NewStyle().Foreground(whiteBright)
	title := bright.Render("Force sync deletes and recreates resources in ") +
		bright.Bold(true).Render(subject) + bright.Render(".")

	return m.renderTwoButtonConfirm(title, outOfSyncColor, "Force sync",
		m.state.Modals.ConfirmSyncSelected, "")
}

// renderTerminateConfirmModal asks whether to cancel the app's running operation
func (m *Model) renderTerminateConfirmModal() string {
	st := m.state.Modals.Terminate
	if st == nil {
		return ""
	}

	bright := lipgloss.NewStyle().Foreground(whiteBright)
	title := bright.Render("Terminate the running sync of ") +
		bright.Bold(true).Render(st.AppName) +
		bright.Render("?")

	return m.renderTwoButtonConfirm(title, outOfSyncColor, "Terminate", st.ConfirmSelected, st.Error)
}

// renderTerminateLoadingModal renders the in-flight state of a termination
func (m *Model) renderTerminateLoadingModal() string {
	content := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Terminating operation..."))
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(1, 2).
		// border(2) + horizontal padding(4), or the message wraps mid-word
		Width(max(32, lipgloss.Width(content)+6))
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderSyncPolicyConfirmModal shows auto-sync, prune, and self heal
func (m *Model) renderSyncPolicyConfirmModal() string {
	st := m.state.Modals.SyncPolicy
	if st == nil {
		return ""
	}

	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6)

	subject := fmt.Sprintf("%d application(s)", len(st.Targets))
	if len(st.Targets) == 1 {
		subject = st.Targets[0].AppName
	}
	titleLine := statusStyle.Render("Sync policy ") +
		lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject) +
		statusStyle.Render("?")

	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	active := lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true).Padding(0, 2)
	inactive := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2)
	saveBtn := inactive.Render("Save")
	cancelBtn := inactive.Render("Cancel")
	if st.ConfirmSelected == 0 {
		saveBtn = active.Render("Save")
	}
	if st.ConfirmSelected == 1 {
		cancelBtn = active.Render("Cancel")
	}

	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(modalWidth)
	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)

	aux := renderSyncOptions([]syncOption{
		{Key: "a", Label: "Auto-sync", On: st.Enabled, Mixed: st.EnabledMixed},
		{Key: "p", Label: "Prune", On: st.Prune, Mixed: st.PruneMixed, Danger: true},
		{Key: "s", Label: "Self heal", On: st.SelfHeal, Mixed: st.SelfHealMixed},
	}, innerWidth)

	buttons := lipgloss.JoinHorizontal(lipgloss.Center, saveBtn, strings.Repeat(" ", 4), cancelBtn)
	body := strings.Join([]string{center.Render(titleLine), "", aux, "", center.Render(buttons)}, "\n")
	if st.Error != "" {
		body += "\n\n" + center.Render(lipgloss.NewStyle().Foreground(outOfSyncColor).Render("Error: "+st.Error))
	}

	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(body))
}

// renderSyncPolicyLoadingModal shows the patch in flight
func (m *Model) renderSyncPolicyLoadingModal() string {
	content := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Updating sync policy..."))
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		// border(2) + horizontal padding(4), or the message wraps mid-word
		Width(max(32, lipgloss.Width(content)+6))
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderResourceSyncLoadingModal renders the loading state during resource sync
func (m *Model) renderResourceSyncLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Syncing resource(s)..."))
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2)
	minW := 32
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderResourceActionModal renders the resource actions selection modal
func (m *Model) renderResourceActionModal() string {
	st := m.state.Modals.ResourceAction
	if st == nil {
		return ""
	}

	// Modal width: compact and centered (like sync modal)
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6) // border(2) + padding(2*2)

	center := lipgloss.NewStyle().Width(innerWidth).Align(lipgloss.Center)
	dim := lipgloss.NewStyle().Foreground(dimColor)

	var subject string
	if st.Target.Namespace != "" {
		subject = fmt.Sprintf("%s/%s/%s", st.Target.Kind, st.Target.Namespace, st.Target.Name)
	} else {
		subject = fmt.Sprintf("%s/%s", st.Target.Kind, st.Target.Name)
	}
	titleLine := lipgloss.NewStyle().Foreground(whiteBright).Render("Actions on ") +
		lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
	title := center.Render(titleLine)

	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	// Uniform button width: widest action name plus the 2+2 horizontal padding,
	// so every button is the same size regardless of label length.
	maxName := 0
	for _, name := range st.Actions {
		if w := lipgloss.Width(name); w > maxName {
			maxName = w
		}
	}
	btnWidth := maxName + 4

	// Render each button as a SINGLE styled block: pre-pad the label to
	// btnWidth and then style the whole thing in one Render call. This
	// avoids lipgloss emitting multiple adjacent bg-styled segments
	// (`[bg]center-pad[/bg][bg]padding[/bg][bg]text[/bg]…`) which some
	// terminals render with visible seams — the bug shows up as right-
	// column buttons appearing narrower than left-column ones.
	activeBase := lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true)
	inactiveBase := lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG)
	// Underline highlight for the matched type-ahead prefix. Inherits
	// the active button's bg so the underline doesn't punch a transparent
	// hole through the colored cell.
	matchHLActive := lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true).Underline(true)

	prefixLen := 0
	if st.Filter != "" && st.SelectedIdx >= 0 && st.SelectedIdx < len(st.Actions) &&
		strings.HasPrefix(strings.ToLower(st.Actions[st.SelectedIdx]), st.Filter) {
		prefixLen = len(st.Filter)
	}

	// padToCenter centers raw text in n columns using plain spaces. The
	// caller will style the full padded string as one bg-colored run.
	padToCenter := func(text string, n int) string {
		w := lipgloss.Width(text)
		if w >= n {
			return text
		}
		left := (n - w) / 2
		right := n - w - left
		return strings.Repeat(" ", left) + text + strings.Repeat(" ", right)
	}

	rendered := make([]string, len(st.Actions))
	widths := make([]int, len(st.Actions))
	for i, name := range st.Actions {
		isSel := i == st.SelectedIdx
		var btn string
		if isSel && prefixLen > 0 && prefixLen <= len(name) {
			// Selected with prefix highlight: split into 3 styled runs
			// (left bg-pad, underlined-prefix, suffix+bg-pad) but each
			// run is a single contiguous styled block.
			suffix := name[prefixLen:]
			contentW := btnWidth // total cell width including padding
			textW := lipgloss.Width(name)
			leftPad := (contentW - textW) / 2
			rightPad := contentW - textW - leftPad
			leftPart := activeBase.Render(strings.Repeat(" ", leftPad))
			matchPart := matchHLActive.Render(name[:prefixLen])
			rightPart := activeBase.Render(suffix + strings.Repeat(" ", rightPad))
			btn = leftPart + matchPart + rightPart
		} else {
			padded := padToCenter(name, btnWidth)
			if isSel {
				btn = activeBase.Render(padded)
			} else {
				btn = inactiveBase.Render(padded)
			}
		}
		rendered[i] = btn
		widths[i] = lipgloss.Width(btn)
	}

	const spacing = 2
	var rowLines []string
	var rowBtns []string
	rowWidth := 0
	for i, btn := range rendered {
		w := widths[i]
		next := rowWidth + w
		if len(rowBtns) > 0 {
			next += spacing
		}
		if next > innerWidth && len(rowBtns) > 0 {
			rowLines = append(rowLines, center.Render(strings.Join(rowBtns, "  ")))
			rowBtns = nil
			rowWidth = 0
		}
		if len(rowBtns) > 0 {
			rowWidth += spacing
		}
		rowBtns = append(rowBtns, btn)
		rowWidth += w
	}
	if len(rowBtns) > 0 {
		rowLines = append(rowLines, center.Render(strings.Join(rowBtns, "  ")))
	}
	body := strings.Join(rowLines, "\n")

	parts := []string{title, "", body}

	hintText := "type to select • Enter run"
	if st.Filter != "" {
		hintText = "Esc clear • Enter run"
	}
	parts = append(parts, "", center.Render(dim.Render(hintText)))

	if st.Error != "" {
		errStyled := center.Render(lipgloss.NewStyle().Foreground(outOfSyncColor).Render("Error: " + st.Error))
		parts = append(parts, "", errStyled)
	}

	content := strings.Join(parts, "\n")

	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(modalWidth)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderResourceActionLoadingModal renders the loading state while listing actions
func (m *Model) renderResourceActionLoadingModal() string {
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Loading actions…"))
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2)
	minW := 28
	w := max(minW, lipgloss.Width(msg)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(msg))
}

// renderResourceActionExecutingModal renders the loading state while an action runs
func (m *Model) renderResourceActionExecutingModal() string {
	st := m.state.Modals.ResourceAction
	actionName := ""
	if st != nil && st.SelectedIdx >= 0 && st.SelectedIdx < len(st.Actions) {
		actionName = st.Actions[st.SelectedIdx]
	}
	label := "Running…"
	if actionName != "" {
		label = "Running " + actionName + "…"
	}
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render(label))
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2)
	minW := 28
	w := max(minW, lipgloss.Width(msg)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(msg))
}

// renderResourceActionInfoModal renders a small modal when no actions are available or listing failed
func (m *Model) renderResourceActionInfoModal() string {
	st := m.state.Modals.ResourceAction
	if st == nil {
		return ""
	}

	const noActionsSentinel = "No actions available for this resource"
	isError := st.Error != "" && st.Error != noActionsSentinel

	var msg string
	// Match the "No differences" modal's bright green border so the popup
	// catches the eye instead of fading into the background.
	border := syncedColor
	if isError {
		msg = lipgloss.NewStyle().Foreground(outOfSyncColor).Render("✗ ") +
			lipgloss.NewStyle().Foreground(whiteBright).Render(st.Error)
		border = outOfSyncColor
	} else {
		msg = lipgloss.NewStyle().Foreground(syncedColor).Render("○ ") +
			statusStyle.Render("No actions available")
	}

	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Padding(1, 2)
	minW := 32
	w := max(minW, lipgloss.Width(msg)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(msg))
}

// renderNoDiffModal renders a simple modal for when there are no differences
func (m *Model) renderNoDiffModal() string {
	msg := "✓ " + statusStyle.Render("No differences found")
	content := msg
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2)
	minW := 28
	w := max(minW, lipgloss.Width(content)+4)
	wrapper = wrapper.Width(w)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

// renderK9sContextSelectionModal renders the k9s context selection overlay
func (m *Model) renderK9sContextSelectionModal() string {
	options := m.k9sContextOptions
	if len(options) == 0 {
		return ""
	}

	// Title
	title := lipgloss.NewStyle().
		Foreground(yellowBright).
		Bold(true).
		Render("Select Kubernetes Context")

	subtitle := lipgloss.NewStyle().
		Foreground(dimColor).
		Render("for k9s")

	var lines []string
	lines = append(lines, title+" "+subtitle, "")

	// Context options
	maxVisible := min(10, len(options))
	startIdx := 0
	if m.k9sContextSelected >= maxVisible {
		startIdx = m.k9sContextSelected - maxVisible + 1
	}
	endIdx := min(len(options), startIdx+maxVisible)

	// Show scroll indicator if needed
	if startIdx > 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(cyanBright).Render("  ▲ more above"))
	}

	for i := startIdx; i < endIdx; i++ {
		ctx := options[i]
		var line string
		if i == m.k9sContextSelected {
			line = lipgloss.NewStyle().
				Background(cyanBright).
				Foreground(textOnAccent).
				Padding(0, 1).
				Render("► " + ctx)
		} else {
			line = "  " + ctx
		}
		lines = append(lines, line)
	}

	if endIdx < len(options) {
		lines = append(lines, lipgloss.NewStyle().Foreground(cyanBright).Render("  ▼ more below"))
	}

	lines = append(lines, "", lipgloss.NewStyle().Foreground(dimColor).Render("Enter to select • Esc to cancel"))

	content := strings.Join(lines, "\n")

	// Modal styling
	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(50).
		AlignHorizontal(lipgloss.Left)

	return modalStyle.Render(content)
}

// renderK9sErrorModal renders the k9s error popup
func (m *Model) renderK9sErrorModal() string {
	if m.state.Modals.K9sError == nil {
		return ""
	}

	errorMsg := *m.state.Modals.K9sError

	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(redColor).
		Padding(1, 2).
		Width(60).
		AlignHorizontal(lipgloss.Center)

	title := lipgloss.NewStyle().
		Foreground(redColor).
		Bold(true).
		Render("✗ k9s Error")

	body := lipgloss.NewStyle().Foreground(whiteBright).Render(errorMsg)

	// Keycap-styled dismiss hint
	keycapFG := ensureContrastingForeground(keycapBG, whiteBright)
	keycap := func(s string) string {
		return lipgloss.NewStyle().Background(keycapBG).Foreground(keycapFG).Padding(0, 1).Render(s)
	}
	dimText := func(s string) string {
		return lipgloss.NewStyle().Foreground(dimColor).Render(s)
	}
	dismiss := fmt.Sprintf("%s %s %s %s %s",
		dimText("Press"), keycap("Enter"), dimText("or"), keycap("Esc"), dimText("to close"))

	content := fmt.Sprintf("%s\n\n%s\n\n%s", title, body, dismiss)

	return modalStyle.Render(content)
}

// renderDefaultViewWarningModal renders the startup config warning popup
// (see startupWarning).
func (m *Model) renderDefaultViewWarningModal() string {
	titleText, warningMsg, ok := m.startupWarning()
	if !ok {
		return ""
	}

	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(progressColor).
		Padding(1, 2).
		Width(60).
		AlignHorizontal(lipgloss.Center)

	title := lipgloss.NewStyle().
		Foreground(progressColor).
		Bold(true).
		Render(titleText)

	// Style the warning body: highlight quoted values, dim secondary lines
	styledBody := styleWarningBody(warningMsg)

	content := fmt.Sprintf("%s\n\n%s\n\n%s", title, styledBody, warningDismissHint())

	return modalStyle.Render(content)
}

// startupWarning returns the title and text of the startup warning modal:
// an unreadable config file or an invalid default_view.
func (m *Model) startupWarning() (title, text string, ok bool) {
	switch {
	case m.state.Modals.ConfigLoadWarning != nil:
		return "⚠ Could not read config", *m.state.Modals.ConfigLoadWarning, true
	case m.state.Modals.DefaultViewWarning != nil:
		return "⚠ Invalid default_view", *m.state.Modals.DefaultViewWarning, true
	}
	return "", "", false
}

// warningDismissHint is the keycap-styled "Press Enter or Esc to close" line.
func warningDismissHint() string {
	keycapFG := ensureContrastingForeground(keycapBG, whiteBright)
	keycap := func(s string) string {
		return lipgloss.NewStyle().Background(keycapBG).Foreground(keycapFG).Padding(0, 1).Render(s)
	}
	dimText := func(s string) string {
		return lipgloss.NewStyle().Foreground(dimColor).Render(s)
	}
	return fmt.Sprintf("%s %s %s %s %s",
		dimText("Press"), keycap("Enter"), dimText("or"), keycap("Esc"), dimText("to close"))
}

// styleWarningBody adds visual styling to warning message text.
// Highlights quoted strings in accent color and dims hint/fallback lines.
func styleWarningBody(msg string) string {
	accentStyle := lipgloss.NewStyle().Foreground(cyanBright).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(dimColor)
	textStyle := lipgloss.NewStyle().Foreground(whiteBright)

	var result strings.Builder
	lines := strings.Split(msg, "\n")
	for i, line := range lines {
		if i > 0 {
			result.WriteString("\n")
		}
		switch {
		case strings.HasPrefix(line, "Valid options:") || strings.HasPrefix(line, "Example:"):
			// Dim hint lines but highlight the values after the colon
			colonIdx := strings.Index(line, ":")
			label := dimStyle.Render(line[:colonIdx+1])
			value := accentStyle.Render(line[colonIdx+1:])
			result.WriteString(label + value)
		case strings.Contains(line, "Falling back"):
			result.WriteString(dimStyle.Render(line))
		default:
			// Highlight quoted strings within the line
			result.WriteString(highlightQuoted(line, textStyle, accentStyle))
		}
	}
	return result.String()
}

// highlightQuoted renders text with quoted substrings highlighted in accent style.
func highlightQuoted(s string, base, accent lipgloss.Style) string {
	var result strings.Builder
	for {
		qStart := strings.IndexByte(s, '"')
		if qStart < 0 {
			result.WriteString(base.Render(s))
			break
		}
		qEnd := strings.IndexByte(s[qStart+1:], '"')
		if qEnd < 0 {
			result.WriteString(base.Render(s))
			break
		}
		qEnd += qStart + 1
		result.WriteString(base.Render(s[:qStart]))
		result.WriteString(accent.Render(s[qStart : qEnd+1]))
		s = s[qEnd+1:]
	}
	return result.String()
}

// renderThemeSelectionModal renders the theme selection overlay
func (m *Model) renderThemeSelectionModal() string {
	m.ensureThemeOptionsLoaded()
	options := m.themeOptions

	// Calculate available height for themes (subtract header, footer, borders, etc.)
	headerLines := 2 // title + blank line
	borderLines := 4 // top + bottom border + padding
	footerLines := 2 // potential warning message + blank line
	statusLine := 1  // status line at bottom
	maxAvailableHeight := m.state.Terminal.Rows - headerLines - borderLines - footerLines - statusLine

	// Ensure we have a reasonable minimum height
	maxThemeLines := max(5, maxAvailableHeight)

	// Build theme list with selection highlight and scrolling
	var themeLines []string
	var footer string

	// Title
	title := lipgloss.NewStyle().
		Foreground(yellowBright).
		Bold(true).
		Render("Select Theme")

	themeLines = append(themeLines, title, "")

	// Always reserve space for scroll indicators to keep popup size consistent
	scrollIndicatorLines := 0
	if len(options) > maxThemeLines {
		scrollIndicatorLines = 2 // Reserve space for both up and down indicators
	}

	availableLines := maxThemeLines - scrollIndicatorLines

	// Calculate visible range with scrolling
	startIdx := m.state.UI.ThemeScrollOffset
	endIdx := min(len(options), startIdx+availableLines)

	// Show scroll indicators if needed
	showUpIndicator := startIdx > 0
	showDownIndicator := endIdx < len(options)

	// Add up indicator if needed
	if showUpIndicator {
		themeLines = append(themeLines, lipgloss.NewStyle().Foreground(cyanBright).Render("  ▲ more themes above"))
	} else if scrollIndicatorLines > 0 {
		// Add empty line to maintain consistent spacing
		themeLines = append(themeLines, "")
	}

	// Theme options with navigation hint
	for i := startIdx; i < endIdx; i++ {
		opt := options[i]
		var line string
		if i == m.state.UI.ThemeSelectedIndex {
			// Selected theme - highlighted
			line = lipgloss.NewStyle().
				Background(magentaBright).
				Foreground(textOnAccent).
				Padding(0, 1).
				Render("► " + opt.Display)
			if opt.Warning {
				footer = opt.WarningMessage
			}
		} else {
			// Unselected theme
			line = "  " + opt.Display
		}
		themeLines = append(themeLines, line)
	}

	// Show down indicator after themes
	if showDownIndicator {
		themeLines = append(themeLines, lipgloss.NewStyle().Foreground(cyanBright).Render("  ▼ more themes below"))
	} else if scrollIndicatorLines > 0 {
		// Add empty line to maintain consistent spacing
		themeLines = append(themeLines, "")
	}

	if footer != "" {
		themeLines = append(themeLines, "",
			lipgloss.NewStyle().Foreground(textOnDanger).Render(footer))
	}

	content := strings.Join(themeLines, "\n")

	// Modal styling
	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(44).
		AlignHorizontal(lipgloss.Left)

	return modalStyle.Render(content)
}

// helpDiffTool names the diff tool for the help screen. Plain diffs stand
// out in yellow with a nudge towards delta; delta in use shows green.
func (m *Model) helpDiffTool(bullet func() string) string {
	bold := lipgloss.NewStyle().Bold(true)
	switch summary := m.diffToolSummary(); summary {
	case "plain":
		return bold.Foreground(yellowBright).Render("plain") + " " + bullet() +
			" install " + linkToDelta(bold.Underline(true).Foreground(cyanBright), "delta") + " for coloured diffs"
	case "delta":
		return linkToDelta(bold.Foreground(syncedColor), "delta")
	default:
		return summary
	}
}
