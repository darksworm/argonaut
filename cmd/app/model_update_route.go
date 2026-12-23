package main

import (
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
)

var updateRouters = []func(*Model, tea.Msg) (tea.Model, tea.Cmd, bool){
	(*Model).updateTerminal,
	(*Model).updateNavigation,
	(*Model).updateSession,
	(*Model).updateLogin,
	(*Model).updateWatch,
	(*Model).updateErrors,
	(*Model).updateOperations,
	(*Model).updatePruneConfirm,
	(*Model).updateBulkOperations,
	(*Model).updateEventsPane,
	(*Model).updateResourceAction,
	(*Model).updateRollback,
	(*Model).updateUpgrade,
}

func (m *Model) updateTerminal(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return routed(m.onWindowSize(msg))
	case tea.KeyMsg:
		return routed(m.handleKeyMsg(msg))
	case tea.PasteMsg:
		return routed(m.onPaste(msg))
	case tea.MouseClickMsg:
		return routed(m.handleMouseClickMsg(msg))
	case tea.MouseMotionMsg:
		return routed(m.handleMouseMotionMsg(msg))
	case tea.MouseReleaseMsg:
		return routed(m.handleMouseReleaseMsg(msg))
	case clearCopiedStatusMsg:
		return routed(m.onClearCopiedStatus(msg))
	case clearFooterNoticeMsg:
		return routed(m.onClearFooterNotice(msg))
	case clipboard.CopyMsg:
		return routed(m.onClipboardCopy(msg))
	case model.ResourceTreeStreamMsg:
		return routed(m.onResourceTreeStream(msg))
	case treeWatchStartedMsg:
		return routed(m.onTreeWatchStarted(msg))
	case spinner.TickMsg:
		return routed(m.onSpinnerTick(msg))
	}
	return m, nil, false
}

func (m *Model) updateNavigation(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.SetViewMsg:
		return routed(m.onSetView(msg))
	case model.SetSelectedIdxMsg:
		return routed(m.onSetSelectedIdx(msg))
	case model.ResetNavigationMsg:
		return routed(m.onResetNavigation(msg))
	case model.SetSelectedAppsMsg:
		return routed(m.onSetSelectedApps(msg))
	case model.ClearAllSelectionsMsg:
		return routed(m.onClearAllSelections(msg))
	case model.SetSearchQueryMsg:
		return routed(m.onSetSearchQuery(msg))
	case model.SetActiveFilterMsg:
		return routed(m.onSetActiveFilter(msg))
	case model.SetCommandMsg:
		return routed(m.onSetCommand(msg))
	case model.ClearFiltersMsg:
		return routed(m.onClearFilters(msg))
	}
	return m, nil, false
}

func (m *Model) updateSession(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.SetAPIVersionMsg:
		return routed(m.onSetAPIVersion(msg))
	case model.SetModeMsg:
		return routed(m.onSetMode(msg))
	case model.SetAppsMsg:
		return routed(m.onSetApps(msg))
	case model.SetServerMsg:
		return routed(m.onSetServer(msg))
	case model.AuthValidationResultMsg:
		return routed(m.onAuthValidationResult(msg))
	case model.ContextSwitchResultMsg:
		return routed(m.handleContextSwitchResult(msg))
	case model.QuitMsg:
		return m, tea.Quit, true
	case model.SetInitialLoadingMsg:
		return routed(m.onSetInitialLoading(msg))
	}
	return m, nil, false
}

func (m *Model) updateWatch(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case watchStartedMsg:
		return routed(m.onWatchStarted(msg))
	case watchEndedMsg:
		return routed(m.onWatchEnded(msg))
	case watchReconnectMsg:
		return routed(m.onWatchReconnect(msg))
	case model.AppsLoadedMsg:
		return routed(m.onAppsLoaded(msg))
	case runningSyncReadMsg:
		return routed(m.onRunningSyncRead(msg))
	case model.AppsBatchUpdateMsg:
		return routed(m.onAppsBatchUpdate(msg))
	case model.StatusChangeMsg:
		return routed(m.onStatusChange(msg))
	case model.ResourceTreeLoadedMsg:
		return routed(m.onResourceTreeLoaded(msg))
	case watchScopeDebounceMsg:
		return routed(m.onWatchScopeDebounce(msg))
	}
	return m, nil, false
}

func (m *Model) updateErrors(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.StructuredErrorMsg:
		return routed(m.onStructuredError(msg))
	case model.ApiErrorMsg:
		return routed(m.onApiError(msg))
	case pauseRenderingMsg:
		return routed(m.onPauseRendering(msg))
	case resumeRenderingMsg:
		return routed(m.onResumeRendering(msg))
	case pagerDoneMsg:
		return routed(m.onPagerDone(msg))
	case deltaHintExpiredMsg:
		return routed(m.onDeltaHintExpired(msg))
	case k9sDoneMsg:
		return routed(m.onK9sDone(msg))
	case model.AuthErrorMsg:
		return routed(m.onAuthError(msg))
	case model.NavigationUpdateMsg:
		return routed(m.onNavigationUpdate(msg))
	}
	return m, nil, false
}

func (m *Model) updateOperations(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.SyncCompletedMsg:
		return routed(m.onSyncCompleted(msg))
	case model.AppDeleteRequestMsg:
		return routed(m.onAppDeleteRequest(msg))
	case model.AppDeleteSuccessMsg:
		return routed(m.onAppDeleteSuccess(msg))
	case model.AppDeleteErrorMsg:
		return routed(m.onAppDeleteError(msg))
	case model.ResourceDeleteSuccessMsg:
		return routed(m.onResourceDeleteSuccess(msg))
	case model.ResourceDeleteErrorMsg:
		return routed(m.onResourceDeleteError(msg))
	case model.ResourceSyncSuccessMsg:
		return routed(m.onResourceSyncSuccess(msg))
	case model.SyncPolicyCompletedMsg:
		return routed(m.applySyncPolicyCompleted(msg))
	case model.SyncPolicyErrorMsg:
		return routed(m.applySyncPolicyError(msg))
	case model.TerminateCompletedMsg:
		return routed(m.onTerminateCompleted(msg))
	case model.ResourceSyncErrorMsg:
		return routed(m.onResourceSyncError(msg))
	}
	return m, nil, false
}

func (m *Model) updatePruneConfirm(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.PruneReviewedMsg:
		return routed(m.onPruneReviewed(msg))
	case model.PruneConfirmCompletedMsg:
		return routed(m.onPruneConfirmCompleted(msg))
	}
	return m, nil, false
}

func (m *Model) updateBulkOperations(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.MultiSyncCompletedMsg:
		return routed(m.onMultiSyncCompleted(msg))
	case model.RefreshCompletedMsg:
		return routed(m.onRefreshCompleted(msg))
	case model.MultiRefreshCompletedMsg:
		return routed(m.onMultiRefreshCompleted(msg))
	case model.ClearRefreshFlashMsg:
		return routed(m.onClearRefreshFlash(msg))
	case model.MultiDeleteCompletedMsg:
		return routed(m.onMultiDeleteCompleted(msg))
	}
	return m, nil, false
}

func (m *Model) updateEventsPane(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.PaneFetchDueMsg:
		return routed(m.onPaneFetchDue(msg))
	case paneAgeTickMsg:
		return routed(m.onPaneAgeTick(msg))
	case paneWatchRefreshDueMsg:
		return routed(m.onPaneWatchRefreshDue(msg))
	case model.PaneRefreshDueMsg:
		return routed(m.onPaneRefreshDue(msg))
	case model.EventsLoadedMsg:
		return routed(m.onEventsLoaded(msg))
	case model.EventsErrorMsg:
		return routed(m.onEventsError(msg))
	case model.SyncStatusLoadedMsg:
		return routed(m.onSyncStatusLoaded(msg))
	case model.SyncStatusErrorMsg:
		return routed(m.onSyncStatusError(msg))
	}
	return m, nil, false
}

func (m *Model) updateResourceAction(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.ResourceActionsLoadedMsg:
		return routed(m.onResourceActionsLoaded(msg))
	case model.ResourceActionFilterDecayMsg:
		return routed(m.onResourceActionFilterDecay(msg))
	case model.ResourceActionsErrorMsg:
		return routed(m.onResourceActionsError(msg))
	case model.ResourceActionExecutedMsg:
		return routed(m.onResourceActionExecuted(msg))
	case model.ResourceActionExecuteErrorMsg:
		return routed(m.onResourceActionExecuteError(msg))
	}
	return m, nil, false
}

func (m *Model) updateRollback(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.RollbackHistoryLoadedMsg:
		return routed(m.onRollbackHistoryLoaded(msg))
	case model.RollbackMetadataLoadedMsg:
		return routed(m.onRollbackMetadataLoaded(msg))
	case model.RollbackMetadataErrorMsg:
		return routed(m.onRollbackMetadataError(msg))
	case model.RollbackExecutedMsg:
		return routed(m.onRollbackExecuted(msg))
	case rollbackMetaDueMsg:
		return m, m.handleRollbackMetaDue(msg), true
	case rollbackDiffNoChangesMsg:
		m.handleRollbackDiffNoChanges(msg)
		return m, nil, true
	}
	return m, nil, false
}

func (m *Model) updateUpgrade(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case model.UpdateCheckCompletedMsg:
		return routed(m.onUpdateCheckCompleted(msg))
	case model.UpgradeRequestedMsg:
		return m, m.handleUpgradeRequest(), true
	case model.UpgradeProgressMsg:
		return routed(m.onUpgradeProgress(msg))
	case model.UpgradeCompletedMsg:
		return routed(m.onUpgradeCompleted(msg))
	case model.ChangelogLoadedMsg:
		return routed(m.onChangelogLoaded(msg))
	}
	return m, nil, false
}

func routed(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd, bool) {
	return next, cmd, true
}
