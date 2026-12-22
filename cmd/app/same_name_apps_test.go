package main

import (
	"fmt"
	"net/url"
	"slices"
	"testing"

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

const sameNameResourceRoute = "DELETE /api/v1/applications/web/resource"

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
