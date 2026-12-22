package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func s1Update(t *testing.T, m *Model, msg any) *Model {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(*Model)
}

func TestS1_TreeOpenedByASyncWatch_IsDrawnInTheActiveTheme(t *testing.T) {
	tandemKeepTheme(t)
	currentPalette = theme.FromName("dracula")
	m := tandemModel()
	m.state.Modals.ConfirmSyncWatch = true

	m = s1Update(t, m, model.SyncCompletedMsg{AppName: "api", AppNamespace: charStr("argocd"), Success: true})

	unthemed := &Model{treeView: treeview.NewTreeView(0, 0)}
	themed := &Model{treeView: treeview.NewTreeView(0, 0)}
	themed.treeView.ApplyTheme(currentPalette)
	want := tandemRenderedTree(themed)
	if want == tandemRenderedTree(unthemed) {
		t.Fatal("setup: the active theme draws the tree like no theme at all")
	}
	if got := tandemRenderedTree(m); got != want {
		t.Errorf("tree after a sync with watch = %q, want the active theme's %q", got, want)
	}
}

func TestS1_SyncWatchOpenedFromARollbackTree_EscDoesNotReopenTheRollback(t *testing.T) {
	m := buildEventsPaneTestModel()
	m.state.Navigation.View = model.ViewApps
	m.state.UI.TreeApp = nil
	ns := charStr("test-namespace")
	m = s1Update(t, m, model.RollbackExecutedMsg{AppName: "test-app", AppNamespace: ns, Success: true, Watch: true})
	if m.rollbackWatchApp == nil {
		t.Fatal("setup: the rollback did not mark its tree")
	}
	m.state.Modals.ConfirmSyncWatch = true

	m = s1Update(t, m, model.SyncCompletedMsg{AppName: "test-app", AppNamespace: ns, Success: true})
	next, _ := m.handleKeyMsg(testKeyMsg("esc"))
	m = next.(*Model)

	if m.state.Mode == model.ModeRollback || m.state.Navigation.View != model.ViewApps {
		t.Errorf("after esc: mode = %s, view = %s, want the apps list without the rollback", m.state.Mode, m.state.Navigation.View)
	}
}

func TestS1_WatchingASameNamedAppInAnotherNamespace_SavesAReturnPoint(t *testing.T) {
	for name, openNamespace := range map[string]*string{
		"open tree has another namespace": charStr("team-a"),
		"open tree has no namespace":      nil,
	} {
		t.Run(name, func(t *testing.T) {
			m := tandemModel()
			m.state.Navigation.View = model.ViewTree
			m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: openNamespace}
			saved := len(m.state.SavedNavigation)

			m = s1Update(t, m, model.RollbackExecutedMsg{AppName: "web", AppNamespace: charStr("team-b"), Success: true, Watch: true})

			if got := len(m.state.SavedNavigation); got != saved+1 {
				t.Errorf("saved navigation entries = %d, want %d", got, saved+1)
			}
		})
	}
}

func TestS1_ActionOnAnUnlistedApp_ReloadsTheTreeInItsNamespace(t *testing.T) {
	m := tandemModel()

	app := m.resolveActionRefreshApp(model.ResourceActionExecutedMsg{
		AppName: "unlisted",
		Target:  model.ResourceActionTarget{AppNamespace: charStr("team-c")},
	})

	if app.Name != "unlisted" || app.AppNamespace == nil || *app.AppNamespace != "team-c" {
		t.Errorf("app to reload = %+v, want unlisted in team-c", app)
	}
}
