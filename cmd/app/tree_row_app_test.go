package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

type treeRowPlace struct {
	loadOrder []string
	keys      string
	row       string
	owner     string
}

func (p treeRowPlace) String() string {
	return fmt.Sprintf("trees loaded %q, keys %q, on %s of %s", p.loadOrder, p.keys, p.row, p.owner)
}

func (p treeRowPlace) ownerApp() model.App {
	return treeRowApp(p.owner)
}

func treeRowPlacesInOneTree() []treeRowPlace {
	var places []treeRowPlace
	for _, app := range []string{"argocd/api", "team-a/web", "team-b/web", "/web"} {
		name := treeRowApp(app).Name
		places = append(places,
			treeRowPlace{[]string{app}, "", "Application " + name, app},
			treeRowPlace{[]string{app}, "down", "Service " + name + "-svc", app},
		)
	}
	return places
}

func treeRowPlacesInTwoTrees() []treeRowPlace {
	var places []treeRowPlace
	for _, web := range []string{"team-b/web", "/web"} {
		for _, loadOrder := range [][]string{{"argocd/api", web}, {web, "argocd/api"}} {
			places = append(places,
				treeRowPlace{loadOrder, "", "Application api", "argocd/api"},
				treeRowPlace{loadOrder, "down", "Service api-svc", "argocd/api"},
				treeRowPlace{loadOrder, "down down", "Application web", web},
				treeRowPlace{loadOrder, "down down down", "Service web-svc", web},
				treeRowPlace{loadOrder, "down down up up", "Application api", "argocd/api"},
			)
		}
	}
	return places
}

const treeRowSearchForAppRows = "/ a p p l i c a t i o n enter"

func treeRowPlacesReachedBySearch() []treeRowPlace {
	var places []treeRowPlace
	for _, loadOrder := range [][]string{{"argocd/api", "team-b/web"}, {"team-b/web", "argocd/api"}} {
		places = append(places,
			treeRowPlace{loadOrder, "/ w e b enter", "Application web", "team-b/web"},
			treeRowPlace{loadOrder, treeRowSearchForAppRows + " n", "Application web", "team-b/web"},
			treeRowPlace{loadOrder, treeRowSearchForAppRows + " n N", "Application api", "argocd/api"},
		)
	}
	return places
}

func treeRowPlaces() []treeRowPlace {
	return slices.Concat(treeRowPlacesInOneTree(), treeRowPlacesInTwoTrees(), treeRowPlacesReachedBySearch())
}

func treeRowRequireCursorOn(t *testing.T, m *Model, row string) {
	t.Helper()
	if _, kind, _, name, _ := m.treeView.SelectedResource(); kind+" "+name != row {
		t.Fatalf("the cursor is on %s %s, want %s", kind, name, row)
	}
}

func treeRowPressKeys(t *testing.T, m *Model, keys string) *Model {
	t.Helper()
	for _, key := range strings.Fields(keys) {
		next, cmd := m.handleKeyMsg(charKey(key))
		m = next.(*Model)
		isTyping := m.state.Mode == model.ModeSearch || m.state.Mode == model.ModeCommand
		if cmd == nil || isTyping {
			continue
		}
		next, _ = m.Update(charRunWithTimeout(t, cmd))
		m = next.(*Model)
	}
	return m
}

func treeRowModelAt(t *testing.T, p treeRowPlace) (*Model, *charAPILog) {
	t.Helper()
	m, apiLog := treeRowModel(t, p.loadOrder)
	m = treeRowPressKeys(t, m, p.keys)
	treeRowRequireCursorOn(t, m, p.row)
	return m, apiLog
}

type treeRowLiveUpdate struct {
	treeRowPlace
	apiServices []string
	rowAfter    string
	ownerAfter  string
}

func (u treeRowLiveUpdate) String() string {
	return fmt.Sprintf("%s, then api has %q", u.treeRowPlace, u.apiServices)
}

func treeRowLiveUpdates() []treeRowLiveUpdate {
	var updates []treeRowLiveUpdate
	for _, loadOrder := range [][]string{{"argocd/api", "team-b/web"}, {"team-b/web", "argocd/api"}} {
		updates = append(updates,
			treeRowLiveUpdate{treeRowPlace{loadOrder, "down", "Service api-svc", "argocd/api"}, nil, "Application web", "team-b/web"},
			treeRowLiveUpdate{treeRowPlace{loadOrder, "down down", "Application web", "team-b/web"}, []string{"api-svc", "api-svc-2"}, "Service api-svc-2", "argocd/api"},
		)
	}
	return updates
}

func treeRowAfterLiveUpdate(t *testing.T, u treeRowLiveUpdate) (*Model, *charAPILog) {
	t.Helper()
	m, apiLog := treeRowModelAt(t, u.treeRowPlace)
	nodes := make([]string, len(u.apiServices))
	for i, name := range u.apiServices {
		nodes[i] = fmt.Sprintf(`{"uid":"%s-uid","version":"v1","kind":"Service","name":"%s","namespace":"shop"}`, name, name)
	}
	next, _ := m.Update(model.ResourceTreeStreamMsg{AppName: "api", AppNamespace: "argocd", TreeJSON: []byte(`{"nodes":[` + strings.Join(nodes, ",") + `]}`)})
	m = next.(*Model)
	treeRowRequireCursorOn(t, m, u.rowAfter)
	return m, apiLog
}

func treeRowMoveToChildAppOfWeb(t *testing.T, m *Model, child string) *Model {
	t.Helper()
	app := treeRowApp(child)
	tree := fmt.Sprintf(`{"nodes":[{"uid":"child-uid","group":"argoproj.io","version":"v1alpha1","kind":"Application","name":"%s","namespace":"%s"}]}`,
		app.Name, *app.AppNamespace)
	next, _ := m.Update(model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-b", TreeJSON: []byte(tree)})
	m = treeRowPressKeys(t, next.(*Model), "G")
	treeRowRequireCursorOn(t, m, "Application "+app.Name)
	return m
}
