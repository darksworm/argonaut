package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func treeRowRequirePaneOn(t *testing.T, m *Model, want treeRowPlace) {
	t.Helper()
	owner := want.ownerApp()
	if m.state.Events == nil {
		t.Fatal("the events pane is closed")
	}
	target := m.state.Events.Target
	if target.AppName != owner.Name || target.AppNamespace != appNamespaceOrEmpty(owner.AppNamespace) {
		t.Errorf("want the pane on %s, got %s/%s", owner.CheckKey(), target.AppNamespace, target.AppName)
	}
	wantResource := strings.TrimPrefix(want.row, "Service ")
	if strings.HasPrefix(want.row, "Application ") {
		wantResource = ""
	}
	if target.Resource.Name != wantResource {
		t.Errorf("want the pane on resource %q, got %q", wantResource, target.Resource.Name)
	}
}

func TestTreeEventsPane_ShowsTheRowUnderTheCursor(t *testing.T) {
	for _, place := range treeRowPlaces() {
		t.Run(place.String(), func(t *testing.T) {
			m, _ := treeRowModelAt(t, place)

			treeRowRequirePaneOn(t, m, place)
		})
	}
}

func TestTreeEventsPane_FollowsWhenALiveUpdatePutsAnotherRowUnderTheCursor(t *testing.T) {
	for _, update := range treeRowLiveUpdates() {
		t.Run(update.String(), func(t *testing.T) {
			m, _ := treeRowAfterLiveUpdate(t, update)

			treeRowRequirePaneOn(t, m, treeRowPlace{row: update.rowAfter, owner: update.ownerAfter})
		})
	}
}

func TestTreeEventsPane_OpenedBeforeAnyTreeLoadedShowsTheRowUnderTheCursor(t *testing.T) {
	for _, loadOrder := range [][]string{{"argocd/api", "team-b/web"}, {"team-b/web", "argocd/api"}} {
		t.Run(strings.Join(loadOrder, " then "), func(t *testing.T) {
			m := sameNameCheckedModel(t, sameNameNamespacesOf(loadOrder)...)
			next, _ := m.handleOpenResourcesForSelection()
			m = sameNameFeedKeys(t, next.(*Model), "e")
			for _, shown := range loadOrder {
				app := treeRowApp(shown)
				next, _ = m.Update(model.ResourceTreeLoadedMsg{AppName: app.Name, AppNamespace: *app.AppNamespace, TreeJSON: []byte(`{"nodes":[]}`), SwitchEpoch: m.switchEpoch})
				m = next.(*Model)
			}

			treeRowRequirePaneOn(t, m, treeRowPlace{row: "Application api", owner: "argocd/api"})
		})
	}
}
