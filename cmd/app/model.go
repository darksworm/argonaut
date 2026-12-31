package main

import (
	"context"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/autocomplete"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/listnav"
	"github.com/darksworm/argonaut/pkg/tui/selection"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

type Model struct {
	state *model.AppState

	argoService       services.ArgoApiService
	navigationService services.NavigationService
	statusService     services.StatusService
	updateService     services.UpdateService

	config *config.ArgonautConfig

	inputComponents *InputComponentState

	autocompleteEngine *autocomplete.AutocompleteEngine

	ready bool
	err   error

	now func() time.Time

	currentUsername string

	eventsAutoOpenOverride *bool

	paneLoadSeq int

	syncPolicySaveSeq int

	terminateRequestSeq int

	pruneRequestSeq int

	syncPolicyAppliedSeq map[syncPolicyAppKey]int

	syncPolicyWatchSeq map[syncPolicyAppKey]int

	syncPolicyIssuedAtWatch map[syncPolicyIssueKey]int

	syncPolicyLocks *syncPolicyTargetLocks

	paneWatchRefreshArmedSeq int

	watchChan        chan services.ArgoApiEvent
	watchDone        chan struct{}
	watchStreamEnded *atomic.Bool
	appWatchCleanup  func()

	watchCleanup func()

	watchGeneration int

	watchScopeProjects []string

	scopeVersion int

	watchStartSequence int

	lastResourceVersion string

	spinner spinner.Model

	appsTable       table.Model
	clustersTable   table.Model
	namespacesTable table.Model
	projectsTable   table.Model

	program *tea.Program
	inPager bool

	deltaHint        string
	deltaHintShownAt time.Time
	deltaHintOffered bool
	diffToolLabel    string

	treeView *treeview.TreeView

	treeStream     chan model.ResourceTreeStreamMsg
	treeStreamDone chan struct{}

	treeLoading bool

	listNav     *listnav.ListNavigator
	treeNav     *listnav.ListNavigator
	motion      pendingMotion
	themeNav    *listnav.ListNavigator
	rollbackNav *listnav.ListNavigator

	rollbackWatchApp *model.TreeAppInfo

	treeWatchCleanups []func()

	renderCount int

	themeOptions []themeOption

	k9sContextOptions   []string
	k9sContextSelected  int
	k9sPendingKind      string
	k9sPendingNamespace string
	k9sPendingName      string

	selection *selection.Selection

	lastRenderedLines []string

	pendingDefaultViewScope *defaultViewScope

	argoConfigPath     string
	currentContextName string
	switchEpoch        int
	login              loginState

	cancelRunningSyncReads context.CancelFunc
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.updateByRoute(msg)
	if release := m.releaseHeldAuthError(); release != nil {
		return next, tea.Batch(cmd, release)
	}
	return next, cmd
}

func (m *Model) updateByRoute(msg tea.Msg) (tea.Model, tea.Cmd) {
	for _, route := range updateRouters {
		if next, cmd, ok := route(m, msg); ok {
			return next, cmd
		}
	}
	return m, nil
}

func (m *Model) setApps(apps []model.App) {
	m.setAppsWithIndex(apps, model.BuildAppIndex(apps))
}

func (m *Model) setAppsWithIndex(apps []model.App, index *model.AppIndex) {
	m.state.Apps = apps
	m.state.Index = index
}

func (m *Model) applyBatchAppUpdate(upd model.AppUpdatedMsg) {
	var previous model.App
	apps := m.state.Apps
	i := m.watchAppIndex(upd.App.Name, upd.App.AppNamespace)
	found := i >= 0
	if found {
		previous = apps[i]
		apps[i] = upd.App
	} else {
		apps = append(apps, upd.App)
	}
	m.setAppsWithIndex(apps, m.state.Index)
	if !found || autoSyncFieldsDiffer(previous, upd.App) {
		m.noteSyncPolicyWatch(upd.App)
	}
	m.applyBatchTreeStatus(upd)
}

func (m *Model) applyBatchTreeStatus(upd model.AppUpdatedMsg) {
	if m.treeView == nil || m.state.Navigation.View != model.ViewTree || !m.treeShowsApp(upd.App) {
		return
	}
	if resources, ok := decodeResourcesJSON(upd.ResourcesJSON); ok {
		m.treeView.SetResourceStatuses(upd.App.Name, resources)
	}
	m.treeView.SetAppSyncSummary(upd.App.Name, upd.App.SyncOp)
}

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

func (m *Model) treeShowsNamesakeOf(appName, appNamespace string) bool {
	treeApp := m.state.UI.TreeApp
	return treeApp != nil && treeApp.Name == appName && !sameAppNamespace(treeApp.AppNamespace, &appNamespace)
}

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

func (m *Model) newTreeView() *treeview.TreeView {
	tv := treeview.NewTreeView(0, 0)
	tv.ApplyTheme(currentPalette)
	tv.SetSize(m.contentInnerWidth(), m.state.Terminal.Rows)
	return tv
}

func equalStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (m *Model) switchToAppTreeWatch(appName string, appNamespace *string) tea.Cmd {
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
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
	m.rollbackWatchApp = nil
	m.state.UI.TreeApp = &model.TreeAppInfo{
		Name:          app.Name,
		AppNamespace:  app.AppNamespace,
		DestNamespace: app.Namespace,
		Project:       app.Project,
	}
}

func (m *Model) clearTreeApp() {
	m.state.UI.TreeApp = nil
}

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
	m.setAppsWithIndex(append(m.state.Apps[:i], m.state.Apps[i+1:]...), m.state.Index)
	return true
}
