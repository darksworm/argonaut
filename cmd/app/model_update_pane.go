package main

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) onPaneFetchDue(msg model.PaneFetchDueMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	st := m.state.Events
	if st == nil || st.LoadSeq != msg.LoadSeq || (!st.Loading && !st.DetailsLoading) {
		return m, nil
	}
	if m.paneMustWait() {
		return m, m.schedulePaneFetch(st.LoadSeq)
	}
	return m, m.paneFetchCmds()
}

func (m *Model) reloadPaneAfterRollback() tea.Cmd {
	st := m.state.Events
	if st == nil {
		return nil
	}
	m.paneLoadSeq++
	st.LoadSeq = m.paneLoadSeq
	st.Loading = st.Notice == ""
	st.DetailsLoading = true
	return tea.Batch(m.schedulePaneFetch(st.LoadSeq), m.schedulePaneRefresh(st.LoadSeq), m.schedulePaneAgeTick(st.LoadSeq))
}

func (m *Model) onPaneAgeTick(msg paneAgeTickMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch {
		return m, nil
	}
	if st := m.state.Events; st != nil && st.LoadSeq == msg.loadSeq {
		return m, m.schedulePaneAgeTick(st.LoadSeq)
	}
	return m, nil
}

func (m *Model) onPaneWatchRefreshDue(msg paneWatchRefreshDueMsg) (tea.Model, tea.Cmd) {
	if m.paneWatchRefreshArmedSeq == msg.loadSeq {
		m.paneWatchRefreshArmedSeq = 0
	}
	if msg.switchEpoch != m.switchEpoch {
		return m, nil
	}
	st := m.state.Events
	if st == nil || st.LoadSeq != msg.loadSeq || st.Loading || st.DetailsLoading {
		return m, nil
	}
	if m.paneMustWait() {
		return m, m.armPaneWatchRefresh()
	}
	return m, m.paneRefreshCmds()
}

func (m *Model) paneMustWait() bool { return m.rollbackCoversPane() || m.login.heldAuthError != nil }

func (m *Model) rollbackCoversPane() bool {
	switch m.state.Mode {
	case model.ModeRollback:
		return true
	case model.ModeCommand, model.ModeError:
		return m.state.Rollback != nil
	}
	return false
}

func (m *Model) onPaneRefreshDue(msg model.PaneRefreshDueMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	st := m.state.Events
	if st == nil || st.LoadSeq != msg.LoadSeq {
		return m, nil
	}
	if st.Loading || st.DetailsLoading || m.paneMustWait() {
		return m, m.schedulePaneRefresh(st.LoadSeq)
	}
	return m, tea.Batch(m.paneRefreshCmds(), m.schedulePaneRefresh(st.LoadSeq))
}

func (m *Model) onEventsLoaded(msg model.EventsLoadedMsg) (tea.Model, tea.Cmd) {
	st := m.eventsReplyPane(msg.SwitchEpoch, msg.Target, msg.LoadSeq)
	if st == nil {
		return m, nil
	}
	st.Loading = false
	st.Items = msg.Items
	st.LastRefreshed = m.now()
	return m, nil
}

func (m *Model) onEventsError(msg model.EventsErrorMsg) (tea.Model, tea.Cmd) {
	st := m.eventsReplyPane(msg.SwitchEpoch, msg.Target, msg.LoadSeq)
	if st == nil {
		return m, nil
	}
	st.Loading = false
	st.Error = msg.Error
	return m, nil
}

func (m *Model) eventsReplyPane(switchEpoch int, target model.EventsTarget, loadSeq int) *model.EventsState {
	if switchEpoch != m.switchEpoch {
		return nil
	}
	st := m.state.Events
	if st == nil || st.Target != target || st.LoadSeq != loadSeq {
		return nil
	}
	return st
}

func (m *Model) onSyncStatusLoaded(msg model.SyncStatusLoadedMsg) (tea.Model, tea.Cmd) {
	st := m.syncStatusReplyPane(msg.SwitchEpoch, msg.Target, msg.LoadSeq)
	if st == nil {
		return m, nil
	}
	st.DetailsLoading = false
	st.Details = msg.Details
	st.LastRefreshed = m.now()
	return m, nil
}

func (m *Model) onSyncStatusError(msg model.SyncStatusErrorMsg) (tea.Model, tea.Cmd) {
	st := m.syncStatusReplyPane(msg.SwitchEpoch, msg.Target, msg.LoadSeq)
	if st == nil {
		return m, nil
	}
	st.DetailsLoading = false
	st.DetailsError = msg.Error
	return m, nil
}

func (m *Model) syncStatusReplyPane(switchEpoch int, target model.SyncStatusTarget, loadSeq int) *model.EventsState {
	if switchEpoch != m.switchEpoch {
		return nil
	}
	st := m.state.Events
	if st == nil || st.LoadSeq != loadSeq ||
		st.Target.AppName != target.AppName || st.Target.AppNamespace != target.AppNamespace {
		return nil
	}
	return st
}

func (m *Model) onResourceActionsLoaded(msg model.ResourceActionsLoadedMsg) (tea.Model, tea.Cmd) {
	st := m.actionModalReplyState(msg.SwitchEpoch, msg.Target)
	if st == nil {
		return m, nil
	}
	actions := append([]string(nil), msg.Actions...)
	sort.SliceStable(actions, func(i, j int) bool {
		return strings.ToLower(actions[i]) < strings.ToLower(actions[j])
	})
	st.Loading = false
	st.Actions = actions
	st.SelectedIdx = 0
	st.Filter = ""
	st.FilterSeq = 0
	if len(actions) == 0 {
		st.Error = "No actions available for this resource"
	}
	return m, nil
}

func (m *Model) actionModalReplyState(switchEpoch int, target model.ResourceActionTarget) *model.ResourceActionState {
	if switchEpoch != m.switchEpoch {
		return nil
	}
	st := m.state.Modals.ResourceAction
	if st == nil || m.state.Mode != model.ModeResourceAction {
		return nil
	}
	if st.Target != target {
		return nil
	}
	return st
}

func (m *Model) onResourceActionFilterDecay(msg model.ResourceActionFilterDecayMsg) (tea.Model, tea.Cmd) {
	st := m.actionModalReplyState(msg.SwitchEpoch, msg.Target)
	if st == nil {
		return m, nil
	}
	if msg.Seq == st.FilterSeq {
		st.Filter = ""
	}
	return m, nil
}

func (m *Model) onResourceActionsError(msg model.ResourceActionsErrorMsg) (tea.Model, tea.Cmd) {
	st := m.actionModalReplyState(msg.SwitchEpoch, msg.Target)
	if st == nil {
		return m, nil
	}
	st.Loading = false
	st.Error = msg.Error
	return m, nil
}

func (m *Model) onResourceActionExecuted(msg model.ResourceActionExecutedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	m.statusService.Set(fmt.Sprintf("Ran %s on %s/%s", msg.Action, msg.Target.Kind, msg.Target.Name))
	if st := m.state.Modals.ResourceAction; st != nil && st.Target == msg.Target {
		m.state.Mode = model.ModeNormal
		m.state.Modals.ResourceAction = nil
	}
	return m, m.actionExecutedReloadTree(msg)
}

func (m *Model) actionExecutedReloadTree(msg model.ResourceActionExecutedMsg) tea.Cmd {
	if m.state.Navigation.View == model.ViewTree && msg.AppName != "" {
		appObj := m.resolveActionRefreshApp(msg)
		return m.startLoadingResourceTree(*appObj)
	}
	return nil
}

func (m *Model) onResourceActionExecuteError(msg model.ResourceActionExecuteErrorMsg) (tea.Model, tea.Cmd) {
	st := m.actionModalReplyState(msg.SwitchEpoch, msg.Target)
	if st == nil {
		return m, nil
	}
	st.Executing = false
	st.Error = msg.Error
	return m, nil
}
