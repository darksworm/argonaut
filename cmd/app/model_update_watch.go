package main

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

func (m *Model) onWatchStarted(msg watchStartedMsg) (tea.Model, tea.Cmd) {
	if m.watchStartIsStale(msg) {
		return m, nil
	}

	m.cleanupAppWatcher()

	m.watchGeneration = msg.generation
	m.watchScopeProjects = append([]string(nil), msg.scopeProjects...)

	// Store cleanup function for scoped watch restarts (Phase 4)
	m.watchCleanup = msg.cleanup

	forwarder := m.newAppWatchForwarder(msg)

	cblog.With("component", "watch").Debug("watchStartedMsg: setting up watch channel forwarding",
		"generation", m.watchGeneration)
	go forwarder.run()
	return m, m.consumeWatchEvents()
}

func (m *Model) watchStartIsStale(msg watchStartedMsg) bool {
	if msg.startSequenceNum == m.watchStartSequence {
		return false
	}
	cblog.With("component", "watch").Debug("watchStartedMsg: ignoring stale start",
		"msg_start_seq", msg.startSequenceNum,
		"current_start_seq", m.watchStartSequence)
	if msg.cleanup != nil {
		msg.cleanup()
	}
	return true
}

type appWatchForwarder struct {
	eventChan      <-chan services.ArgoApiEvent
	outCh          chan<- services.ArgoApiEvent
	stopForwarding <-chan struct{}
	done           chan struct{}
	streamEnded    *atomic.Bool
	eventCount     int
}

func (m *Model) newAppWatchForwarder(msg watchStartedMsg) *appWatchForwarder {
	outCh := make(chan services.ArgoApiEvent, 100)
	done := make(chan struct{})
	streamEnded := new(atomic.Bool)
	m.watchChan = outCh
	m.watchDone = done
	m.watchStreamEnded = streamEnded
	stopForwarding := make(chan struct{})
	m.appWatchCleanup = appWatchStopper(stopForwarding, msg.cleanup)
	return &appWatchForwarder{
		eventChan:      msg.eventChan,
		outCh:          outCh,
		stopForwarding: stopForwarding,
		done:           done,
		streamEnded:    streamEnded,
	}
}

func appWatchStopper(stopForwarding chan struct{}, upstreamCleanup func()) func() {
	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			close(stopForwarding)
		})
		if upstreamCleanup != nil {
			upstreamCleanup()
		}
	}
}

func (f *appWatchForwarder) run() {
	defer close(f.done)
	cblog.With("component", "watch").Debug("watchStartedMsg: goroutine started")
	for {
		if !f.forwardNext() {
			return
		}
	}
}

func (f *appWatchForwarder) forwardNext() bool {
	select {
	case <-f.stopForwarding:
		cblog.With("component", "watch").Debug("watchStartedMsg: stop signal received")
		return false
	case ev, ok := <-f.eventChan:
		if !ok {
			cblog.With("component", "watch").Debug("watchStartedMsg: eventChan closed")
			f.streamEnded.Store(true)
			return false
		}
		return f.deliver(ev)
	}
}

func (f *appWatchForwarder) deliver(ev services.ArgoApiEvent) bool {
	f.eventCount++
	cblog.With("component", "watch").Debug("watchStartedMsg: forwarding event",
		"event_number", f.eventCount,
		"type", ev.Type)
	select {
	case f.outCh <- ev:
		return true
	case <-f.stopForwarding:
		cblog.With("component", "watch").Debug("watchStartedMsg: stop while forwarding event")
		return false
	}
}

func (m *Model) onWatchEnded(msg watchEndedMsg) (tea.Model, tea.Cmd) {
	// Only the still-current watch's end warrants a reconnect; ends of
	// superseded or other-context streams are expected and ignored.
	if msg.switchEpoch != m.switchEpoch || msg.startSequenceNum != m.watchStartSequence {
		return m, nil
	}
	cblog.With("component", "watch").Info("watch stream ended, scheduling reconnect",
		"delay", watchReconnectDelay)
	return m, tea.Tick(watchReconnectDelay, func(time.Time) tea.Msg {
		return watchReconnectMsg(msg)
	})
}

func (m *Model) onWatchReconnect(msg watchReconnectMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch || msg.startSequenceNum != m.watchStartSequence {
		return m, nil
	}
	return m, m.startWatchingApplications()
}

func (m *Model) onAppsLoaded(msg model.AppsLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		cblog.With("component", "model").Debug("AppsLoadedMsg: ignoring stale epoch",
			"msg_epoch", msg.SwitchEpoch, "current_epoch", m.switchEpoch)
		return m, nil
	}
	m.applyAppsLoaded(msg)

	targetMode := m.modeAfterAppsLoad()

	// Only start watching if we haven't already started
	// (watchChan is set when watch starts)
	if m.watchChan == nil {
		cblog.With("component", "model").Info("Starting watch as watchChan is nil")
		return m, tea.Batch(
			func() tea.Msg { return model.SetModeMsg{Mode: targetMode} },
			m.startWatchingApplications(),
		)
	}
	// Watch is already running — the batch handler maintains the chain.
	// Do NOT call consumeWatchEvents() here to avoid duplicate consumers.
	return m, func() tea.Msg { return model.SetModeMsg{Mode: targetMode} }
}

func (m *Model) applyAppsLoaded(msg model.AppsLoadedMsg) {
	cblog.With("component", "model").Info("AppsLoadedMsg received",
		"apps_count", len(msg.Apps),
		"watchChan_nil", m.watchChan == nil,
		"resourceVersion", msg.ResourceVersion)
	m.state.Apps = msg.Apps
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	// Store resource version for watch coordination
	if msg.ResourceVersion != "" {
		m.lastResourceVersion = msg.ResourceVersion
	}
	m.state.Modals.InitialLoading = false

	m.validateDefaultViewScope()
}

type appsBatchResult struct {
	deletesApplied int
	paneAppTouched bool
}

func (m *Model) onAppsBatchUpdate(msg model.AppsBatchUpdateMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		cblog.With("component", "model").Debug("AppsBatchUpdateMsg: ignoring stale epoch",
			"msg_epoch", msg.SwitchEpoch, "current_epoch", m.switchEpoch)
		return m, nil
	}
	var result appsBatchResult
	// Preferred path: apply ordered operations to preserve stream semantics.
	if len(msg.Operations) > 0 {
		result = m.applyAppsBatchOperations(msg.Operations)
	} else {
		// Backward-compatible fallback for older/non-ordered producers.
		result = m.applyAppsBatchFallback(msg)
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	if result.deletesApplied > 0 {
		m.clampAppsBatchSelection()
	}
	cblog.With("component", "watch").Debug("AppsBatchUpdateMsg processed",
		"updates", len(msg.Updates),
		"deletes", len(msg.Deletes),
		"total_apps", len(m.state.Apps),
		"batch_gen", msg.Generation,
		"current_gen", m.watchGeneration)
	return m, m.appsBatchCmds(msg, result)
}

func (m *Model) applyAppsBatchOperations(operations []model.AppBatchOperation) appsBatchResult {
	var result appsBatchResult
	for _, op := range operations {
		m.applyAppsBatchOperation(op, &result)
	}
	return result
}

func (m *Model) applyAppsBatchOperation(op model.AppBatchOperation, result *appsBatchResult) {
	switch op.Type {
	case model.AppBatchOperationUpdate:
		if op.Update != nil {
			m.applyBatchAppUpdate(*op.Update)
			result.paneAppTouched = result.paneAppTouched || m.paneShowsApp(op.Update.App)
		}
	case model.AppBatchOperationDelete:
		if op.Delete != nil && m.applyBatchAppDelete(*op.Delete) {
			result.deletesApplied++
		}
	}
}

func (m *Model) applyAppsBatchFallback(msg model.AppsBatchUpdateMsg) appsBatchResult {
	var result appsBatchResult
	for _, upd := range msg.Updates {
		m.applyBatchAppUpdate(upd)
		result.paneAppTouched = result.paneAppTouched || m.paneShowsApp(upd.App)
	}
	for _, del := range msg.Deletes {
		if m.applyBatchAppDelete(del) {
			result.deletesApplied++
		}
	}
	return result
}

func (m *Model) clampAppsBatchSelection() {
	visibleItems := m.getVisibleItemsForCurrentView()
	if m.state.Navigation.SelectedIdx >= len(visibleItems) && len(visibleItems) > 0 {
		m.state.Navigation.SelectedIdx = len(visibleItems) - 1
	}
}

func (m *Model) appsBatchCmds(msg model.AppsBatchUpdateMsg, result appsBatchResult) tea.Cmd {
	// Only continue the watch chain if this batch is from the current generation;
	// stale batches from a pre-restart watch must not spawn duplicate consumers.
	var cmds []tea.Cmd
	if msg.Generation == m.watchGeneration {
		cmds = append(cmds, m.consumeWatchEvents())
	}
	if result.paneAppTouched {
		cmds = append(cmds, m.armPaneWatchRefresh())
	}
	if msg.Immediate != nil {
		imm := msg.Immediate
		cmds = append(cmds, func() tea.Msg { return imm })
	}
	return tea.Batch(cmds...)
}

func (m *Model) onStatusChange(msg model.StatusChangeMsg) (tea.Model, tea.Cmd) {
	// Now safe to log since we're using file logging
	m.statusService.Set(msg.Status)

	if (msg.Status == "No diffs" || msg.Status == "No differences") && m.state.Diff != nil {
		m.state.Diff.Loading = false
	}

	return m, nil
}

func (m *Model) onResourceTreeLoaded(msg model.ResourceTreeLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if m.treeView != nil && len(msg.TreeJSON) > 0 {
		m.applyTreeLoaded(msg)
	}
	m.treeLoading = false
	if cmd, completed := m.completeTreeLoadedPaneTarget(msg); completed {
		return m, cmd
	}
	// The pane is part of the tree view: open it over the first loaded
	// tree unless the user configured it away (or it is already open)
	if m.canAutoOpenPane() && m.eventsAutoOpenEnabled() {
		_, cmd := m.handleShowEvents()
		return m, cmd
	}
	return m, nil
}

func (m *Model) applyTreeLoaded(msg model.ResourceTreeLoadedMsg) {
	var tree api.ResourceTree
	if err := json.Unmarshal(msg.TreeJSON, &tree); err == nil {
		m.updateTreeLoadedView(msg, &tree)
	}
	m.state.Navigation.SelectedIdx = 0
	m.statusService.Set("Tree loaded")
}

func (m *Model) updateTreeLoadedView(msg model.ResourceTreeLoadedMsg, tree *api.ResourceTree) {
	// Use the loaded app's own namespace (ADR-0004). A multi-app
	// tree has no UI.TreeApp, so the tree-scoped fallback would
	// pick the first same-named app instead.
	appNamespace := msg.AppNamespace
	if appNamespace == "" {
		appNamespace = m.resolveAppNamespace(msg.AppName)
	}
	m.treeView.SetAppMeta(msg.AppName, msg.Health, msg.Sync)
	m.treeView.SetAppNamespace(msg.AppName, appNamespace)
	m.treeView.UpsertAppTree(msg.AppName, tree)
	if app := m.findAppByNameAndNamespace(msg.AppName, appNamespace); app != nil {
		m.treeView.SetAppSyncSummary(msg.AppName, app.SyncOp)
	}
	m.applyTreeLoadedResourceStatuses(msg)
	m.treeView.SetSort(m.state.UI.Sort)
}

func (m *Model) applyTreeLoadedResourceStatuses(msg model.ResourceTreeLoadedMsg) {
	if len(msg.ResourcesJSON) == 0 {
		return
	}
	var resources []api.ResourceStatus
	if json.Unmarshal(msg.ResourcesJSON, &resources) == nil {
		m.treeView.SetResourceStatuses(msg.AppName, resources)
	}
}

func (m *Model) completeTreeLoadedPaneTarget(msg model.ResourceTreeLoadedMsg) (tea.Cmd, bool) {
	// The pane can be opened while the tree is still loading, before its
	// target has an application name. Only the completion for the current
	// single-app tree may complete that pending target: concurrent loads can
	// finish out of order, including same-named apps in other namespaces.
	if st := m.state.Events; st != nil && st.Target.AppName == "" {
		treeApp := m.state.UI.TreeApp
		treeAppNamespace := ""
		if treeApp != nil && treeApp.AppNamespace != nil {
			treeAppNamespace = *treeApp.AppNamespace
		}
		if treeApp != nil && treeApp.Name == msg.AppName && treeAppNamespace == msg.AppNamespace {
			st.Target.AppName = msg.AppName
			st.Target.AppNamespace = msg.AppNamespace
			return m.paneFetchCmds(), true
		}
	}
	return nil, false
}
