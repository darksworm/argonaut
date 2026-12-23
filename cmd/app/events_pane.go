package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) resolveAppNamespace(appName string) string {
	if treeApp := m.state.UI.TreeApp; treeApp != nil && treeApp.Name == appName && treeApp.AppNamespace != nil {
		return *treeApp.AppNamespace
	}
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == appName {
			return appNamespaceOrEmpty(m.state.Apps[i].AppNamespace)
		}
	}
	return ""
}

func appNamespaceOrEmpty(ns *string) string {
	if ns != nil {
		return *ns
	}
	return ""
}

const paneFetchDebounce = 200 * time.Millisecond

func (m *Model) eventsAutoOpenEnabled() bool {
	if m.eventsAutoOpenOverride != nil {
		return *m.eventsAutoOpenOverride
	}
	return m.config.IsEventsAutoOpenEnabled()
}

func (m *Model) canAutoOpenPane() bool {
	return m.state.Navigation.View == model.ViewTree && m.state.Events == nil &&
		m.treeView != nil && m.treeView.VisibleCount() > 0
}

func (m *Model) eventsTargetForSelection() (model.EventsTarget, string, *model.ResourceStatusSummary) {
	appName := m.treeView.SelectedNodeApp()
	target := model.EventsTarget{AppName: appName, AppNamespace: appNamespaceOrEmpty(m.shownTreeAppNamespace(appName))}
	if detail, ok := m.treeView.SelectedResourceDetail(); ok {
		target.Resource = model.EventsResource{
			Kind:      detail.Kind,
			Namespace: detail.Namespace,
			Name:      detail.Name,
			UID:       detail.UID,
		}
		status := &model.ResourceStatusSummary{
			Health:        detail.Health,
			Sync:          detail.Status,
			HealthMessage: detail.HealthMessage,
			CreatedAt:     detail.CreatedAt,
		}
		if detail.UID == "" {
			return target, "No events: resource does not exist in the cluster.", status
		}
		return target, "", status
	}
	return target, "", nil
}

func (m *Model) schedulePaneRefresh(loadSeq int) tea.Cmd {
	interval := m.config.GetEventsRefreshInterval()
	if interval <= 0 {
		return nil
	}
	epoch := m.switchEpoch
	return tea.Tick(interval, func(time.Time) tea.Msg {
		return model.PaneRefreshDueMsg{SwitchEpoch: epoch, LoadSeq: loadSeq}
	})
}

func (m *Model) paneCanFetch() bool {
	return m.state.Events != nil && m.state.Events.Target.AppName != ""
}

func (m *Model) paneRefreshCmds() tea.Cmd {
	st := m.state.Events
	if !m.paneCanFetch() {
		return nil
	}
	cmds := []tea.Cmd{m.loadSyncStatus(model.SyncStatusTarget{
		AppName:      st.Target.AppName,
		AppNamespace: st.Target.AppNamespace,
	}, st.LoadSeq)}
	if st.Notice == "" {
		cmds = append(cmds, m.loadEvents(st.Target, st.LoadSeq))
	}
	return tea.Batch(cmds...)
}

const paneWatchRefreshDebounce = time.Second

type paneWatchRefreshDueMsg struct {
	switchEpoch int
	loadSeq     int
}

func (m *Model) paneShowsApp(app model.App) bool {
	st := m.state.Events
	if st == nil || app.Name != st.Target.AppName {
		return false
	}
	ns := ""
	if app.AppNamespace != nil {
		ns = *app.AppNamespace
	}
	return ns == st.Target.AppNamespace
}

func (m *Model) armPaneWatchRefresh() tea.Cmd {
	st := m.state.Events
	if st == nil || m.paneWatchRefreshArmedSeq == st.LoadSeq {
		return nil
	}
	m.paneWatchRefreshArmedSeq = st.LoadSeq
	epoch := m.switchEpoch
	seq := st.LoadSeq
	return tea.Tick(paneWatchRefreshDebounce, func(time.Time) tea.Msg {
		return paneWatchRefreshDueMsg{switchEpoch: epoch, loadSeq: seq}
	})
}

type paneAgeTickMsg struct {
	switchEpoch int
	loadSeq     int
}

func (m *Model) schedulePaneAgeTick(loadSeq int) tea.Cmd {
	if m.config.GetEventsRefreshInterval() <= 0 {
		return nil
	}
	epoch := m.switchEpoch
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return paneAgeTickMsg{switchEpoch: epoch, loadSeq: loadSeq}
	})
}

func (m *Model) schedulePaneFetch(loadSeq int) tea.Cmd {
	epoch := m.switchEpoch
	return tea.Tick(paneFetchDebounce, func(time.Time) tea.Msg {
		return model.PaneFetchDueMsg{SwitchEpoch: epoch, LoadSeq: loadSeq}
	})
}

func (m *Model) retargetOpenPane() tea.Cmd {
	prev := m.state.Events
	if prev == nil || m.treeView == nil {
		return nil
	}
	target, notice, resourceStatus := m.eventsTargetForSelection()
	if target == prev.Target {
		return nil
	}
	m.paneLoadSeq++
	st := &model.EventsState{
		Target:         target,
		Notice:         notice,
		Loading:        notice == "",
		DetailsLoading: true,
		ResourceStatus: resourceStatus,
		LoadSeq:        m.paneLoadSeq,
	}
	carryPaneDetails(prev, st)
	m.state.Events = st
	if !st.Loading && !st.DetailsLoading {
		return tea.Batch(m.schedulePaneRefresh(m.paneLoadSeq), m.schedulePaneAgeTick(m.paneLoadSeq))
	}
	return tea.Batch(m.schedulePaneFetch(m.paneLoadSeq), m.schedulePaneRefresh(m.paneLoadSeq), m.schedulePaneAgeTick(m.paneLoadSeq))
}

func (m *Model) retargetPaneAfterTreeChange() tea.Cmd {
	st := m.state.Events
	waitsForTheTreeApp := st != nil && st.Target.AppName == "" && m.state.UI.TreeApp != nil
	if waitsForTheTreeApp {
		return nil
	}
	return m.retargetOpenPane()
}

func carryPaneDetails(prev, st *model.EventsState) {
	if prev.Target.AppName == st.Target.AppName && prev.Target.AppNamespace == st.Target.AppNamespace &&
		!prev.DetailsLoading && prev.DetailsError == "" {
		st.Details = prev.Details
		st.DetailsLoading = false
	}
}

func (m *Model) closePane() {
	m.state.Events = nil
}

func (m *Model) handleShowEvents() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View != model.ViewTree || m.treeView == nil {
		return m, nil
	}
	target, notice, resourceStatus := m.eventsTargetForSelection()
	m.paneLoadSeq++
	m.state.Events = &model.EventsState{
		Target:         target,
		Notice:         notice,
		Loading:        notice == "",
		DetailsLoading: true,
		ResourceStatus: resourceStatus,
		LoadSeq:        m.paneLoadSeq,
	}
	return m, tea.Batch(m.paneFetchCmds(), m.schedulePaneRefresh(m.paneLoadSeq), m.schedulePaneAgeTick(m.paneLoadSeq))
}

func (m *Model) paneFetchCmds() tea.Cmd {
	st := m.state.Events
	if !m.paneCanFetch() {
		return nil
	}
	var cmds []tea.Cmd
	if st.Loading {
		cmds = append(cmds, m.loadEvents(st.Target, st.LoadSeq))
	}
	if st.DetailsLoading {
		cmds = append(cmds, m.loadSyncStatus(model.SyncStatusTarget{
			AppName:      st.Target.AppName,
			AppNamespace: st.Target.AppNamespace,
		}, st.LoadSeq))
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}
