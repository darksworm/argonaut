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
	m.appDeleteSuccessRemoveApp(msg.AppName)
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.appDeleteSuccessResetModal()
	m.appDeleteSuccessClampCursor()
	return m, nil
}

func (m *Model) appDeleteSuccessRemoveApp(appName string) {
	if idx := m.state.Index; idx != nil {
		if i, ok := idx.NameToIndex[appName]; ok && i < len(m.state.Apps) && m.state.Apps[i].Name == appName {
			m.state.Apps = append(m.state.Apps[:i], m.state.Apps[i+1:]...)
		} else {
			// Index stale — fall through to linear scan
			m.appDeleteSuccessScanRemove(appName)
		}
	} else {
		m.appDeleteSuccessScanRemove(appName)
	}
}

func (m *Model) appDeleteSuccessScanRemove(appName string) {
	for i, app := range m.state.Apps {
		if app.Name == appName {
			m.state.Apps = append(m.state.Apps[:i], m.state.Apps[i+1:]...)
			break
		}
	}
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
	// Keep selection at the same index position
	// Only adjust if selection is now beyond the list bounds
	visibleItems := m.getVisibleItemsForCurrentView()
	if m.state.Navigation.SelectedIdx >= len(visibleItems) && len(visibleItems) > 0 {
		m.state.Navigation.SelectedIdx = len(visibleItems) - 1
	}
}

func (m *Model) onAppDeleteError(msg model.AppDeleteErrorMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Failed to delete %s: %s", msg.AppName, msg.Error))
	m.state.Modals.DeleteError = &msg.Error
	m.state.Modals.DeleteLoading = false
	// Keep modal open to show error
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
	var appObj *model.App
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == appName {
			appObj = &m.state.Apps[i]
			break
		}
	}
	if appObj == nil {
		appObj = &model.App{Name: appName}
	}
	return *appObj
}

func (m *Model) onResourceDeleteError(msg model.ResourceDeleteErrorMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Resource deletion failed: %s", msg.Error))
	m.state.Modals.ResourceDeleteError = &msg.Error
	m.state.Modals.ResourceDeleteLoading = false
	// Keep modal open to show error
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
	// The modal can be dismissed while the request is in flight, so a
	// completion only touches a modal still waiting on this same app.
	st := m.state.Modals.Terminate
	owned := st != nil && st.AppName == msg.AppName && msg.SwitchEpoch == m.switchEpoch
	if msg.Error != "" {
		m.statusService.Set(fmt.Sprintf("Failed to terminate %s: %s", msg.AppName, msg.Error))
		if owned {
			// Keep the modal open so the reason is readable, and retryable.
			st.Error = msg.Error
			st.Loading = false
		}
		return m, nil
	}
	m.statusService.Set(fmt.Sprintf("Terminating operation for %s", msg.AppName))
	if owned {
		m.closeTerminateModal()
	}
	return m, nil
}

func (m *Model) onResourceSyncError(msg model.ResourceSyncErrorMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(fmt.Sprintf("Resource sync failed: %s", msg.Error))
	m.state.Modals.ResourceSyncError = &msg.Error
	m.state.Modals.ResourceSyncLoading = false
	// Keep modal open to show error
	return m, nil
}

func (m *Model) onMultiSyncCompleted(msg model.MultiSyncCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Success {
		m.statusService.Set(fmt.Sprintf("Sync initiated for %d app(s)", msg.AppCount))
		if cmd, opened := m.multiSyncOpenTree(); opened {
			return m, cmd
		}
		m.state.Selections.SelectedApps = model.NewStringSet()
	}
	m.multiSyncCloseModal()
	return m, nil
}

func (m *Model) multiSyncOpenTree() (tea.Cmd, bool) {
	if m.state.Modals.ConfirmSyncWatch && len(m.state.Selections.SelectedApps) > 1 {
		// Snapshot selected names before clearing
		if names := m.multiSyncSelectedNames(); len(names) > 0 {
			return m.multiSyncOpenTreeFor(names), true
		}
	}
	return nil, false
}

func (m *Model) multiSyncSelectedNames() []string {
	sel := m.state.Selections.SelectedApps
	names := make([]string, 0, len(sel))
	for name, ok := range sel {
		if ok {
			names = append(names, name)
		}
	}
	return names
}

func (m *Model) multiSyncOpenTreeFor(names []string) tea.Cmd {
	var cmds []tea.Cmd
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	m.state.Navigation.View = model.ViewTree
	m.clearTreeApp()
	m.treeLoading = true
	for _, n := range names {
		appObj := m.multiSyncApp(n)
		cmds = append(cmds, m.startLoadingResourceTree(*appObj))
		cmds = append(cmds, m.startWatchingResourceTree(*appObj))
	}
	m.multiSyncCloseModal()
	m.state.Selections.SelectedApps = model.NewStringSet()
	cmds = append(cmds, m.consumeTreeEvent())
	return tea.Batch(cmds...)
}

func (m *Model) multiSyncApp(n string) *model.App {
	var appObj *model.App
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == n {
			appObj = &m.state.Apps[i]
			break
		}
	}
	if appObj == nil {
		tmp := model.App{Name: n}
		appObj = &tmp
	}
	return appObj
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
		m.refreshCompletedFlash(msg.AppName)
		return m, refreshCompletedFlashTick()
	}
	return m, nil
}

func (m *Model) refreshCompletedFlash(appName string) {
	if m.state.Navigation.View == model.ViewTree {
		m.state.UI.RefreshFlashTree = true
		if m.treeView != nil {
			m.treeView.SetFlashAll(true)
		}
	} else {
		if m.state.UI.RefreshFlashApps == nil {
			m.state.UI.RefreshFlashApps = make(map[string]bool)
		}
		m.state.UI.RefreshFlashApps[appName] = true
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
	for appName, selected := range m.state.Selections.SelectedApps {
		if selected {
			m.state.UI.RefreshFlashApps[appName] = true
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
	// Keep selection at the same index position
	// Only adjust if selection is now beyond the list bounds
	visibleItems := m.getVisibleItemsForCurrentView()
	if m.state.Navigation.SelectedIdx >= len(visibleItems) && len(visibleItems) > 0 {
		m.state.Navigation.SelectedIdx = len(visibleItems) - 1
	}
	return m, nil
}
