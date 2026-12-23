package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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

func treeRowReportPaneFetches(cmd tea.Cmd, due chan<- model.PaneFetchDueMsg) {
	switch msg := cmd().(type) {
	case model.PaneFetchDueMsg:
		due <- msg
	case tea.BatchMsg:
		for _, each := range msg {
			go treeRowReportPaneFetches(each, due)
		}
	}
}

func treeRowWaitForPaneFetch(t *testing.T, cmd tea.Cmd) model.PaneFetchDueMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("the pane moved without a command that loads its data")
	}
	due := make(chan model.PaneFetchDueMsg, 1)
	go treeRowReportPaneFetches(cmd, due)
	select {
	case msg := <-due:
		return msg
	case <-time.After(charCmdTimeout):
		t.Fatal("the pane moved but never loads its data")
		return model.PaneFetchDueMsg{}
	}
}

func treeRowRequirePaneLoads(t *testing.T, m *Model, retarget tea.Cmd) {
	t.Helper()
	due := treeRowWaitForPaneFetch(t, retarget)
	apiLog := h4API(t, m)
	_, fetch := m.Update(due)
	for _, load := range charRunWithTimeout(t, fetch).(tea.BatchMsg) {
		charRunWithTimeout(t, load)
	}
	if got := sameNameRequestedApps(t, apiLog); !slices.Equal(got, []string{"team-b/web", "team-b/web"}) {
		t.Errorf("want the events and the details of team-b/web, got requests for %q", got)
	}
}

func TestTreeEventsPane_LoadsTheRowThatASearchJumpsTo(t *testing.T) {
	jumps := map[string]struct{ before, key string }{
		"enter": {"/ w e b", "enter"},
		"n":     {treeRowSearchForAppRows, "n"},
		"N":     {treeRowSearchForAppRows, "N"},
	}
	for name, jump := range jumps {
		t.Run(name, func(t *testing.T) {
			m, _ := treeRowModel(t, []string{"argocd/api", "team-b/web"})
			m = treeRowPressKeys(t, m, jump.before)

			next, retarget := m.handleKeyMsg(charKey(jump.key))

			treeRowRequireCursorOn(t, next.(*Model), "Application web")
			treeRowRequirePaneLoads(t, next.(*Model), retarget)
		})
	}
}

func TestTreeEventsPane_LoadsTheRowThatALiveUpdatePutsUnderTheCursor(t *testing.T) {
	m, _ := treeRowModel(t, []string{"argocd/api", "team-b/web"})
	m = treeRowPressKeys(t, m, "down")

	next, retarget := m.Update(model.ResourceTreeStreamMsg{AppName: "api", AppNamespace: "argocd", TreeJSON: []byte(`{"nodes":[]}`)})

	treeRowRequireCursorOn(t, next.(*Model), "Application web")
	treeRowRequirePaneLoads(t, next.(*Model), retarget)
}
