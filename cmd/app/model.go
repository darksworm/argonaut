package main

import (
	"encoding/json"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/autocomplete"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
	"github.com/darksworm/argonaut/pkg/tui/listnav"
	"github.com/darksworm/argonaut/pkg/tui/selection"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// Model represents the main Bubbletea model containing all application state
type Model struct {
	// Core application state
	state *model.AppState

	// Services
	argoService       services.ArgoApiService
	navigationService services.NavigationService
	statusService     services.StatusService
	updateService     services.UpdateService

	// Configuration
	config *config.ArgonautConfig

	// Interactive input components using bubbles
	inputComponents *InputComponentState

	// Autocomplete engine for command suggestions
	autocompleteEngine *autocomplete.AutocompleteEngine

	// Internal flags
	ready bool
	err   error

	// Time source for relative timestamps; overridable for deterministic tests
	now func() time.Time

	// The session's username (from userinfo), for "you" in event displays
	currentUsername string

	// eventsAutoOpenOverride is the session-scoped ":events on|off" choice;
	// nil follows the config default
	eventsAutoOpenOverride *bool

	// Monotonic counter identifying each side-pane fetch; a reopened pane
	// shares epoch and target with the load it superseded, so this is what
	// gates late completions (see EventsState.LoadSeq)
	paneLoadSeq int

	// syncPolicySaveSeq identifies each sync-policy save. A reopened dialog
	// starts at zero, so a late completion cannot close the new one
	syncPolicySaveSeq int

	// Last SaveSeq written into the apps list for each app and namespace.
	// A later completion from an older save must not overwrite a newer one
	syncPolicyAppliedSeq map[syncPolicyAppKey]int

	// Watch updates that changed an app's sync policy, per name and namespace
	syncPolicyWatchSeq map[syncPolicyAppKey]int

	// Watch count per app when that SaveSeq started. A later watch keeps its
	// observed policy instead of the save's Applied values
	syncPolicyIssuedAtWatch map[syncPolicyIssueKey]int

	// Per-app write locks shared by in-flight sync-policy saves
	syncPolicyLocks *syncPolicyTargetLocks

	// LoadSeq of the pane load a watch-triggered refresh tick is in flight
	// for (0 = none); absorbs the rest of the watch burst into that one
	// tick. Scoped to the load so a retarget lets the new load arm its own
	// tick while the stale one dies on its seq check.
	paneWatchRefreshArmedSeq int

	// Watch channel for Argo events
	watchChan chan services.ArgoApiEvent
	// Closed when the current app watch forwarder stops.
	watchDone chan struct{}
	// True when the current watch forwarder stopped because the upstream
	// stream ended (as opposed to an intentional stop via cleanup).
	watchStreamEnded *atomic.Bool
	// Cleanup callback for active applications watcher
	appWatchCleanup func()

	// Watch cleanup function for stopping the current watch stream
	watchCleanup func()

	// Watch generation counter — incremented on each watch restart to prevent
	// stale batch handlers from spawning duplicate consumers
	watchGeneration int

	// Current project scope the watch stream is filtered by (nil = unfiltered).
	// Compared with SelectionState.ScopeProjects to detect when a restart is needed.
	watchScopeProjects []string

	// Debounce version counter for scope changes (prevents thrashing during rapid navigation)
	scopeVersion int

	// Monotonic sequence for start-watch attempts; guards against late/stale starts.
	watchStartSequence int

	// Resource version from last list call (for watch coordination)
	lastResourceVersion string

	// bubbles spinner for loading
	spinner spinner.Model

	// bubbles tables for all views
	appsTable       table.Model
	clustersTable   table.Model
	namespacesTable table.Model
	projectsTable   table.Model

	// Bubble Tea program reference for terminal hand-off (pager integration)
	program *tea.Program
	inPager bool

	// Delta install tip shown in the status bar after a diff (see delta_hint.go)
	deltaHint        string
	deltaHintShownAt time.Time
	deltaHintOffered bool
	diffToolLabel    string // help-screen diff tool name, cached per help opening

	// Tree view component
	treeView *treeview.TreeView

	// Tree watch internal channel delivery
	treeStream     chan model.ResourceTreeStreamMsg
	treeStreamDone chan struct{}

	// Tree loading overlay state
	treeLoading bool

	// List navigators for all scrollable lists
	listNav     *listnav.ListNavigator // Main list (apps, clusters, namespaces, projects)
	treeNav     *listnav.ListNavigator // Tree view
	themeNav    *listnav.ListNavigator // Theme selection modal
	rollbackNav *listnav.ListNavigator // Rollback history modal

	// rollbackWatchApp marks a tree session opened by a rollback with watch:
	// esc there reopens the app's deployment history instead of just leaving
	rollbackWatchApp *model.TreeAppInfo

	// Cleanup callbacks for active tree watchers
	treeWatchCleanups []func()

	// Debug: render counter
	renderCount int

	// Theme selection helpers
	themeOptions []themeOption

	// k9s context selection state
	k9sContextOptions   []string // Available kubeconfig contexts
	k9sContextSelected  int      // Selected index in context list
	k9sPendingKind      string   // Resource kind to open in k9s
	k9sPendingNamespace string   // Resource namespace to open in k9s
	k9sPendingName      string   // Resource name to filter in k9s

	// Text selection state for mouse-based copy
	selection *selection.Selection

	// Last rendered content (plain text, for selection extraction)
	lastRenderedLines []string

	// Pending default_view scope to validate after apps load
	pendingDefaultViewScope *defaultViewScope

	// Context switching state
	argoConfigPath     string // Path to ArgoCD CLI config (for re-reads on switch)
	currentContextName string // Active ArgoCD context name
	switchEpoch        int    // Incremented on each context switch; captured by async closures
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	// Terminal/System messages
	case tea.WindowSizeMsg:
		return m.onWindowSize(msg)

	case tea.KeyMsg:
		return m.handleKeyMsg(msg)

	case tea.PasteMsg:
		return m.onPaste(msg)

	case tea.MouseClickMsg:
		return m.handleMouseClickMsg(msg)

	case tea.MouseMotionMsg:
		return m.handleMouseMotionMsg(msg)

	case tea.MouseReleaseMsg:
		return m.handleMouseReleaseMsg(msg)

	case clearCopiedStatusMsg:
		return m.onClearCopiedStatus(msg)

	case clearFooterNoticeMsg:
		return m.onClearFooterNotice(msg)

	case clipboard.CopyMsg:
		return m.onClipboardCopy(msg)

	// Tree stream messages from watcher goroutine
	case model.ResourceTreeStreamMsg:
		return m.onResourceTreeStream(msg)

	// Tree watch started (store cleanup)
	case treeWatchStartedMsg:
		return m.onTreeWatchStarted(msg)

		// Spinner messages
	case spinner.TickMsg:
		return m.onSpinnerTick(msg)

	// Navigation messages
	case model.SetViewMsg:
		return m.onSetView(msg)

	case model.SetSelectedIdxMsg:
		return m.onSetSelectedIdx(msg)

	case model.ResetNavigationMsg:
		return m.onResetNavigation(msg)

	// Selection messages
	case model.SetSelectedAppsMsg:
		return m.onSetSelectedApps(msg)

	case model.ClearAllSelectionsMsg:
		return m.onClearAllSelections(msg)

	// UI messages
	case model.SetSearchQueryMsg:
		return m.onSetSearchQuery(msg)

	case model.SetActiveFilterMsg:
		return m.onSetActiveFilter(msg)

	case model.SetCommandMsg:
		return m.onSetCommand(msg)

	case model.ClearFiltersMsg:
		return m.onClearFilters(msg)

	case model.SetAPIVersionMsg:
		return m.onSetAPIVersion(msg)

		// Mode messages
	case model.SetModeMsg:
		return m.onSetMode(msg)

	// Data messages
	case model.SetAppsMsg:
		return m.onSetApps(msg)

	case model.SetServerMsg:
		return m.onSetServer(msg)

	case watchStartedMsg:
		return m.onWatchStarted(msg)

	case watchEndedMsg:
		return m.onWatchEnded(msg)

	case watchReconnectMsg:
		return m.onWatchReconnect(msg)

	// API Event messages
	case model.AppsLoadedMsg:
		return m.onAppsLoaded(msg)

	case model.AppsBatchUpdateMsg:
		return m.onAppsBatchUpdate(msg)

	case model.StatusChangeMsg:
		return m.onStatusChange(msg)

	case model.ResourceTreeLoadedMsg:
		return m.onResourceTreeLoaded(msg)

	case model.StructuredErrorMsg:
		return m.onStructuredError(msg)

	case model.ApiErrorMsg:
		return m.onApiError(msg)

	case pauseRenderingMsg:
		return m.onPauseRendering(msg)

	case resumeRenderingMsg:
		return m.onResumeRendering(msg)

	case pagerDoneMsg:
		return m.onPagerDone(msg)

	case deltaHintExpiredMsg:
		return m.onDeltaHintExpired(msg)

	case k9sDoneMsg:
		return m.onK9sDone(msg)

	case model.AuthErrorMsg:
		return m.onAuthError(msg)

	case model.NavigationUpdateMsg:
		return m.onNavigationUpdate(msg)

	case watchScopeDebounceMsg:
		return m.onWatchScopeDebounce(msg)

	case model.SyncCompletedMsg:
		return m.onSyncCompleted(msg)

	case model.AppDeleteRequestMsg:
		return m.onAppDeleteRequest(msg)

	case model.AppDeleteSuccessMsg:
		return m.onAppDeleteSuccess(msg)

	case model.AppDeleteErrorMsg:
		return m.onAppDeleteError(msg)

	case model.ResourceDeleteSuccessMsg:
		return m.onResourceDeleteSuccess(msg)

	case model.ResourceDeleteErrorMsg:
		return m.onResourceDeleteError(msg)

	case model.ResourceSyncSuccessMsg:
		return m.onResourceSyncSuccess(msg)

	case model.SyncPolicyCompletedMsg:
		return m.applySyncPolicyCompleted(msg)

	case model.SyncPolicyErrorMsg:
		return m.applySyncPolicyError(msg)

	case model.TerminateCompletedMsg:
		return m.onTerminateCompleted(msg)

	case model.ResourceSyncErrorMsg:
		return m.onResourceSyncError(msg)

	case model.PaneFetchDueMsg:
		return m.onPaneFetchDue(msg)

	case paneAgeTickMsg:
		return m.onPaneAgeTick(msg)

	case paneWatchRefreshDueMsg:
		return m.onPaneWatchRefreshDue(msg)

	case model.PaneRefreshDueMsg:
		return m.onPaneRefreshDue(msg)

	case model.EventsLoadedMsg:
		return m.onEventsLoaded(msg)

	case model.EventsErrorMsg:
		return m.onEventsError(msg)

	case model.SyncStatusLoadedMsg:
		return m.onSyncStatusLoaded(msg)

	case model.SyncStatusErrorMsg:
		return m.onSyncStatusError(msg)

	case model.ResourceActionsLoadedMsg:
		return m.onResourceActionsLoaded(msg)

	case model.ResourceActionFilterDecayMsg:
		return m.onResourceActionFilterDecay(msg)

	case model.ResourceActionsErrorMsg:
		return m.onResourceActionsError(msg)

	case model.ResourceActionExecutedMsg:
		return m.onResourceActionExecuted(msg)

	case model.ResourceActionExecuteErrorMsg:
		return m.onResourceActionExecuteError(msg)

	case model.MultiSyncCompletedMsg:
		return m.onMultiSyncCompleted(msg)

	case model.RefreshCompletedMsg:
		return m.onRefreshCompleted(msg)

	case model.MultiRefreshCompletedMsg:
		return m.onMultiRefreshCompleted(msg)

	case model.ClearRefreshFlashMsg:
		return m.onClearRefreshFlash(msg)

	case model.MultiDeleteCompletedMsg:
		return m.onMultiDeleteCompleted(msg)

	case model.RollbackHistoryLoadedMsg:
		return m.onRollbackHistoryLoaded(msg)

	case model.RollbackMetadataLoadedMsg:
		return m.onRollbackMetadataLoaded(msg)

	case model.RollbackMetadataErrorMsg:
		return m.onRollbackMetadataError(msg)

	case model.RollbackExecutedMsg:
		return m.onRollbackExecuted(msg)

	case rollbackMetaDueMsg:
		return m, m.handleRollbackMetaDue(msg)

	case rollbackDiffNoChangesMsg:
		m.handleRollbackDiffNoChanges(msg)
		return m, nil

	case model.AuthValidationResultMsg:
		return m.onAuthValidationResult(msg)

	case model.ContextSwitchResultMsg:
		return m.handleContextSwitchResult(msg)

	case model.QuitMsg:
		return m, tea.Quit

	case model.SetInitialLoadingMsg:
		return m.onSetInitialLoading(msg)

	case model.UpdateCheckCompletedMsg:
		return m.onUpdateCheckCompleted(msg)

	case model.UpgradeRequestedMsg:
		return m, m.handleUpgradeRequest()

	case model.UpgradeProgressMsg:
		return m.onUpgradeProgress(msg)

	case model.UpgradeCompletedMsg:
		return m.onUpgradeCompleted(msg)

	case model.ChangelogLoadedMsg:
		return m.onChangelogLoaded(msg)
	}

	return m, nil
}

func (m *Model) applyBatchAppUpdate(upd model.AppUpdatedMsg) {
	var previous model.App
	i := m.watchAppIndex(upd.App.Name, upd.App.AppNamespace)
	found := i >= 0
	if found {
		previous = m.state.Apps[i]
		m.state.Apps[i] = upd.App
	} else {
		m.state.Apps = append(m.state.Apps, upd.App)
	}
	if !found || autoSyncFieldsDiffer(previous, upd.App) {
		m.noteSyncPolicyWatch(upd.App)
	}
	// Update tree view sync statuses, only for the app the tree shows: the
	// tree is keyed by name, so a same-named app elsewhere would overwrite it
	if m.treeView != nil && m.state.Navigation.View == model.ViewTree && m.treeShowsApp(upd.App) {
		if len(upd.ResourcesJSON) > 0 {
			var resources []api.ResourceStatus
			if json.Unmarshal(upd.ResourcesJSON, &resources) == nil {
				m.treeView.SetResourceStatuses(upd.App.Name, resources)
			}
		}
		// The watch delivers full apps, so the summary line updates for free
		m.treeView.SetAppSyncSummary(upd.App.Name, upd.App.SyncOp)
	}
}

// watchAppIndex returns the index in m.state.Apps of the app identified by
// (name, appNamespace), or -1 (ADR-0004). NameToIndex holds one index per
// name, so a hit counts only when the namespace matches too; otherwise the
// linear scan finds the right row among same-named apps (and covers an index
// gone stale during in-batch mutations).
func (m *Model) watchAppIndex(name string, appNamespace *string) int {
	if idx := m.state.Index; idx != nil {
		if i, ok := idx.NameToIndex[name]; ok && i < len(m.state.Apps) &&
			m.state.Apps[i].Name == name && sameAppNamespace(m.state.Apps[i].AppNamespace, appNamespace) {
			return i
		}
	}
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == name && sameAppNamespace(m.state.Apps[i].AppNamespace, appNamespace) {
			return i
		}
	}
	return -1
}

// treeShowsApp reports whether the open tree shows this app, matched by
// (Name, AppNamespace) per ADR-0004. A single-app tree is UI.TreeApp; a
// multi-app tree knows the namespace each app root was loaded from.
func (m *Model) treeShowsApp(app model.App) bool {
	if treeApp := m.state.UI.TreeApp; treeApp != nil {
		return treeApp.Name == app.Name && sameAppNamespace(treeApp.AppNamespace, app.AppNamespace)
	}
	if m.treeView == nil {
		return false
	}
	ns, ok := m.treeView.AppNamespace(app.Name)
	return ok && sameAppNamespace(&ns, app.AppNamespace)
}

// newTreeView builds a fresh TreeView carrying the session-wide view state
// (theme, size) that every tree rebuild must preserve.
func (m *Model) newTreeView() *treeview.TreeView {
	tv := treeview.NewTreeView(0, 0)
	tv.ApplyTheme(currentPalette)
	tv.SetSize(m.contentInnerWidth(), m.state.Terminal.Rows)
	return tv
}

// setTreeApp atomically stores all relevant info about the app being shown in
// the tree view. Always use this instead of assigning UI.TreeApp fields directly,
// so that adding new fields only requires updating this one function.

// equalStrPtr reports whether two optional strings hold the same value.
func equalStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// switchToAppTreeWatch swaps to the tree view watching the given app (after
// a sync or rollback with watch enabled). It saves a return point for esc —
// unless the tree already shows this app, where a duplicate entry would make
// the first esc "return" to the same view.
func (m *Model) switchToAppTreeWatch(appName string, appNamespace *string) tea.Cmd {
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	// Use the namespace to avoid ambiguity when multiple apps share a name
	ns := ""
	if appNamespace != nil {
		ns = *appNamespace
	}
	appObj := model.App{Name: appName, AppNamespace: appNamespace}
	if found := m.findAppByNameAndNamespace(appName, ns); found != nil {
		appObj = *found
	}
	alreadyOnThisTree := m.state.Navigation.View == model.ViewTree &&
		m.state.UI.TreeApp != nil && m.state.UI.TreeApp.Name == appName &&
		equalStrPtr(m.state.UI.TreeApp.AppNamespace, appNamespace)
	if !alreadyOnThisTree {
		m.state.SaveNavigationState()
	}
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(appObj)
	m.treeLoading = true
	return tea.Batch(m.startLoadingResourceTree(appObj), m.startWatchingResourceTree(appObj), m.consumeTreeEvent())
}

func (m *Model) setTreeApp(app model.App) {
	// A new tree session is not a rollback watch (the rollback flow re-marks
	// itself right after switching)
	m.rollbackWatchApp = nil
	m.state.UI.TreeApp = &model.TreeAppInfo{
		Name:          app.Name,
		AppNamespace:  app.AppNamespace,
		DestNamespace: app.Namespace,
		Project:       app.Project,
	}
}

// clearTreeApp clears all tree-app state. Always use this instead of nil-ing
// individual fields.
func (m *Model) clearTreeApp() {
	m.state.UI.TreeApp = nil
}

// resolveActionRefreshApp finds the App entry in m.state.Apps that the post-
// execute tree refresh should reload. It matches on (Name, AppNamespace) so
// that two apps sharing a name in different ArgoCD namespaces resolve to the
// correct one. Falls back to a synthesized App carrying both fields when no
// match is found.
func (m *Model) resolveActionRefreshApp(msg model.ResourceActionExecutedMsg) *model.App {
	wantNs := ""
	if msg.Target.AppNamespace != nil {
		wantNs = *msg.Target.AppNamespace
	}
	for i := range m.state.Apps {
		if m.state.Apps[i].Name != msg.AppName {
			continue
		}
		appNs := ""
		if m.state.Apps[i].AppNamespace != nil {
			appNs = *m.state.Apps[i].AppNamespace
		}
		if appNs == wantNs {
			return &m.state.Apps[i]
		}
	}
	return &model.App{Name: msg.AppName, AppNamespace: msg.Target.AppNamespace}
}

func (m *Model) applyBatchAppDelete(del model.AppDeletedMsg) bool {
	if del.AppName == "" {
		return false
	}
	i := m.watchAppIndex(del.AppName, del.AppNamespace)
	if i < 0 {
		return false
	}
	m.state.Apps = append(m.state.Apps[:i], m.state.Apps[i+1:]...)
	return true
}
