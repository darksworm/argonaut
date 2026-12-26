package main

import (
	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) runLogsCommand() (tea.Model, tea.Cmd) {
	body := m.readLogContent()
	return m, m.openTextPager("Logs", body)
}

func (m *Model) runSyncCommand(arg string) (tea.Model, tea.Cmd) {
	switch {
	case arg != "":
		return m.openNamedAppSyncConfirm(arg)
	case m.state.Navigation.View == model.ViewTree:
		return m.handleResourceSync()
	default:
		return m.handleSyncModal()
	}
}

func (m *Model) openNamedAppSyncConfirm(arg string) (tea.Model, tea.Cmd) {
	app, refusal := m.appNamedInCommand(arg)
	if refusal != nil {
		return m, refusal
	}
	m.state.Modals.ConfirmTarget = &app.Name
	m.state.Modals.ConfirmTargetNamespace = app.AppNamespace
	m.openSyncConfirmOnYes()
	return m, nil
}

func (m *Model) runTerminateCommand(arg string) (tea.Model, tea.Cmd) {
	if arg == "" {
		return m.handleTerminateOperation()
	}
	return m, m.openNamedAppTerminateConfirm(arg)
}

func (m *Model) openNamedAppTerminateConfirm(arg string) tea.Cmd {
	app, refusal := m.appNamedInCommandOrNotice(arg)
	if refusal != nil {
		return refusal
	}
	running := m.appsWithRunningSync([]model.App{app})
	if len(running) == 0 {
		return m.showFooterNotice("No running sync in " + app.Name)
	}
	m.openTerminateConfirm(running, 0)
	return nil
}

func (m *Model) runDeleteCommand(call commandCall) (tea.Model, tea.Cmd) {
	if call.arg != "" {
		return m.openAppDeleteConfirm(call.arg)
	}
	if m.state.Navigation.View != model.ViewApps {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for deletion"}
		}
	}

	if len(m.state.Selections.SelectedApps) == 0 {
		return m.openCursorAppDeleteConfirm()
	}
	return m.openMultiAppDeleteConfirm()
}

func (m *Model) openCursorAppDeleteConfirm() (tea.Model, tea.Cmd) {
	app, ok := m.cursorAppForCommand()
	if !ok || app.Name == "" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for deletion"} }
	}
	return m.openCommandAppDeleteConfirm(app.Name, app.AppNamespace)
}

func (m *Model) cursorAppForCommand() (model.App, bool) {
	items := m.getVisibleItemsForCurrentView()
	if len(items) > 0 && m.state.Navigation.SelectedIdx < len(items) {
		app, ok := items[m.state.Navigation.SelectedIdx].(model.App)
		return app, ok
	}
	return model.App{}, false
}

func (m *Model) openAppDeleteConfirm(target string) (tea.Model, tea.Cmd) {
	app, refusal := m.appNamedInCommand(target)
	if refusal != nil {
		return m, refusal
	}
	return m.openCommandAppDeleteConfirm(app.Name, app.AppNamespace)
}

func (m *Model) openCommandAppDeleteConfirm(name string, appNamespace *string) (tea.Model, tea.Cmd) {
	cblog.With("component", "app-delete").Debug(":delete command invoked", "app", name)
	m.openAppDeleteModal(&name, appNamespace)
	return m, nil
}

func (m *Model) openMultiAppDeleteConfirm() (tea.Model, tea.Cmd) {
	cblog.With("component", "app-delete").Debug(":delete command invoked for multi-selection", "count", len(m.state.Selections.SelectedApps))
	multiTarget := "__MULTI__"
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = &multiTarget
	m.state.Modals.DeleteAppNamespace = nil
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
	m.state.Modals.DeleteCascade = true
	m.state.Modals.DeletePropagationPolicy = "foreground"
	return m, nil
}

func (m *Model) runRollbackCommand(call commandCall) (tea.Model, tea.Cmd) {
	target, targetNamespace, stop := m.rollbackCommandTarget(call.arg)
	if stop != nil {
		return m, stop
	}
	if target == "" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for rollback"} }
	}
	return m.startRollbackCommandSession(target, targetNamespace)
}

func (m *Model) rollbackCommandTarget(arg string) (string, *string, tea.Cmd) {
	if arg == "" {
		return m.rollbackTargetInView()
	}
	app, refusal := m.appNamedInCommand(arg)
	return app.Name, app.AppNamespace, refusal
}

func (m *Model) rollbackTargetInView() (string, *string, tea.Cmd) {
	switch {
	case len(m.state.Selections.SelectedApps) > 1:
		return "", nil, m.showFooterNotice("Rollback works on one app at a time — clear the selection first")
	case m.state.Navigation.View == model.ViewApps:
		if app, ok := m.cursorAppForCommand(); ok {
			return app.Name, app.AppNamespace, nil
		}
		return "", nil, nil
	case m.state.Navigation.View == model.ViewTree && m.state.UI.TreeApp != nil:
		return m.state.UI.TreeApp.Name, m.state.UI.TreeApp.AppNamespace, nil
	default:
		return "", nil, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for rollback"}
		}
	}
}

func (m *Model) startRollbackCommandSession(target string, targetNamespace *string) (tea.Model, tea.Cmd) {
	cblog.With("component", "rollback").Debug(":rollback command invoked", "app", target)
	m.state.Modals.RollbackAppName = &target
	m.state.Mode = model.ModeRollback

	m.state.Rollback = &model.RollbackState{
		AppName:      target,
		AppNamespace: targetNamespace,
		Loading:      true,
		Mode:         "list",
	}

	return m, m.startRollbackSession(target, targetNamespace)
}

func (m *Model) runResourcesCommand(call commandCall) (tea.Model, tea.Cmd) {
	if call.arg != "" {
		app, refusal := m.appNamedInCommand(call.arg)
		if refusal != nil {
			return m, refusal
		}
		return m.openSingleAppResourceTree(app)
	}
	checked := m.checkedAppsForResources()
	if len(checked) > 1 {
		return m.openMultiAppResourceTree(checked)
	}
	app, stop := m.resourcesTargetFromSelection(checked)
	if stop != nil {
		return m, stop
	}
	return m.openSingleAppResourceTree(app)
}

func (m *Model) checkedAppsForResources() []string {
	sel := m.state.Selections.SelectedApps
	checked := make([]string, 0, len(sel))
	for checkKey, ok := range sel {
		if ok {
			checked = append(checked, checkKey)
		}
	}
	return checked
}

func (m *Model) openMultiAppResourceTree(checked []string) (tea.Model, tea.Cmd) {
	apps, refusal := m.checkedAppsForOneTree(checked)
	if refusal != nil {
		return m, refusal
	}
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	m.state.Navigation.View = model.ViewTree
	m.clearTreeApp()
	m.treeLoading = true
	var cmds []tea.Cmd
	for _, app := range apps {
		cmds = append(cmds, m.startLoadingResourceTree(app))
		cmds = append(cmds, m.startWatchingResourceTree(app))
	}
	cmds = append(cmds, m.consumeTreeEvent())
	return m, tea.Batch(cmds...)
}

func (m *Model) resourcesTargetFromSelection(checked []string) (app model.App, stop tea.Cmd) {
	if len(checked) == 1 {
		return m.checkedApp(checked[0]), nil
	}
	if m.state.Navigation.View != model.ViewApps {
		return model.App{}, commandStatusCmd("Navigate to apps view first to select an app for resources")
	}
	app, ok := m.cursorAppForCommand()
	if !ok || app.Name == "" {
		return model.App{}, commandStatusCmd("No app selected for resources")
	}
	return app, nil
}

func (m *Model) openSingleAppResourceTree(app model.App) (tea.Model, tea.Cmd) {
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	m.cleanupTreeWatchers()
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(app)
	m.treeLoading = true
	return m, tea.Batch(m.startLoadingResourceTree(app), m.startWatchingResourceTree(app), m.consumeTreeEvent())
}

func (m *Model) runDiffCommand(call commandCall) (tea.Model, tea.Cmd) {
	if call.arg == "" && m.state.Navigation.View == model.ViewTree {
		return m.handleResourceDiff()
	}
	target, targetNamespace, stop := m.diffCommandTarget(call.arg)
	if stop != nil {
		return m, stop
	}
	if target == "" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for diff"} }
	}
	if m.state.Diff == nil {
		m.state.Diff = &model.DiffState{}
	}
	m.state.Diff.Loading = true
	return m, m.startDiffSession(target, targetNamespace)
}

func (m *Model) diffCommandTarget(arg string) (string, *string, tea.Cmd) {
	if arg == "" {
		return m.diffTargetAtCursor()
	}
	app, refusal := m.appNamedInCommand(arg)
	return app.Name, app.AppNamespace, refusal
}

func (m *Model) diffTargetAtCursor() (string, *string, tea.Cmd) {
	if m.state.Navigation.View != model.ViewApps {
		return "", nil, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for diff"}
		}
	}
	if app, ok := m.cursorAppForCommand(); ok {
		return app.Name, app.AppNamespace, nil
	}
	return "", nil, nil
}

func (m *Model) runQuitCommand() (tea.Model, tea.Cmd) {
	return m, func() tea.Msg { return model.QuitMsg{} }
}

func (m *Model) runUpgradeCommand() (tea.Model, tea.Cmd) {
	return m, func() tea.Msg { return model.UpgradeRequestedMsg{} }
}

func (m *Model) runChangelogCommand() (tea.Model, tea.Cmd) {
	m.state.Modals.ChangelogLoading = true
	return m, m.fetchChangelog()
}

func (m *Model) runContextCommand(call commandCall) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0
	if call.arg != "" {
		return m, m.performContextSwitch(call.arg)
	}
	m = m.safeChangeView(model.ViewContexts)
	return m, nil
}

func (m *Model) runUnknownCommand(call commandCall) (tea.Model, tea.Cmd) {
	return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown command: " + call.raw} }
}
