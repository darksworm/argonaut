package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func sameNameTreeModel(treeApp *model.TreeAppInfo) *Model {
	m := h3Model()
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = treeApp
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("web", "Healthy", "Synced")
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "web-svc", Namespace: charStr("web")},
	}})
	m.treeView.SetSelectedIndex(1)
	return m
}

func sameNameFeedKeys(t *testing.T, m *Model, keys ...string) *Model {
	t.Helper()
	for _, key := range keys {
		next, cmd := m.handleKeyMsg(charKey(key))
		m = next.(*Model)
		if cmd == nil {
			continue
		}
		next, _ = m.Update(charRunWithTimeout(t, cmd))
		m = next.(*Model)
	}
	return m
}

func sameNameOnlyRequestQuery(t *testing.T, apiLog *charAPILog, route string) url.Values {
	t.Helper()
	reqs := apiLog.Requests()
	if len(reqs) != 1 || reqs[0].Method+" "+reqs[0].Path != route {
		t.Fatalf("want only %s, got %v", route, reqs)
	}
	query, err := url.ParseQuery(reqs[0].Query)
	if err != nil {
		t.Fatal(err)
	}
	return query
}

const (
	sameNameResourceRoute = "DELETE /api/v1/applications/web/resource"
	sameNameRunActionPath = "/api/v1/applications/web/resource/actions/v2"
	sameNameSyncRoute     = "POST /api/v1/applications/web/sync"
)

func TestResourceDelete_SendsTheNamespaceOfTheOpenTree(t *testing.T) {
	for _, appNamespace := range []string{"team-a", "team-b"} {
		t.Run(appNamespace, func(t *testing.T) {
			m := sameNameTreeModel(&model.TreeAppInfo{Name: "web", AppNamespace: charStr(appNamespace)})
			apiLog := h4API(t, m)

			sameNameFeedKeys(t, m, "ctrl+d", "y")

			if got := sameNameOnlyRequestQuery(t, apiLog, sameNameResourceRoute).Get("appNamespace"); got != appNamespace {
				t.Errorf("the tree of web in %s is open: want its appNamespace, got %q", appNamespace, got)
			}
		})
	}
}

func TestResourceDelete_InATreeOfSeveralAppsSendsTheNamespaceTheTreeWasLoadedWith(t *testing.T) {
	m := sameNameTreeModel(nil)
	m.treeView.SetAppNamespace("web", "team-b")
	apiLog := h4API(t, m)

	sameNameFeedKeys(t, m, "ctrl+d", "y")

	if got := sameNameOnlyRequestQuery(t, apiLog, sameNameResourceRoute).Get("appNamespace"); got != "team-b" {
		t.Errorf("want appNamespace team-b, got %q", got)
	}
}

func TestResourceDelete_InATreeOfSeveralAppsKeepsAnAppWithoutANamespaceApartFromItsNeighbour(t *testing.T) {
	m := sameNameTreeModel(nil)
	m.state.Apps = append(m.state.Apps, model.App{Name: "web"})
	tree := `{"nodes":[{"uid":"svc-uid","version":"v1","kind":"Service","name":"web-svc","namespace":"web"}]}`
	next, _ := m.Update(model.ResourceTreeLoadedMsg{AppName: "web", TreeJSON: []byte(tree), SwitchEpoch: m.switchEpoch})
	m = next.(*Model)
	m.treeView.SetSelectedIndex(1)
	apiLog := h4API(t, m)

	sameNameFeedKeys(t, m, "ctrl+d", "y")

	if query := sameNameOnlyRequestQuery(t, apiLog, sameNameResourceRoute); query.Has("appNamespace") {
		t.Errorf("want no appNamespace, got %v", query)
	}
}

func TestResourceDelete_OfAnAppWithoutANamespaceSendsNone(t *testing.T) {
	m := sameNameTreeModel(&model.TreeAppInfo{Name: "web"})
	apiLog := h4API(t, m)

	sameNameFeedKeys(t, m, "ctrl+d", "y")

	if query := sameNameOnlyRequestQuery(t, apiLog, sameNameResourceRoute); query.Has("appNamespace") {
		t.Errorf("want no appNamespace, got %v", query)
	}
}

func sameNameTreeOfCheckedApps(t *testing.T, checked ...string) (*Model, *charAPILog) {
	t.Helper()
	m := sameNameCheckedModel(t, checked...)
	sameNameMoveCursorTo(t, m, checked[0])
	apiLog := h4API(t, m)
	apiLog.answer("GET /api/v1/applications/web/resource-tree", http.StatusOK,
		`{"nodes":[{"uid":"svc-uid","version":"v1","kind":"Service","name":"web-svc","namespace":"web"}]}`)
	apiLog.answer("GET /api/v1/applications/web/resource/actions", http.StatusOK, `{"actions":[{"name":"restart"}]}`)
	apiLog.answer("POST "+sameNameRunActionPath, http.StatusOK, "{}")
	apiLog.answer(sameNameSyncRoute, http.StatusOK, "{}")
	next, _ := m.handleOpenResourcesForSelection()
	m = next.(*Model)
	web := m.checkedApp(model.App{Name: "web", AppNamespace: charStr(checked[0])}.CheckKey())
	next, _ = m.Update(charRunWithTimeout(t, m.startLoadingResourceTree(web)))
	m = next.(*Model)
	m.treeView.SetSelectedIndex(1)
	return m, apiLog
}

func sameNameApplyWithReload(t *testing.T, m *Model, msg tea.Msg) *Model {
	t.Helper()
	next, reload := m.Update(msg)
	next, _ = next.(*Model).Update(charRunWithTimeout(t, reload))
	m = next.(*Model)
	m.treeView.SetSelectedIndex(1)
	return m
}

func sameNameDeleteTreeResource(t *testing.T, m *Model) *Model {
	t.Helper()
	m = sameNameFeedKeys(t, m, "ctrl+d")
	next, deletion := m.handleKeyMsg(charKey("y"))
	return sameNameApplyWithReload(t, next.(*Model), charRunWithTimeout(t, deletion))
}

func sameNameSyncTreeResource(t *testing.T, m *Model) *Model {
	t.Helper()
	m = sameNameFeedKeys(t, m, "s")
	next, sync := m.handleKeyMsg(charKey("y"))
	return sameNameApplyWithReload(t, next.(*Model), charRunWithTimeout(t, sync))
}

func sameNameResourceSyncNamespaces(t *testing.T, apiLog *charAPILog) []string {
	t.Helper()
	var namespaces []string
	for _, req := range apiLog.Requests() {
		if req.Method+" "+req.Path != sameNameSyncRoute {
			continue
		}
		query, err := url.ParseQuery(req.Query)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(req.Body, `"name":"web-svc"`) {
			t.Fatalf("want a sync of the resource web-svc, got %s", req.Body)
		}
		namespaces = append(namespaces, query.Get("appNamespace"))
	}
	return namespaces
}

func TestResourceSync_StaysInTheShownAppAlsoAfterAReload(t *testing.T) {
	for _, checked := range [][]string{{"team-a"}, {"team-b"}, {""}, {"team-a", "argocd"}, {"team-b", "argocd"}, {"", "argocd"}} {
		t.Run(fmt.Sprintf("tree of %q", checked), func(t *testing.T) {
			m, apiLog := sameNameTreeOfCheckedApps(t, checked...)

			sameNameSyncTreeResource(t, sameNameSyncTreeResource(t, m))

			if got := sameNameResourceSyncNamespaces(t, apiLog); !slices.Equal(got, []string{checked[0], checked[0]}) {
				t.Errorf("web in %q is shown: want 2 resource syncs there, got them in %q", checked[0], got)
			}
		})
	}
}

func sameNameSelectEveryResource(m *Model) {
	for row := range m.treeView.VisibleCount() {
		m.treeView.SetSelectedIndex(row)
		if !m.treeView.IsSelectedSyntheticRoot() {
			m.treeView.ToggleSelection()
		}
	}
}

func TestResourceSync_OfTwoAppsAtOnceSendsEachItsOwnNamespace(t *testing.T) {
	m := sameNameTreeOfWebAndAPIResources(t, "team-b")
	syncLog := h4API(t, m)
	syncLog.answer(sameNameSyncRoute, http.StatusOK, "{}")
	syncLog.answer("POST /api/v1/applications/api/sync", http.StatusOK, "{}")

	sameNameFeedKeys(t, m, "s", "y")

	if got := sameNameRequestedApps(t, syncLog); !slices.Equal(got, []string{"argocd/api", "team-b/web"}) {
		t.Errorf("want one sync for argocd/api and one for team-b/web, got %q", got)
	}
}

func TestResourceSync_OfAnAppWithoutANamespaceSendsNone(t *testing.T) {
	m := sameNameTreeModel(&model.TreeAppInfo{Name: "web"})
	m.state.Apps = []model.App{{Name: "web"}}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	apiLog := h4API(t, m)
	apiLog.answer(sameNameSyncRoute, http.StatusOK, "{}")

	sameNameFeedKeys(t, m, "s", "y")

	if query := sameNameOnlyRequestQuery(t, apiLog, sameNameSyncRoute); query.Has("appNamespace") {
		t.Errorf("want no appNamespace, got %v", query)
	}
}

func sameNameWatchDeletes(t *testing.T, m *Model, appNamespace string) *Model {
	t.Helper()
	next, _ := m.Update(model.AppsBatchUpdateMsg{SwitchEpoch: m.switchEpoch, Generation: m.watchGeneration,
		Deletes: []model.AppDeletedMsg{{AppName: "web", AppNamespace: charStr(appNamespace)}}})
	m = next.(*Model)
	if m.watchAppIndex("web", charStr(appNamespace)) >= 0 {
		t.Fatalf("web in %q is still listed", appNamespace)
	}
	return m
}

func sameNameExpectRefusedSync(t *testing.T, m *Model, apiLog *charAPILog) {
	t.Helper()
	if got := sameNameResourceSyncNamespaces(t, apiLog); len(got) != 0 {
		t.Errorf("want no resource sync, got them in %q", got)
	}
	sameNameExpectRefusalInDialog(t, m)
}

func sameNameExpectRefusalInDialog(t *testing.T, m *Model) {
	t.Helper()
	modals := m.state.Modals
	if m.state.Mode != model.ModeConfirmResourceSync || modals.ResourceSyncLoading || modals.ResourceSyncError == nil ||
		*modals.ResourceSyncError != "Application web is no longer in the list" {
		t.Errorf("want the dialog to say why it refuses, got mode %s, loading %t, error %v", m.state.Mode, modals.ResourceSyncLoading, modals.ResourceSyncError)
	}
}

func TestResourceSync_OfAGoneAppWithoutANamespaceIsRefused(t *testing.T) {
	gone := map[string]func(t *testing.T, m *Model) *Model{
		"before the dialog": func(t *testing.T, m *Model) *Model {
			return sameNameFeedKeys(t, sameNameWatchDeletes(t, m, ""), "s", "y")
		},
		"while the dialog is open": func(t *testing.T, m *Model) *Model {
			return sameNameFeedKeys(t, sameNameWatchDeletes(t, sameNameFeedKeys(t, m, "s"), ""), "y")
		},
		"before the tree answer arrives": func(t *testing.T, m *Model) *Model {
			answer := charRunWithTimeout(t, m.startLoadingResourceTree(model.App{Name: "web"}))
			next, _ := sameNameWatchDeletes(t, m, "").Update(answer)
			m = next.(*Model)
			m.treeView.SetSelectedIndex(1)
			return sameNameFeedKeys(t, m, "s", "y")
		},
	}
	for when, confirm := range gone {
		for _, checked := range [][]string{{""}, {"", "argocd"}} {
			t.Run(fmt.Sprintf("%s, tree of %q", when, checked), func(t *testing.T) {
				m, apiLog := sameNameTreeOfCheckedApps(t, checked...)
				sameNameExpectRefusedSync(t, confirm(t, m), apiLog)
			})
		}
	}
}

func sameNameGoneWhileRunning(dialogKey string) func(t *testing.T, m *Model) *Model {
	return func(t *testing.T, m *Model) *Model {
		next, request := sameNameFeedKeys(t, m, dialogKey).handleKeyMsg(charKey("y"))
		answer := charRunWithTimeout(t, request)
		return sameNameApplyWithReload(t, sameNameWatchDeletes(t, next.(*Model), ""), answer)
	}
}

func TestResourceTree_OfAGoneAppWithoutANamespaceIsNotSwappedForItsNeighbour(t *testing.T) {
	firstSteps := map[string]func(t *testing.T, m *Model) *Model{
		"a sync is running":   sameNameGoneWhileRunning("s"),
		"a delete is running": sameNameGoneWhileRunning("ctrl+d"),
		"no request is running, then a restart": func(t *testing.T, m *Model) *Model {
			return sameNameRestartTreeResource(t, sameNameWatchDeletes(t, m, ""))
		},
	}
	for step, run := range firstSteps {
		for _, checked := range [][]string{{""}, {"", "argocd"}} {
			t.Run(fmt.Sprintf("gone while %s, tree of %q", step, checked), func(t *testing.T) {
				m, apiLog := sameNameTreeOfCheckedApps(t, checked...)

				m = sameNameFeedKeys(t, run(t, m), "s", "y")

				if got := slices.Compact(sameNameRequestedApps(t, apiLog)); !slices.Equal(got, []string{"/web"}) {
					t.Errorf("requests went to %q, want only /web:\n%s", got, apiLog)
				}
				sameNameExpectRefusalInDialog(t, m)
			})
		}
	}
}

func sameNameTreeOfWebAndAPIResources(t *testing.T, web string) *Model {
	t.Helper()
	m, apiLog := sameNameTreeOfCheckedApps(t, web, "argocd")
	apiLog.answer("GET /api/v1/applications/api/resource-tree", http.StatusOK,
		`{"nodes":[{"uid":"api-uid","version":"v1","kind":"Service","name":"api-svc","namespace":"api"}]}`)
	next, _ := m.Update(charRunWithTimeout(t, m.startLoadingResourceTree(m.checkedApp("argocd/api"))))
	m = next.(*Model)
	sameNameSelectEveryResource(m)
	return m
}

func TestResourceSync_OfTwoAppsIsRefusedWhenOneIsGone(t *testing.T) {
	m := sameNameWatchDeletes(t, sameNameTreeOfWebAndAPIResources(t, ""), "")
	syncLog := h4API(t, m)

	m = sameNameFeedKeys(t, m, "s", "y")

	if got := sameNameRequestedApps(t, syncLog); len(got) != 0 {
		t.Errorf("want no request, got %q", got)
	}
	sameNameExpectRefusalInDialog(t, m)
}

func TestResourceSync_OfAGoneAppIsRefusedAlsoWithoutANeighbour(t *testing.T) {
	m, apiLog := sameNameTreeOfCheckedApps(t, "")
	for _, appNamespace := range []string{"team-a", "team-b", ""} {
		m = sameNameWatchDeletes(t, m, appNamespace)
	}
	sameNameExpectRefusedSync(t, sameNameFeedKeys(t, m, "s", "y"), apiLog)
}

func TestResourceSync_OfAGoneAppWithANamespaceKeepsThatNamespace(t *testing.T) {
	for _, checked := range [][]string{{"team-b"}, {"team-b", "argocd"}} {
		m, apiLog := sameNameTreeOfCheckedApps(t, checked...)
		m = sameNameWatchDeletes(t, sameNameWatchDeletes(t, m, ""), "team-b")
		sameNameSyncTreeResource(t, m)
		if got := sameNameResourceSyncNamespaces(t, apiLog); !slices.Equal(got, []string{"team-b"}) {
			t.Errorf("tree of %q: want 1 sync in team-b, got them in %q", checked, got)
		}
		if got := slices.Compact(sameNameRequestedApps(t, apiLog)); !slices.Equal(got, []string{"team-b/web"}) {
			t.Errorf("tree of %q: want the reload in team-b too, got requests for %q", checked, got)
		}
	}
}

func sameNameRestartTreeResource(t *testing.T, m *Model) *Model {
	t.Helper()
	next, loadActions := m.handleResourceAction()
	next, _ = next.(*Model).Update(charRunWithTimeout(t, loadActions))
	next, restart := next.(*Model).handleKeyMsg(charKey("enter"))
	result := charRunWithTimeout(t, restart)
	if _, ok := result.(model.ResourceActionExecutedMsg); !ok {
		t.Fatalf("the restart did not run: %+v", result)
	}
	return sameNameApplyWithReload(t, next.(*Model), result)
}

func TestResourceTree_EveryRequestStaysInTheShownAppAfterAReload(t *testing.T) {
	firstSteps := map[string]func(t *testing.T, m *Model) *Model{"delete": sameNameDeleteTreeResource, "restart": sameNameRestartTreeResource}
	for step, run := range firstSteps {
		for _, checked := range [][]string{{"team-b"}, {"team-b", "argocd"}, {""}, {"", "argocd"}} {
			t.Run(fmt.Sprintf("%s then delete, tree of %q", step, checked), func(t *testing.T) {
				m, apiLog := sameNameTreeOfCheckedApps(t, checked...)

				sameNameDeleteTreeResource(t, run(t, m))

				if got := slices.Compact(sameNameRequestedApps(t, apiLog)); !slices.Equal(got, []string{checked[0] + "/web"}) {
					t.Errorf("requests went to %q, want only %s/web:\n%s", got, checked[0], apiLog)
				}
			})
		}
	}
}

func sameNameApps() []model.App {
	return []model.App{
		{Name: "web", AppNamespace: charStr("team-a")},
		{Name: "web", AppNamespace: charStr("team-b")},
		{Name: "web"},
	}
}

func sameNameListModel(t *testing.T, cursorOn string) *Model {
	t.Helper()
	m := h3Model()
	m.state.Apps = sameNameApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	sameNameMoveCursorTo(t, m, cursorOn)
	return m
}

func sameNameMoveCursorTo(t *testing.T, m *Model, appNamespace string) {
	t.Helper()
	for i, item := range m.getVisibleItemsForCurrentView() {
		if appNamespaceOrEmpty(item.(model.App).AppNamespace) == appNamespace {
			m.state.Navigation.SelectedIdx = i
			return
		}
	}
	t.Fatalf("no row in namespace %q", appNamespace)
}

func sameNameListedNamespaces(m *Model) []string {
	var namespaces []string
	for _, app := range m.state.Apps {
		namespaces = append(namespaces, appNamespaceOrEmpty(app.AppNamespace))
	}
	return namespaces
}

var sameNameNeighboursLeft = map[string][]string{
	"team-a": {"team-b", ""},
	"team-b": {"team-a", ""},
	"":       {"team-a", "team-b"},
}

func TestAppDelete_RemovesOnlyTheDeletedAppFromTheList(t *testing.T) {
	for deleted, want := range sameNameNeighboursLeft {
		t.Run(fmt.Sprintf("web in %q", deleted), func(t *testing.T) {
			m := sameNameListModel(t, deleted)
			apiLog := h4API(t, m)

			m = sameNameFeedKeys(t, m, "ctrl+d", "y")

			if got := sameNameOnlyRequestQuery(t, apiLog, a3WebRoute).Get("appNamespace"); got != deleted {
				t.Fatalf("the request deleted web in %q", got)
			}
			if got := sameNameListedNamespaces(m); !slices.Equal(got, want) {
				t.Errorf("want web left in %q, got %q", want, got)
			}
		})
	}
}

func TestAppDeleteRequest_RemovesOnlyTheDeletedAppFromTheList(t *testing.T) {
	for deleted, want := range sameNameNeighboursLeft {
		t.Run(fmt.Sprintf("web in %q", deleted), func(t *testing.T) {
			m := sameNameListModel(t, deleted)
			h4API(t, m)

			next, cmd := m.Update(model.AppDeleteRequestMsg{AppName: "web", AppNamespace: charStr(deleted), Cascade: true})
			next, _ = next.(*Model).Update(charRunWithTimeout(t, cmd))

			if got := sameNameListedNamespaces(next.(*Model)); !slices.Equal(got, want) {
				t.Errorf("want web left in %q, got %q", want, got)
			}
		})
	}
}

func charCheckSet(names ...string) map[string]bool {
	set := model.NewStringSet()
	for _, name := range names {
		set[charCheckKey(name)] = true
	}
	return set
}

func charCheckKey(name string) string {
	for _, app := range charApps() {
		if app.Name == name {
			return app.CheckKey()
		}
	}
	return name
}

func sameNameCheckedModel(t *testing.T, checked ...string) *Model {
	t.Helper()
	m := sameNameListModel(t, "")
	m.state.Apps = append(m.state.Apps, model.App{Name: "api", AppNamespace: charStr("argocd")})
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	for _, appNamespace := range checked {
		sameNameMoveCursorTo(t, m, appNamespace)
		m = sameNameFeedKeys(t, m, "space")
	}
	return m
}

func sameNameHighlighted(m *Model) []string {
	plain := h3Model()
	var namespaces []string
	for _, app := range m.state.Apps {
		if m.renderAppRow(app, false) != plain.renderAppRow(app, false) {
			namespaces = append(namespaces, appNamespaceOrEmpty(app.AppNamespace))
		}
	}
	return namespaces
}

func TestCheck_HighlightsOnlyTheRowTheUserChecked(t *testing.T) {
	v11PinTheme(t)
	for _, checked := range [][]string{{"team-a"}, {"team-b"}, {""}, {"team-a", ""}, {"team-a", "team-b", ""}} {
		t.Run(fmt.Sprintf("%q", checked), func(t *testing.T) {
			if got := sameNameHighlighted(sameNameCheckedModel(t, checked...)); !slices.Equal(got, checked) {
				t.Errorf("want web highlighted in %q, got %q", checked, got)
			}
		})
	}
}

func TestCheck_ASecondSpaceUnchecksOnlyThatRow(t *testing.T) {
	v11PinTheme(t)
	m := sameNameCheckedModel(t, "team-a", "team-b", "team-a")
	if got := sameNameHighlighted(m); !slices.Equal(got, []string{"team-b"}) {
		t.Errorf("want only web in team-b highlighted, got %q", got)
	}
}

func sameNameRequestedApps(t *testing.T, apiLog *charAPILog) []string {
	t.Helper()
	var apps []string
	for _, req := range apiLog.Requests() {
		name := strings.Split(strings.TrimPrefix(req.Path, "/api/v1/applications/"), "/")[0]
		apps = append(apps, sameNameRequestNamespace(t, req)+"/"+name)
	}
	slices.Sort(apps)
	return apps
}

func sameNameRequestNamespace(t *testing.T, req charAPIRequest) string {
	t.Helper()
	if req.Path == sameNameRunActionPath {
		var body struct{ AppNamespace string }
		if err := json.Unmarshal([]byte(req.Body), &body); err != nil {
			t.Fatal(err)
		}
		return body.AppNamespace
	}
	query, err := url.ParseQuery(req.Query)
	if err != nil {
		t.Fatal(err)
	}
	return query.Get("appNamespace")
}

func TestCheckedApps_EachRequestGoesToACheckedAppInItsNamespace(t *testing.T) {
	refresh := func(t *testing.T, m *Model) {
		_, cmd := m.handleRefreshCommand("", false)
		charRunWithTimeout(t, cmd)
	}
	actions := map[string]func(t *testing.T, m *Model){
		"sync":    func(t *testing.T, m *Model) { sameNameFeedKeys(t, m, "s", "y") },
		"delete":  func(t *testing.T, m *Model) { sameNameFeedKeys(t, m, "ctrl+d", "y") },
		"refresh": refresh,
	}
	checks := [][]string{{"team-a/web"}, {"team-b/web"}, {"/web"}, {"argocd/api", "team-b/web"}, {"team-a/web", "team-b/web"}, {"/web", "argocd/api", "team-a/web", "team-b/web"}}
	for action, run := range actions {
		for _, checked := range checks {
			t.Run(fmt.Sprintf("%s %q", action, checked), func(t *testing.T) {
				m := sameNameCheckedModel(t, sameNameNamespacesOf(checked)...)
				apiLog := h4API(t, m)
				apiLog.answer("POST /api/v1/applications/web/sync", http.StatusOK, "{}")
				apiLog.answer("POST /api/v1/applications/api/sync", http.StatusOK, "{}")

				run(t, m)

				if got := sameNameRequestedApps(t, apiLog); !slices.Equal(got, checked) {
					t.Errorf("want requests for %q, got %q", checked, got)
				}
			})
		}
	}
}

func TestCheckedApp_ThatLeftTheListIsNotSwappedForItsNeighbourOnRefresh(t *testing.T) {
	m := sameNameCheckedModel(t, "team-b")
	m.applyBatchAppDelete(model.AppDeletedMsg{AppName: "web", AppNamespace: charStr("team-b")})
	apiLog := h4API(t, m)

	_, cmd := m.handleRefreshCommand("", false)
	charRunWithTimeout(t, cmd)

	if got := sameNameRequestedApps(t, apiLog); len(got) != 0 {
		t.Errorf("web in team-b is gone: want no request, got %q", got)
	}
}

func sameNameNamespacesOf(apps []string) []string {
	namespaces := make([]string, len(apps))
	for i, app := range apps {
		namespaces[i], _, _ = strings.Cut(app, "/")
	}
	return namespaces
}

func TestCheckedApp_OpensItsOwnTreeAndDiff(t *testing.T) {
	for _, checked := range []string{"team-a", "team-b", ""} {
		t.Run(fmt.Sprintf("tree of web in %q", checked), func(t *testing.T) {
			m := sameNameCheckedModel(t, checked)
			next, _ := m.runResourcesCommand(commandCall{})
			if treeApp := next.(*Model).state.UI.TreeApp; appNamespaceOrEmpty(treeApp.AppNamespace) != checked {
				t.Errorf("want the tree of web in %q, got %+v", checked, treeApp)
			}
		})
		t.Run(fmt.Sprintf("diff of web in %q", checked), func(t *testing.T) {
			m := sameNameCheckedModel(t, checked)
			apiLog := h4API(t, m)
			_, cmd := m.handleOpenDiffForSelection()
			charRunWithTimeout(t, cmd)
			if got := sameNameRequestedApps(t, apiLog); !slices.Equal(got, []string{checked + "/web"}) {
				t.Errorf("want one diff request for web in %q, got %q", checked, got)
			}
		})
	}
}

func TestCheckedApps_SyncPolicyOpensForExactlyTheCheckedApps(t *testing.T) {
	for _, checked := range [][]string{{"team-b"}, {"team-a", "team-b"}} {
		next, _ := sameNameCheckedModel(t, checked...).handleSyncPolicy()
		st := next.(*Model).state.Modals.SyncPolicy
		if st == nil {
			t.Fatalf("%q checked: the sync policy dialog did not open", checked)
		}
		var got []string
		for _, target := range st.Targets {
			got = append(got, appNamespaceOrEmpty(target.AppNamespace))
		}
		if !slices.Equal(got, checked) {
			t.Errorf("want targets %q, got %q", checked, got)
		}
	}
}

func TestCheckedApps_OfTheSameNameDoNotShareOneTree(t *testing.T) {
	const want = "Multiple apps named web — open one tree at a time"
	openers := map[string]func(m *Model) (tea.Model, tea.Cmd){
		"enter":      func(m *Model) (tea.Model, tea.Cmd) { return m.handleOpenResourcesForSelection() },
		":resources": func(m *Model) (tea.Model, tea.Cmd) { return m.runResourcesCommand(commandCall{}) },
		"sync with watch": func(m *Model) (tea.Model, tea.Cmd) {
			m.state.Modals.ConfirmSyncWatch = true
			return m.Update(model.MultiSyncCompletedMsg{AppCount: 2, Success: true, SwitchEpoch: m.switchEpoch})
		},
	}
	for name, open := range openers {
		t.Run(name, func(t *testing.T) {
			next, clearNotice := open(sameNameCheckedModel(t, "team-a", "team-b"))
			m := next.(*Model)
			if clearNotice == nil {
				t.Error("nothing clears the notice again")
			}
			if m.state.Navigation.View != model.ViewApps || m.state.UI.FooterNotice != want {
				t.Errorf("want the app list with notice %q, got view %s and notice %q", want, m.state.Navigation.View, m.state.UI.FooterNotice)
			}
		})
	}
}

const sameNameOtherTreeJSON = `{"nodes":[{"uid":"old-uid","version":"v1","kind":"Service","name":"old-svc","namespace":"web"}]}`

func TestTreeStream_OfTheOtherAppWithTheSameNameStaysOutOfTheOpenTree(t *testing.T) {
	m := sameNameTreeModel(&model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")})
	m.treeLoading = true
	m.treeStream = make(chan model.ResourceTreeStreamMsg, 1)
	m.treeStream <- model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-b"}

	_, nextEvent := m.Update(model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-a", TreeJSON: []byte(sameNameOtherTreeJSON)})

	if tree := stripANSI(m.treeView.Render()); strings.Contains(tree, "old-svc") {
		t.Errorf("the tree of web in team-b took the rows of web in team-a:\n%s", tree)
	}
	if !m.treeLoading {
		t.Error("the tree of web in team-b is still loading, want its spinner kept")
	}
	if event, ok := charRunWithTimeout(t, nextEvent).(model.ResourceTreeStreamMsg); !ok || event.AppNamespace != "team-b" {
		t.Errorf("want the next live update read, got %+v", event)
	}
}

func TestTreeLoad_OfTheOtherAppWithTheSameNameStaysOutOfTheOpenTree(t *testing.T) {
	m := sameNameTreeModel(&model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")})
	m.treeLoading = true

	m.Update(model.ResourceTreeLoadedMsg{AppName: "web", AppNamespace: "team-a", TreeJSON: []byte(sameNameOtherTreeJSON), SwitchEpoch: m.switchEpoch})

	if tree := stripANSI(m.treeView.Render()); strings.Contains(tree, "old-svc") {
		t.Errorf("the tree of web in team-b took the rows of web in team-a:\n%s", tree)
	}
	if !m.treeLoading {
		t.Error("the tree of web in team-b is still loading, want its spinner kept")
	}
}

func TestTreeLoad_OfTheOpenAppWithoutANamespaceIsShown(t *testing.T) {
	for name, treeAppNamespace := range map[string]*string{"no namespace": nil, "an empty namespace": charStr("")} {
		t.Run(name, func(t *testing.T) {
			m := sameNameTreeModel(&model.TreeAppInfo{Name: "web", AppNamespace: treeAppNamespace})

			m.Update(model.ResourceTreeLoadedMsg{AppName: "web", TreeJSON: []byte(sameNameOtherTreeJSON), SwitchEpoch: m.switchEpoch})

			if tree := stripANSI(m.treeView.Render()); !strings.Contains(tree, "old-svc") {
				t.Errorf("want the loaded rows, got:\n%s", tree)
			}
		})
	}
}
