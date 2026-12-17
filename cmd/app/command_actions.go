package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) runLogsCommand() (tea.Model, tea.Cmd) {
	// Open logs using the configured log file (via ARGONAUT_LOG_FILE) with a sensible fallback.
	// Reuse the view helper so behavior matches the Logs view.
	body := m.readLogContent()
	return m, m.openTextPager("Logs", body)
}

func (m *Model) runSyncCommand() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View == model.ViewTree {
		return m.handleResourceSync()
	}
	mdl, cmd := m.handleSyncModal()
	return mdl, cmd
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

	// Use the same logic as handleAppDelete() - check for multi-selection first
	if len(m.state.Selections.SelectedApps) == 0 {
		return m.openCursorAppDeleteConfirm()
	}
	return m.openMultiAppDeleteConfirm()
}

func (m *Model) openCursorAppDeleteConfirm() (tea.Model, tea.Cmd) {
	target := ""
	if app, ok := m.cursorAppForCommand(); ok {
		target = app.Name
	}
	if target == "" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for deletion"} }
	}
	return m.openAppDeleteConfirm(target)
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
	var targetApp *model.App
	for _, app := range m.state.Apps {
		if strings.EqualFold(app.Name, target) {
			targetApp = &app
			break
		}
	}
	if targetApp == nil {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "App not found: " + target} }
	}

	cblog.With("component", "app-delete").Debug(":delete command invoked", "app", target)
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = &target
	m.state.Modals.DeleteAppNamespace = targetApp.Namespace
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
	m.state.Modals.DeleteCascade = true // Default to cascade
	m.state.Modals.DeletePropagationPolicy = "foreground"
	return m, nil
}

func (m *Model) openMultiAppDeleteConfirm() (tea.Model, tea.Cmd) {
	cblog.With("component", "app-delete").Debug(":delete command invoked for multi-selection", "count", len(m.state.Selections.SelectedApps))
	multiTarget := "__MULTI__"
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = &multiTarget
	m.state.Modals.DeleteAppNamespace = nil // Not applicable for multi-delete
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
	m.state.Modals.DeleteCascade = true // Default to cascade
	m.state.Modals.DeletePropagationPolicy = "foreground"
	return m, nil
}

func (m *Model) runRollbackCommand(call commandCall) (tea.Model, tea.Cmd) {
	target := call.arg
	var targetNamespace *string
	if target == "" {
		var stop tea.Cmd
		if target, targetNamespace, stop = m.rollbackTargetInView(); stop != nil {
			return m, stop
		}
	}
	if target == "" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for rollback"} }
	}
	return m.startRollbackCommandSession(target, targetNamespace)
}

func (m *Model) rollbackTargetInView() (string, *string, tea.Cmd) {
	switch {
	case len(m.state.Selections.SelectedApps) > 1:
		// Rollback is single-app; several selected apps have
		// no unambiguous target
		return "", nil, m.showFooterNotice("Rollback works on one app at a time — clear the selection first")
	case m.state.Navigation.View == model.ViewApps:
		if app, ok := m.cursorAppForCommand(); ok {
			return app.Name, app.AppNamespace, nil
		}
		return "", nil, nil
	case m.state.Navigation.View == model.ViewTree && m.state.UI.TreeApp != nil:
		// The tree shows exactly one app — roll that one back
		return m.state.UI.TreeApp.Name, m.state.UI.TreeApp.AppNamespace, nil
	default:
		return "", nil, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for rollback"}
		}
	}
}

func (m *Model) startRollbackCommandSession(target string, targetNamespace *string) (tea.Model, tea.Cmd) {
	// Use the same rollback logic as the R key
	cblog.With("component", "rollback").Debug(":rollback command invoked", "app", target)
	m.state.Modals.RollbackAppName = &target
	m.state.Mode = model.ModeRollback

	m.state.Rollback = &model.RollbackState{
		AppName:      target,
		AppNamespace: targetNamespace,
		Loading:      true,
		Mode:         "list",
	}

	// Start loading rollback history using the same function as R key
	return m, m.startRollbackSession(target, targetNamespace)
}

func (m *Model) runResourcesCommand(call commandCall) (tea.Model, tea.Cmd) {
	target := call.arg
	var selectedApp *model.App

	// If no explicit target provided, check for multiple selections first (like 'r' key does)
	if target == "" {
		names := m.checkedAppNamesForResources()
		if len(names) > 1 {
			return m.openMultiAppResourceTree(names)
		}
		var stop tea.Cmd
		if target, selectedApp, stop = m.resourcesTargetFromSelection(names); stop != nil {
			return m, stop
		}
	}

	if target == "" {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for resources"} }
	}
	return m.openSingleAppResourceTree(target, selectedApp)
}

func (m *Model) checkedAppNamesForResources() []string {
	sel := m.state.Selections.SelectedApps
	names := make([]string, 0, len(sel))
	for name, ok := range sel {
		if ok {
			names = append(names, name)
		}
	}
	return names
}

func (m *Model) openMultiAppResourceTree(names []string) (tea.Model, tea.Cmd) {
	// Clean up any existing tree watchers before starting new ones
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	m.state.Navigation.View = model.ViewTree
	m.clearTreeApp()
	m.treeLoading = true
	var cmds []tea.Cmd
	for _, n := range names {
		appObj := m.appForResourceTree(n)
		cmds = append(cmds, m.startLoadingResourceTree(*appObj))
		cmds = append(cmds, m.startWatchingResourceTree(*appObj))
	}
	cmds = append(cmds, m.consumeTreeEvent())
	return m, tea.Batch(cmds...)
}

func (m *Model) appForResourceTree(name string) *model.App {
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == name {
			return &m.state.Apps[i]
		}
	}
	return &model.App{Name: name}
}

func (m *Model) resourcesTargetFromSelection(names []string) (string, *model.App, tea.Cmd) {
	if len(names) == 1 {
		return names[0], nil, nil
	}
	if m.state.Navigation.View != model.ViewApps {
		return "", nil, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for resources"}
		}
	}
	if app, ok := m.cursorAppForCommand(); ok {
		return app.Name, &app, nil // preserve full app; avoids name-only re-lookup below
	}
	return "", nil, nil
}

func (m *Model) openSingleAppResourceTree(target string, selectedApp *model.App) (tea.Model, tea.Cmd) {
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	// selectedApp may already be set by the cursor-position path above.
	// Fall back to name-only lookup when target came from a text argument or checkbox.
	if selectedApp == nil {
		selectedApp = m.appForResourceTree(target)
	}
	// Clean up any existing tree watchers before starting new one
	m.cleanupTreeWatchers()
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(*selectedApp)
	m.treeLoading = true
	return m, tea.Batch(m.startLoadingResourceTree(*selectedApp), m.startWatchingResourceTree(*selectedApp), m.consumeTreeEvent())
}

func (m *Model) runDiffCommand(call commandCall) (tea.Model, tea.Cmd) {
	target := call.arg
	var targetNamespace *string
	if target == "" {
		if m.state.Navigation.View == model.ViewTree {
			return m.handleResourceDiff()
		}
		var stop tea.Cmd
		if target, targetNamespace, stop = m.diffTargetAtCursor(); stop != nil {
			return m, stop
		}
	} else {
		// User typed an app name — look up namespace best-effort
		if found := m.findAppByNameAndNamespace(target, ""); found != nil {
			targetNamespace = found.AppNamespace
		}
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
