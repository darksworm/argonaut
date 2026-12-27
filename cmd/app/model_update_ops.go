package main

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) onSyncCompleted(msg model.SyncCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Success {
		m.statusService.Set(fmt.Sprintf("Sync initiated for %s", msg.AppName))
		if m.state.Modals.ConfirmSyncWatch {
			return m, m.syncCompletedOpenTree(msg)
		}
	} else {
		m.statusService.Set("Sync cancelled")
	}
	m.syncCompletedCloseModal()
	return m, nil
}

func (m *Model) syncCompletedOpenTree(msg model.SyncCompletedMsg) tea.Cmd {
	m.state.Modals.ConfirmTarget = nil
	m.state.Modals.ConfirmTargetNamespace = nil
	m.state.Modals.ConfirmSyncLoading = false
	if m.state.Mode == model.ModeConfirmSync {
		m.state.Mode = model.ModeNormal
	}
	return m.switchToAppTreeWatch(msg.AppName, msg.AppNamespace)
}

func (m *Model) syncCompletedCloseModal() {
	m.state.Modals.ConfirmTarget = nil
	m.state.Modals.ConfirmSyncLoading = false
	if m.state.Mode == model.ModeConfirmSync && !m.state.Modals.ConfirmSyncWatch {
		m.state.Mode = model.ModeNormal
	}
}

func (m *Model) onAppDeleteRequest(msg model.AppDeleteRequestMsg) (tea.Model, tea.Cmd) {
	m.state.Modals.DeleteLoading = true
	return m, m.deleteApplication(msg)
}

func (m *Model) onAppDeleteSuccess(msg model.AppDeleteSuccessMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	m.statusService.Set(fmt.Sprintf("Application %s deleted successfully", msg.AppName))
	m.applyBatchAppDelete(model.AppDeletedMsg{AppName: msg.AppName, AppNamespace: msg.AppNamespace})
	m.setApps(m.state.Apps)
	m.appDeleteSuccessResetModal()
	m.appDeleteSuccessClampCursor()
	return m, nil
}

func (m *Model) appDeleteSuccessResetModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.DeleteAppName = nil
	m.state.Modals.DeleteAppNamespace = nil
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
}

func (m *Model) appDeleteSuccessClampCursor() {
	visibleItems := m.getVisibleItemsForCurrentView()
	if m.state.Navigation.SelectedIdx >= len(visibleItems) && len(visibleItems) > 0 {
		m.state.Navigation.SelectedIdx = len(visibleItems) - 1
	}
}

func (m *Model) onAppDeleteError(msg model.AppDeleteErrorMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Failed to delete %s: %s", msg.AppName, msg.Error))
	m.state.Modals.DeleteError = &msg.Error
	m.state.Modals.DeleteLoading = false
	return m, nil
}

func (m *Model) onResourceDeleteSuccess(msg model.ResourceDeleteSuccessMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Successfully deleted %d resource(s)", msg.Count))
	if m.treeView != nil {
		m.treeView.ClearSelection()
	}
	m.resourceDeleteSuccessResetModal()
	return m, m.resourceResultReloadTrees(msg.AppNames)
}

func (m *Model) resourceDeleteSuccessResetModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.ResourceDeleteAppName = nil
	m.state.Modals.ResourceDeleteTargets = nil
	m.state.Modals.ResourceDeleteConfirmationKey = ""
	m.state.Modals.ResourceDeleteError = nil
	m.state.Modals.ResourceDeleteLoading = false
}

func (m *Model) resourceResultReloadTrees(appNames []string) tea.Cmd {
	if len(appNames) > 0 && m.state.Navigation.View == model.ViewTree {
		var cmds []tea.Cmd
		for _, appName := range appNames {
			cmds = append(cmds, m.startLoadingResourceTree(m.resourceResultApp(appName)))
		}
		if len(cmds) > 0 {
			return tea.Batch(cmds...)
		}
	}
	return nil
}

func (m *Model) resourceResultApp(appName string) model.App {
	shown := model.App{Name: appName, AppNamespace: m.shownOrFirstListedAppNamespace(appName)}
	return m.checkedApp(shown.CheckKey())
}

func (m *Model) onResourceDeleteError(msg model.ResourceDeleteErrorMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Resource deletion failed: %s", msg.Error))
	m.state.Modals.ResourceDeleteError = &msg.Error
	m.state.Modals.ResourceDeleteLoading = false
	return m, nil
}

func (m *Model) onResourceSyncSuccess(msg model.ResourceSyncSuccessMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	m.statusService.Set(fmt.Sprintf("Successfully synced %d resource(s)", msg.Count))
	if m.treeView != nil {
		m.treeView.ClearSelection()
	}
	m.resourceSyncSuccessResetModal()
	return m, m.resourceResultReloadTrees(msg.AppNames)
}

func (m *Model) resourceSyncSuccessResetModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.ResourceSyncAppName = nil
	m.state.Modals.ResourceSyncTargets = nil
	m.state.Modals.ResourceSyncError = nil
	m.state.Modals.ResourceSyncLoading = false
}

func (m *Model) onTerminateCompleted(msg model.TerminateCompletedMsg) (tea.Model, tea.Cmd) {
	status := terminateStatus(msg)
	m.statusService.Set(status)
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if m.terminateDialogAwaits(msg) {
		if len(msg.Failed) > 0 {
			m.offerRetryOfFailedTerminations(msg)
			return m, nil
		}
		m.closeSucceededTerminateDialog()
	}
	if !msg.FromChecks && msg.AlreadyFinished == 0 {
		return m, nil
	}
	return m, m.showFooterNotice(status)
}

func (m *Model) onResourceSyncError(msg model.ResourceSyncErrorMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Resource sync failed: %s", msg.Error))
	m.state.Modals.ResourceSyncError = &msg.Error
	m.state.Modals.ResourceSyncLoading = false
	return m, nil
}

func (m *Model) onMultiSyncCompleted(msg model.MultiSyncCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if len(msg.BusyApps) > 0 {
		return m.onMultiSyncWithBusyApps(msg)
	}
	if msg.Success {
		m.statusService.Set(fmt.Sprintf("Sync initiated for %d app(s)", msg.AppCount))
		cmd, opened := m.multiSyncOpenTree()
		if opened {
			return m, cmd
		}
		m.state.Selections.SelectedApps = model.NewStringSet()
		m.multiSyncCloseModal()
		return m, cmd
	}
	m.multiSyncCloseModal()
	return m, nil
}

func (m *Model) multiSyncOpenTree() (tea.Cmd, bool) {
	if !m.state.Modals.ConfirmSyncWatch || len(m.state.Selections.SelectedApps) <= 1 {
		return nil, false
	}
	checked := m.multiSyncCheckedApps()
	if len(checked) == 0 {
		return nil, false
	}
	apps, refusal := m.checkedAppsForOneTree(checked)
	if refusal != nil {
		return refusal, false
	}
	return m.multiSyncOpenTreeFor(apps), true
}

func (m *Model) multiSyncCheckedApps() []string {
	sel := m.state.Selections.SelectedApps
	checked := make([]string, 0, len(sel))
	for checkKey, ok := range sel {
		if ok {
			checked = append(checked, checkKey)
		}
	}
	return checked
}

func (m *Model) multiSyncOpenTreeFor(apps []model.App) tea.Cmd {
	var cmds []tea.Cmd
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	m.state.Navigation.View = model.ViewTree
	m.clearTreeApp()
	m.treeLoading = true
	for _, app := range apps {
		cmds = append(cmds, m.startLoadingResourceTree(app))
		cmds = append(cmds, m.startWatchingResourceTree(app))
	}
	m.multiSyncCloseModal()
	m.state.Selections.SelectedApps = model.NewStringSet()
	cmds = append(cmds, m.consumeTreeEvent())
	return tea.Batch(cmds...)
}

func (m *Model) multiSyncCloseModal() {
	m.state.Modals.ConfirmTarget = nil
	m.state.Modals.ConfirmSyncLoading = false
	if m.state.Mode == model.ModeConfirmSync {
		m.state.Mode = model.ModeNormal
	}
}

func (m *Model) onRefreshCompleted(msg model.RefreshCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.Success {
		refreshType := "Refresh"
		if msg.Hard {
			refreshType = "Hard refresh"
		}
		m.statusService.Set(fmt.Sprintf("%s initiated for %s", refreshType, msg.AppName))
		m.refreshCompletedFlash(model.App{Name: msg.AppName, AppNamespace: msg.AppNamespace})
		return m, refreshCompletedFlashTick()
	}
	return m, nil
}

func (m *Model) refreshCompletedFlash(app model.App) {
	if m.state.Navigation.View == model.ViewTree {
		m.flashTreeOf(app)
		return
	}
	if m.state.UI.RefreshFlashApps == nil {
		m.state.UI.RefreshFlashApps = make(map[string]bool)
	}
	m.state.UI.RefreshFlashApps[app.Name] = true
}

func (m *Model) flashTreeOf(app model.App) {
	if !m.treeShowsApp(app) {
		return
	}
	m.state.UI.RefreshFlashTree = true
	if m.treeView != nil {
		m.treeView.SetFlashAll(true)
	}
}

func refreshCompletedFlashTick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return model.ClearRefreshFlashMsg{}
	})
}

func (m *Model) onMultiRefreshCompleted(msg model.MultiRefreshCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.Success {
		refreshType := "Refresh"
		if msg.Hard {
			refreshType = "Hard refresh"
		}
		m.statusService.Set(fmt.Sprintf("%s initiated for %d app(s)", refreshType, msg.AppCount))
		m.multiRefreshFlashSelected()
		return m, refreshCompletedFlashTick()
	}
	return m, nil
}

func (m *Model) multiRefreshFlashSelected() {
	if m.state.UI.RefreshFlashApps == nil {
		m.state.UI.RefreshFlashApps = make(map[string]bool)
	}
	for checkKey, selected := range m.state.Selections.SelectedApps {
		if selected {
			m.state.UI.RefreshFlashApps[model.CheckedAppTarget(checkKey).AppName] = true
		}
	}
}

func (m *Model) onClearRefreshFlash(msg model.ClearRefreshFlashMsg) (tea.Model, tea.Cmd) {
	m.state.UI.RefreshFlashApps = nil
	m.state.UI.RefreshFlashTree = false
	if m.treeView != nil {
		m.treeView.SetFlashAll(false)
	}
	return m, nil
}

func (m *Model) onMultiDeleteCompleted(msg model.MultiDeleteCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.Success {
		m.statusService.Set(fmt.Sprintf("Successfully deleted %d app(s)", msg.AppCount))
		m.state.Selections.SelectedApps = model.NewStringSet()
	}
	m.state.Modals.DeleteAppName = nil
	m.state.Modals.DeleteAppNamespace = nil
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
	if m.state.Mode == model.ModeConfirmAppDelete {
		m.state.Mode = model.ModeNormal
	}
	visibleItems := m.getVisibleItemsForCurrentView()
	if m.state.Navigation.SelectedIdx >= len(visibleItems) && len(visibleItems) > 0 {
		m.state.Navigation.SelectedIdx = len(visibleItems) - 1
	}
	return m, nil
}
