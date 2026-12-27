package main

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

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
	text := "Loading..."
	if m.login.renewal == renewalRunning {
		text = "Renewing login…"
	}
	msg := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render(text))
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

func (m *Model) renderUpgradeConfirmModal() string {
	if m.state.UI.UpdateInfo == nil {
		return ""
	}

	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(68).
		AlignHorizontal(lipgloss.Center)

	return modalStyle.Render(m.upgradeConfirmContent())
}

func (m *Model) upgradeConfirmContent() string {
	updateInfo := m.state.UI.UpdateInfo

	title := lipgloss.NewStyle().
		Foreground(cyanBright).
		Bold(true).
		Render("🚀 Upgrade Available")

	notice := lipgloss.NewStyle().
		Foreground(dimColor).
		Render("If you installed argonaut using a package manager\nplease use it to upgrade instead of this in-app upgrade.")

	var content strings.Builder
	content.WriteString(title)
	content.WriteString("\n\n")
	content.WriteString(upgradeVersionInfo(updateInfo.CurrentVersion, updateInfo.LatestVersion))
	content.WriteString("\n")
	content.WriteString(notice)
	content.WriteString("\n\n")
	content.WriteString(m.upgradeConfirmButtonsRow())
	return content.String()
}

func upgradeVersionInfo(current, latest string) string {
	cleanCurrent := strings.TrimPrefix(current, "v")
	cleanLatest := strings.TrimPrefix(latest, "v")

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

	return fmt.Sprintf("Current: %s %s Latest: %s",
		currentVersion, arrow, latestVersion)
}

func (m *Model) upgradeConfirmButtonsRow() string {
	upgradeButton, cancelButton := m.upgradeConfirmButtons()
	buttonsRow := lipgloss.JoinHorizontal(lipgloss.Top, upgradeButton, "    ", cancelButton)
	return lipgloss.NewStyle().
		AlignHorizontal(lipgloss.Center).
		Render(buttonsRow)
}

func (m *Model) upgradeConfirmButtons() (upgradeButton, cancelButton string) {
	baseButtonStyle := lipgloss.NewStyle().
		Padding(0, 2).
		Width(12).
		AlignHorizontal(lipgloss.Center)

	neutralFG := ensureContrastingForeground(neutralBG, dimColor)
	neutralButton := baseButtonStyle.
		Background(neutralBG).
		Foreground(neutralFG)
	if m.state.Modals.UpgradeSelected == 0 {
		upgradeButton = baseButtonStyle.
			Background(cyanBright).
			Foreground(textOnInfo).
			Bold(true).
			Render("Upgrade")
		return upgradeButton, neutralButton.Render("Cancel")
	}
	cancelButton = baseButtonStyle.
		Background(redColor).
		Foreground(textOnDanger).
		Bold(true).
		Render("Cancel")
	return neutralButton.Render("Upgrade"), cancelButton
}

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

	content := fmt.Sprintf("%s\n\n%s\n\nPress Enter or Esc to close", title, errorMsg)

	return modalStyle.Render(content)
}

func (m *Model) renderUpgradeSuccessModal() string {
	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(60).
		AlignHorizontal(lipgloss.Center)

	title := lipgloss.NewStyle().
		Foreground(syncedColor).
		Bold(true).
		Render("🎉 Upgrade Complete!")

	var content strings.Builder
	content.WriteString(title)
	content.WriteString("\n\n")
	content.WriteString(upgradeSuccessLine())
	content.WriteString("\n\n")
	content.WriteString(upgradeRestartSteps())

	return modalStyle.Render(content.String())
}

func upgradeSuccessLine() string {
	checkmark := lipgloss.NewStyle().
		Foreground(syncedColor).
		Bold(true).
		Render("✓")

	successMsg := lipgloss.NewStyle().
		Foreground(whiteBright).
		Render("Successfully upgraded to the latest version")

	return fmt.Sprintf("%s %s", checkmark, successMsg)
}

func upgradeRestartSteps() string {
	restartLabel := lipgloss.NewStyle().
		Foreground(yellowBright).
		Bold(true).
		Render("Next step:")

	restartMsg := lipgloss.NewStyle().
		Foreground(whiteBright).
		Render("Restart argonaut to use the new version")

	actionMsg := lipgloss.NewStyle().
		Foreground(cyanBright).
		Bold(true).
		Render("Press Enter or Esc to exit")

	return restartLabel + "\n" + restartMsg + "\n\n" + actionMsg
}

func (m *Model) renderAppDeleteConfirmModal() string {
	if m.state.Modals.DeleteAppName == nil {
		return ""
	}

	styles := newConfirmButtonStyles(outOfSyncColor)
	return m.renderConfirmModalParts(confirmModalParts{
		accent:  outOfSyncColor,
		title:   brightConfirmTitle("Delete ", m.appDeleteSubject()),
		buttons: deleteConfirmButton(m.state.Modals.DeleteConfirmationKey, styles),
		options: []string{
			renderConfirmToggle(confirmToggle{label: "c: Cascade ", on: m.state.Modals.DeleteCascade,
				onClause: " (all resources deleted)", offClause: " (resources orphaned)"}),
			deletePolicyLine(m.state.Modals.DeletePropagationPolicy),
		},
		err: m.state.Modals.DeleteError,
	})
}

func (m *Model) appDeleteSubject() string {
	appName := *m.state.Modals.DeleteAppName
	if appName == "__MULTI__" {
		return fmt.Sprintf("%d application(s)", len(m.state.Selections.SelectedApps))
	}
	return qualifiedAppName(model.AppActionTarget{AppName: appName, AppNamespace: m.state.Modals.DeleteAppNamespace})
}

type confirmModalParts struct {
	accent  color.Color
	title   string
	buttons string
	options []string
	err     *string
}

func (m *Model) renderConfirmModalParts(p confirmModalParts) string {
	size := m.confirmModalLayout()
	center := lipgloss.NewStyle().Width(size.inner).Align(lipgloss.Center)
	options := make([]string, len(p.options))
	for i, line := range p.options {
		options[i] = center.Render(line)
	}

	body := strings.Join([]string{center.Render(p.title), "", center.Render(p.buttons), "", strings.Join(options, "\n")}, "\n")
	if p.err != nil {
		body += "\n\n" + confirmErrorLine(center, *p.err)
	}
	return confirmModalFrame(p.accent, size.width, body)
}

type confirmModalSize struct{ width, inner int }

func (m *Model) confirmModalLayout() confirmModalSize {
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	return confirmModalSize{width: modalWidth, inner: max(0, modalWidth-6)}
}

func confirmErrorLine(center lipgloss.Style, msg string) string {
	return center.Render(lipgloss.NewStyle().
		Foreground(outOfSyncColor).
		Render("Error: " + msg))
}

func confirmModalFrame(accent color.Color, width int, body string) string {
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Padding(1, 2).
		Width(width)
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(body))
}

func brightConfirmTitle(verb, subject string) string {
	verbPart := lipgloss.NewStyle().Foreground(whiteBright).Render(verb)
	subjectStyled := lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
	qmark := lipgloss.NewStyle().Foreground(whiteBright).Render("?")
	return verbPart + subjectStyled + qmark
}

type confirmButtonStyles struct{ active, inactive lipgloss.Style }

func newConfirmButtonStyles(accent color.Color) confirmButtonStyles {
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	return confirmButtonStyles{
		active:   lipgloss.NewStyle().Background(accent).Foreground(textOnDanger).Bold(true).Padding(0, 2),
		inactive: lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG).Padding(0, 2),
	}
}

func deleteConfirmButton(key string, styles confirmButtonStyles) string {
	if key == "y" || key == "Y" {
		return styles.active.Render("Delete")
	}
	return styles.inactive.Render("Delete (y)")
}

type confirmToggle struct {
	label     string
	on        bool
	onClause  string
	offClause string
}

func renderConfirmToggle(t confirmToggle) string {
	dim := lipgloss.NewStyle().Foreground(dimColor)
	on := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)

	var line strings.Builder
	line.WriteString(dim.Render(t.label))
	if t.on {
		line.WriteString(on.Render("On"))
		line.WriteString(dim.Render(t.onClause))
		return line.String()
	}
	line.WriteString(dim.Render("Off"))
	if t.offClause != "" {
		line.WriteString(dim.Render(t.offClause))
	}
	return line.String()
}

func deletePolicyLine(policy string) string {
	dim := lipgloss.NewStyle().Foreground(dimColor)
	on := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)

	var policyLine strings.Builder
	policyLine.WriteString(dim.Render("p: Policy "))
	policyLine.WriteString(on.Render(policy))
	switch policy {
	case "foreground":
		policyLine.WriteString(dim.Render(" (wait for cleanup)"))
	case "background":
		policyLine.WriteString(dim.Render(" (async cleanup)"))
	case "orphan":
		policyLine.WriteString(dim.Render(" (no cleanup)"))
	}
	return policyLine.String()
}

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

func (m *Model) renderResourceDeleteConfirmModal() string {
	if m.state.Modals.ResourceDeleteAppName == nil {
		return ""
	}

	styles := newConfirmButtonStyles(outOfSyncColor)
	return m.renderConfirmModalParts(confirmModalParts{
		accent:  outOfSyncColor,
		title:   brightConfirmTitle("Delete ", resourceDeleteSubject(m.state.Modals.ResourceDeleteTargets)),
		buttons: deleteConfirmButton(m.state.Modals.ResourceDeleteConfirmationKey, styles),
		options: []string{
			renderConfirmToggle(confirmToggle{label: "c: Cascade ", on: m.state.Modals.ResourceDeleteCascade,
				onClause: " (all resources deleted)", offClause: " (resources orphaned)"}),
			deletePolicyLine(m.state.Modals.ResourceDeletePropagationPolicy),
			renderConfirmToggle(confirmToggle{label: "f: Force ", on: m.state.Modals.ResourceDeleteForce,
				onClause: " (ignore finalizers)"}),
		},
		err: m.state.Modals.ResourceDeleteError,
	})
}

func resourceDeleteSubject(targets []model.ResourceDeleteTarget) string {
	if len(targets) != 1 {
		return fmt.Sprintf("%d resource(s)", len(targets))
	}
	target := targets[0]
	return resourceConfirmSubject(target.Kind, target.Namespace, target.Name)
}

func resourceConfirmSubject(kind, namespace, name string) string {
	if namespace != "" {
		return fmt.Sprintf("%s/%s/%s", kind, namespace, name)
	}
	return fmt.Sprintf("%s/%s", kind, name)
}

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

func (m *Model) renderResourceSyncConfirmModal() string {
	if m.state.Modals.ResourceSyncAppName == nil {
		return ""
	}

	return m.renderConfirmModalParts(confirmModalParts{
		accent:  syncedColor,
		title:   brightConfirmTitle("Sync ", resourceSyncSubject(m.state.Modals.ResourceSyncTargets)),
		buttons: m.resourceSyncButtons(),
		options: []string{
			renderConfirmToggle(confirmToggle{label: "p: Prune ", on: m.state.Modals.ResourceSyncPrune,
				onClause: " (remove extra resources)"}),
			renderConfirmToggle(confirmToggle{label: "f: Force ", on: m.state.Modals.ResourceSyncForce,
				onClause: " (delete & recreate)"}),
		},
		err: m.state.Modals.ResourceSyncError,
	})
}

func resourceSyncSubject(targets []model.ResourceSyncTarget) string {
	if len(targets) != 1 {
		return fmt.Sprintf("%d resource(s)", len(targets))
	}
	target := targets[0]
	return resourceConfirmSubject(target.Kind, target.Namespace, target.Name)
}

func (m *Model) resourceSyncButtons() string {
	styles := newConfirmButtonStyles(syncedColor)
	if m.state.Modals.ResourceSyncConfirmSelected == 0 {
		return styles.active.Render("Sync") + "  " + styles.inactive.Render("Cancel")
	}
	return styles.inactive.Render("Sync") + "  " + styles.active.Render("Cancel")
}

type syncOption struct {
	Key    string
	Label  string
	On     bool
	Mixed  bool
	Clause string
	Danger bool
	Info   bool
	Inert  bool
}

const (
	optionKeyCol   = 2
	optionLabelCol = 5
	optionValueCol = 15
)

func renderSyncOptions(opts []syncOption, innerWidth int) string {
	lines := make([]string, 0, len(opts))
	for _, o := range opts {
		lines = append(lines, syncOptionLine(o, innerWidth))
	}
	return strings.Join(lines, "\n")
}

func syncOptionLine(o syncOption, innerWidth int) string {
	keyStyle := lipgloss.NewStyle().Foreground(yellowBright)
	dim := lipgloss.NewStyle().Foreground(dimColor)

	value, valueStyle := syncOptionValue(o)
	line := strings.Repeat(" ", optionKeyCol) + keyStyle.Render(o.Key) +
		strings.Repeat(" ", optionLabelCol-optionKeyCol-1) +
		dim.Render(fmt.Sprintf("%-*s", optionValueCol-optionLabelCol, o.Label)) +
		valueStyle.Render(value)

	if o.On && !o.Mixed && o.Clause != "" && optionValueCol+len(value)+2+len(o.Clause) <= innerWidth {
		line += "  " + dim.Render(o.Clause)
	}
	return line
}

func syncOptionValue(o syncOption) (string, lipgloss.Style) {
	switch {
	case o.Mixed:
		return "Mixed", lipgloss.NewStyle().Foreground(yellowBright)
	case o.On:
		return "On", syncOptionOnStyle(o)
	}
	return "Off", lipgloss.NewStyle().Foreground(dimColor)
}

func syncOptionOnStyle(o syncOption) lipgloss.Style {
	switch {
	case o.Inert:
		return lipgloss.NewStyle().Foreground(dimColor)
	case o.Danger:
		return lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true)
	case o.Info:
		return lipgloss.NewStyle().Foreground(cyanBright).Bold(true)
	}
	return lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
}

func (m *Model) renderTwoButtonConfirm(title string, accent color.Color, confirmLabel string, selected int, errMsg string) string {
	half := m.state.Terminal.Cols / 2
	modalWidth := min(max(36, half), m.state.Terminal.Cols-6)
	innerWidth := max(0, modalWidth-6)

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

func (m *Model) renderForceSyncConfirm(target string, isMulti bool) string {
	subject := m.confirmSyncSubject(target)
	if isMulti {
		subject = fmt.Sprintf("%d applications", len(m.state.Selections.SelectedApps))
	}

	bright := lipgloss.NewStyle().Foreground(whiteBright)
	title := bright.Render("Force sync deletes and recreates resources in ") +
		bright.Bold(true).Render(subject) + bright.Render(".")

	return m.renderTwoButtonConfirm(title, outOfSyncColor, "Force sync",
		m.state.Modals.ConfirmSyncSelected, "")
}

func (m *Model) renderTerminateConfirmModal() string {
	st := m.state.Modals.Terminate
	if st == nil {
		return ""
	}

	bright := lipgloss.NewStyle().Foreground(whiteBright)
	question, subject := terminateQuestion(st)
	title := bright.Render(question) +
		bright.Bold(true).Render(subject) +
		bright.Render("?")

	render := func(errMsg string) string {
		return m.renderTwoButtonConfirm(title, outOfSyncColor, "Terminate", st.ConfirmSelected, errMsg)
	}
	return render(cutToFit(st.Error, func(errMsg string) bool {
		return lipgloss.Height(render(errMsg)) <= m.state.Terminal.Rows
	}))
}

func cutToFit(text string, fits func(string) bool) string {
	if fits(text) {
		return text
	}
	runes := []rune(text)
	kept := sort.Search(len(runes), func(i int) bool {
		return !fits(string(runes[:i+1]) + "…")
	})
	if kept == 0 {
		return ""
	}
	return strings.TrimRight(string(runes[:kept]), " ") + "…"
}

func (m *Model) renderTerminateLoadingModal() string {
	content := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Terminating operation..."))
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(outOfSyncColor).
		Padding(1, 2).
		Width(max(32, lipgloss.Width(content)+6))
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

func (m *Model) renderSyncPolicyConfirmModal() string {
	st := m.state.Modals.SyncPolicy
	if st == nil {
		return ""
	}

	size := m.confirmModalLayout()
	center := lipgloss.NewStyle().Width(size.inner).Align(lipgloss.Center)
	aux := renderSyncOptions([]syncOption{
		{Key: "a", Label: "Auto-sync", On: st.Enabled, Mixed: st.EnabledMixed},
		{Key: "p", Label: "Prune", On: st.Prune, Mixed: st.PruneMixed, Danger: true},
		{Key: "s", Label: "Self heal", On: st.SelfHeal, Mixed: st.SelfHealMixed},
	}, size.inner)

	body := strings.Join([]string{center.Render(syncPolicyTitle(st)), "", aux, "", center.Render(syncPolicyButtons(st))}, "\n")
	if st.Error != "" {
		body += "\n\n" + confirmErrorLine(center, st.Error)
	}
	return confirmModalFrame(syncedColor, size.width, body)
}

func syncPolicyTitle(st *model.SyncPolicyState) string {
	subject := fmt.Sprintf("%d application(s)", len(st.Targets))
	if len(st.Targets) == 1 {
		subject = st.Targets[0].AppName
	}
	return statusStyle.Render("Sync policy ") +
		lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject) +
		statusStyle.Render("?")
}

func syncPolicyButtons(st *model.SyncPolicyState) string {
	styles := newConfirmButtonStyles(syncedColor)
	saveBtn := styles.inactive.Render("Save")
	cancelBtn := styles.inactive.Render("Cancel")
	if st.ConfirmSelected == 0 {
		saveBtn = styles.active.Render("Save")
	}
	if st.ConfirmSelected == 1 {
		cancelBtn = styles.active.Render("Cancel")
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, saveBtn, strings.Repeat(" ", 4), cancelBtn)
}

func (m *Model) renderSyncPolicyLoadingModal() string {
	content := fmt.Sprintf("%s %s", m.spinner.View(), statusStyle.Render("Updating sync policy..."))
	wrapper := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(max(32, lipgloss.Width(content)+6))
	outer := lipgloss.NewStyle().Padding(1, 1)
	return outer.Render(wrapper.Render(content))
}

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

func (m *Model) renderResourceActionModal() string {
	st := m.state.Modals.ResourceAction
	if st == nil {
		return ""
	}

	size := m.confirmModalLayout()
	center := lipgloss.NewStyle().Width(size.inner).Align(lipgloss.Center)
	dim := lipgloss.NewStyle().Foreground(dimColor)

	title := center.Render(resourceActionTitle(st.Target))
	body := wrapResourceActionButtons(renderResourceActionButtons(st), size.inner, center)
	parts := []string{title, "", body}

	hintText := "type to select • Enter run"
	if st.Filter != "" {
		hintText = "Esc clear • Enter run"
	}
	parts = append(parts, "", center.Render(dim.Render(hintText)))

	if st.Error != "" {
		parts = append(parts, "", confirmErrorLine(center, st.Error))
	}

	return confirmModalFrame(syncedColor, size.width, strings.Join(parts, "\n"))
}

func resourceActionTitle(target model.ResourceActionTarget) string {
	subject := resourceConfirmSubject(target.Kind, target.Namespace, target.Name)
	return lipgloss.NewStyle().Foreground(whiteBright).Render("Actions on ") +
		lipgloss.NewStyle().Foreground(whiteBright).Bold(true).Render(subject)
}

type resourceActionButtonStyles struct {
	width                   int
	active, inactive, match lipgloss.Style
}

func renderResourceActionButtons(st *model.ResourceActionState) []string {
	styles := newResourceActionButtonStyles(st.Actions)
	prefixLen := resourceActionPrefixLen(st)
	rendered := make([]string, len(st.Actions))
	for i, name := range st.Actions {
		switch {
		case i != st.SelectedIdx:
			rendered[i] = styles.inactive.Render(padResourceActionLabel(name, styles.width))
		case prefixLen > 0 && prefixLen <= len(name):
			rendered[i] = prefixedResourceActionButton(name, prefixLen, styles)
		default:
			rendered[i] = styles.active.Render(padResourceActionLabel(name, styles.width))
		}
	}
	return rendered
}

func newResourceActionButtonStyles(actions []string) resourceActionButtonStyles {
	inactiveFG := ensureContrastingForeground(inactiveBG, whiteBright)
	return resourceActionButtonStyles{
		width:    resourceActionButtonWidth(actions),
		active:   lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true),
		inactive: lipgloss.NewStyle().Background(inactiveBG).Foreground(inactiveFG),
		match:    lipgloss.NewStyle().Background(syncedColor).Foreground(textOnDanger).Bold(true).Underline(true),
	}
}

func resourceActionButtonWidth(actions []string) int {
	maxName := 0
	for _, name := range actions {
		if w := lipgloss.Width(name); w > maxName {
			maxName = w
		}
	}
	return maxName + 4
}

func resourceActionPrefixLen(st *model.ResourceActionState) int {
	if st.Filter != "" && st.SelectedIdx >= 0 && st.SelectedIdx < len(st.Actions) &&
		strings.HasPrefix(strings.ToLower(st.Actions[st.SelectedIdx]), st.Filter) {
		return len(st.Filter)
	}
	return 0
}

func padResourceActionLabel(text string, n int) string {
	w := lipgloss.Width(text)
	if w >= n {
		return text
	}
	left := (n - w) / 2
	right := n - w - left
	return strings.Repeat(" ", left) + text + strings.Repeat(" ", right)
}

func prefixedResourceActionButton(name string, prefixLen int, styles resourceActionButtonStyles) string {
	textW := lipgloss.Width(name)
	leftPad := (styles.width - textW) / 2
	rightPad := styles.width - textW - leftPad
	leftPart := styles.active.Render(strings.Repeat(" ", leftPad))
	matchPart := styles.match.Render(name[:prefixLen])
	rightPart := styles.active.Render(name[prefixLen:] + strings.Repeat(" ", rightPad))
	return leftPart + matchPart + rightPart
}

func wrapResourceActionButtons(buttons []string, width int, center lipgloss.Style) string {
	const spacing = 2
	var rowLines []string
	var rowBtns []string
	rowWidth := 0
	for _, btn := range buttons {
		w := lipgloss.Width(btn)
		next := rowWidth + w
		if len(rowBtns) > 0 {
			next += spacing
		}
		if next > width && len(rowBtns) > 0 {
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
	return strings.Join(rowLines, "\n")
}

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

func (m *Model) renderResourceActionInfoModal() string {
	st := m.state.Modals.ResourceAction
	if st == nil {
		return ""
	}

	msg, border := resourceActionInfoMessage(st.Error)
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

func resourceActionInfoMessage(errText string) (string, color.Color) {
	const noActionsSentinel = "No actions available for this resource"
	if errText != "" && errText != noActionsSentinel {
		msg := lipgloss.NewStyle().Foreground(outOfSyncColor).Render("✗ ") +
			lipgloss.NewStyle().Foreground(whiteBright).Render(errText)
		return msg, outOfSyncColor
	}
	return lipgloss.NewStyle().Foreground(syncedColor).Render("○ ") +
		statusStyle.Render("No actions available"), syncedColor
}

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

func (m *Model) renderK9sContextSelectionModal() string {
	if len(m.k9sContextOptions) == 0 {
		return ""
	}

	title := lipgloss.NewStyle().
		Foreground(yellowBright).
		Bold(true).
		Render("Select Kubernetes Context")

	subtitle := lipgloss.NewStyle().
		Foreground(dimColor).
		Render("for k9s")

	lines := []string{title + " " + subtitle, ""}
	lines = append(lines, m.k9sContextLines()...)
	lines = append(lines, "", lipgloss.NewStyle().Foreground(dimColor).Render("Enter to select • Esc to cancel"))

	content := strings.Join(lines, "\n")

	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(50).
		AlignHorizontal(lipgloss.Left)

	return modalStyle.Render(content)
}

func (m *Model) k9sContextLines() []string {
	options := m.k9sContextOptions
	maxVisible := min(10, len(options))
	startIdx := 0
	if m.k9sContextSelected >= maxVisible {
		startIdx = m.k9sContextSelected - maxVisible + 1
	}
	endIdx := min(len(options), startIdx+maxVisible)

	var lines []string
	if startIdx > 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(cyanBright).Render("  ▲ more above"))
	}
	for i := startIdx; i < endIdx; i++ {
		lines = append(lines, m.k9sContextLine(i))
	}
	if endIdx < len(options) {
		lines = append(lines, lipgloss.NewStyle().Foreground(cyanBright).Render("  ▼ more below"))
	}
	return lines
}

func (m *Model) k9sContextLine(i int) string {
	ctx := m.k9sContextOptions[i]
	if i != m.k9sContextSelected {
		return "  " + ctx
	}
	return lipgloss.NewStyle().
		Background(cyanBright).
		Foreground(textOnAccent).
		Padding(0, 1).
		Render("► " + ctx)
}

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

	content := fmt.Sprintf("%s\n\n%s\n\n%s", title, body, warningDismissHint())

	return modalStyle.Render(content)
}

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

	styledBody := styleWarningBody(warningMsg)

	content := fmt.Sprintf("%s\n\n%s\n\n%s", title, styledBody, warningDismissHint())

	return modalStyle.Render(content)
}

func (m *Model) startupWarning() (title, text string, ok bool) {
	switch {
	case m.state.Modals.ConfigLoadWarning != nil:
		return "⚠ Could not read config", *m.state.Modals.ConfigLoadWarning, true
	case m.state.Modals.DefaultViewWarning != nil:
		return "⚠ Invalid default_view", *m.state.Modals.DefaultViewWarning, true
	}
	return "", "", false
}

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
			colonIdx := strings.Index(line, ":")
			label := dimStyle.Render(line[:colonIdx+1])
			value := accentStyle.Render(line[colonIdx+1:])
			result.WriteString(label + value)
		case strings.Contains(line, "Falling back"):
			result.WriteString(dimStyle.Render(line))
		default:
			result.WriteString(highlightQuoted(line, textStyle, accentStyle))
		}
	}
	return result.String()
}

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

func (m *Model) renderThemeSelectionModal() string {
	m.ensureThemeOptionsLoaded()

	title := lipgloss.NewStyle().
		Foreground(yellowBright).
		Bold(true).
		Render("Select Theme")

	window := m.visibleThemes()
	themeLines := []string{title, ""}
	themeLines = append(themeLines, m.themeListLines(window)...)

	if footer := m.themeFooter(window); footer != "" {
		themeLines = append(themeLines, "",
			lipgloss.NewStyle().Foreground(textOnDanger).Render(footer))
	}

	content := strings.Join(themeLines, "\n")

	modalStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(syncedColor).
		Padding(1, 2).
		Width(44).
		AlignHorizontal(lipgloss.Left)

	return modalStyle.Render(content)
}

type themeWindow struct {
	start, end, total int
	reserve           bool
}

func (m *Model) visibleThemes() themeWindow {
	total := len(m.themeOptions)
	availableLines, reserve := m.themeRowBudget()
	start := m.state.UI.ThemeScrollOffset
	end := min(total, start+availableLines)
	return themeWindow{start: start, end: end, total: total, reserve: reserve}
}

func (m *Model) themeRowBudget() (int, bool) {
	total := len(m.themeOptions)
	maxThemeLines := m.themeListHeight()
	if total > maxThemeLines {
		return maxThemeLines - 2, true
	}
	return total, false
}

func (m *Model) themeListHeight() int {
	headerLines := 2
	borderLines := 4
	footerLines := 2
	statusLine := 1
	maxAvailableHeight := m.state.Terminal.Rows - headerLines - borderLines - footerLines - statusLine

	return max(5, maxAvailableHeight)
}

func (m *Model) themeListLines(w themeWindow) []string {
	lines := w.upIndicator()
	for i := w.start; i < w.end; i++ {
		lines = append(lines, m.themeOptionLine(i))
	}
	return append(lines, w.downIndicator()...)
}

func (w themeWindow) upIndicator() []string {
	if w.start > 0 {
		return []string{lipgloss.NewStyle().Foreground(cyanBright).Render("  ▲ more themes above")}
	}
	if w.reserve {
		return []string{""}
	}
	return nil
}

func (w themeWindow) downIndicator() []string {
	if w.end < w.total {
		return []string{lipgloss.NewStyle().Foreground(cyanBright).Render("  ▼ more themes below")}
	}
	if w.reserve {
		return []string{""}
	}
	return nil
}

func (m *Model) themeOptionLine(i int) string {
	opt := m.themeOptions[i]
	if i != m.state.UI.ThemeSelectedIndex {
		return "  " + opt.Display
	}
	return lipgloss.NewStyle().
		Background(magentaBright).
		Foreground(textOnAccent).
		Padding(0, 1).
		Render("► " + opt.Display)
}

func (m *Model) themeFooter(w themeWindow) string {
	selected := m.state.UI.ThemeSelectedIndex
	if selected < w.start || selected >= w.end {
		return ""
	}
	if opt := m.themeOptions[selected]; opt.Warning {
		return opt.WarningMessage
	}
	return ""
}
