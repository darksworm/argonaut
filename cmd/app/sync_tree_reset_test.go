package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func TestSyncCompletedMsg_ResetsTreeView(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	ns := "default"
	healthy := "Healthy"
	treeA := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "a1", Kind: "Deployment", Name: "app-a-deploy", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("app-a", "Healthy", "Synced")
	m.treeView.UpsertAppTree("app-a", &treeA)

	if m.treeView.VisibleCount() == 0 {
		t.Fatal("Expected tree view to have app A data before sync")
	}

	m.state.Modals.ConfirmSyncWatch = true

	m.state.Apps = append(m.state.Apps, model.App{Name: "app-b"})

	msg := model.SyncCompletedMsg{AppName: "app-b", Success: true}
	newModel, _ := m.Update(msg)
	m = newModel.(*Model)

	if m.treeView == nil {
		t.Fatal("Expected tree view to exist after sync")
	}

	if m.treeView.VisibleCount() != 0 {
		t.Errorf("Expected fresh tree view with no data, got %d visible nodes", m.treeView.VisibleCount())
	}

	if m.state.Navigation.View != model.ViewTree {
		t.Errorf("Expected view to be ViewTree, got %s", m.state.Navigation.View)
	}

	if m.state.UI.TreeApp == nil || m.state.UI.TreeApp.Name != "app-b" {
		t.Errorf("Expected TreeApp.Name to be 'app-b', got %v", m.state.UI.TreeApp)
	}
}

func TestSyncCompletedMsg_WithoutWatch_DoesNotAffectTreeView(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	ns := "default"
	healthy := "Healthy"
	treeA := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "a1", Kind: "Deployment", Name: "app-a-deploy", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("app-a", "Healthy", "Synced")
	m.treeView.UpsertAppTree("app-a", &treeA)

	initialCount := m.treeView.VisibleCount()

	m.state.Modals.ConfirmSyncWatch = false

	msg := model.SyncCompletedMsg{AppName: "app-b", Success: true}
	newModel, _ := m.Update(msg)
	m = newModel.(*Model)

	if m.treeView.VisibleCount() != initialCount {
		t.Errorf("Expected tree view to be unchanged, had %d nodes, now has %d", initialCount, m.treeView.VisibleCount())
	}

	if m.state.Navigation.View == model.ViewTree {
		t.Error("Expected view to NOT change to tree when watch is disabled")
	}
}

func TestMultiSyncCompletedMsg_ResetsTreeView(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	ns := "default"
	healthy := "Healthy"
	treeA := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "a1", Kind: "Deployment", Name: "app-a-deploy", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("app-a", "Healthy", "Synced")
	m.treeView.UpsertAppTree("app-a", &treeA)

	if m.treeView.VisibleCount() == 0 {
		t.Fatal("Expected tree view to have app A data before sync")
	}

	m.state.Modals.ConfirmSyncWatch = true
	m.state.Selections.SelectedApps["app-b"] = true
	m.state.Selections.SelectedApps["app-c"] = true

	m.state.Apps = append(m.state.Apps,
		model.App{Name: "app-b"},
		model.App{Name: "app-c"},
	)

	msg := model.MultiSyncCompletedMsg{AppCount: 2, Success: true}
	newModel, _ := m.Update(msg)
	m = newModel.(*Model)

	if m.treeView == nil {
		t.Fatal("Expected tree view to exist after multi-sync")
	}

	if m.treeView.VisibleCount() != 0 {
		t.Errorf("Expected fresh tree view with no data, got %d visible nodes", m.treeView.VisibleCount())
	}

	if m.state.Navigation.View != model.ViewTree {
		t.Errorf("Expected view to be ViewTree, got %s", m.state.Navigation.View)
	}
}

func TestRollbackExecutedMsg_ResetsTreeView(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	ns := "default"
	healthy := "Healthy"
	treeA := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "a1", Kind: "Deployment", Name: "app-a-deploy", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("app-a", "Healthy", "Synced")
	m.treeView.UpsertAppTree("app-a", &treeA)

	if m.treeView.VisibleCount() == 0 {
		t.Fatal("Expected tree view to have app A data before rollback")
	}

	m.state.Apps = append(m.state.Apps, model.App{Name: "app-b"})

	msg := model.RollbackExecutedMsg{AppName: "app-b", Success: true, Watch: true}
	newModel, _ := m.Update(msg)
	m = newModel.(*Model)

	if m.treeView == nil {
		t.Fatal("Expected tree view to exist after rollback")
	}

	if m.treeView.VisibleCount() != 0 {
		t.Errorf("Expected fresh tree view with no data, got %d visible nodes", m.treeView.VisibleCount())
	}

	if m.state.Navigation.View != model.ViewTree {
		t.Errorf("Expected view to be ViewTree, got %s", m.state.Navigation.View)
	}

	if m.state.UI.TreeApp == nil || m.state.UI.TreeApp.Name != "app-b" {
		t.Errorf("Expected TreeApp.Name to be 'app-b', got %v", m.state.UI.TreeApp)
	}
}

func TestSyncCompletedMsg_WithNamespace_OpensCorrectApp(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	nsArgocd := "argocd"
	nsTeamA := "team-a"
	m.state.Apps = []model.App{
		{Name: "my-app", AppNamespace: &nsArgocd},
		{Name: "my-app", AppNamespace: &nsTeamA},
	}
	m.state.Modals.ConfirmSyncWatch = true

	msg := model.SyncCompletedMsg{AppName: "my-app", AppNamespace: &nsTeamA, Success: true}
	newModel, _ := m.Update(msg)
	m = newModel.(*Model)

	if m.state.Navigation.View != model.ViewTree {
		t.Fatalf("expected ViewTree, got %s", m.state.Navigation.View)
	}
	if m.state.UI.TreeApp == nil || m.state.UI.TreeApp.AppNamespace == nil || *m.state.UI.TreeApp.AppNamespace != nsTeamA {
		t.Errorf("expected TreeApp.AppNamespace %q, got %v", nsTeamA, m.state.UI.TreeApp)
	}
}

func TestRollbackExecutedMsg_WithNamespace_OpensCorrectApp(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	nsArgocd := "argocd"
	nsTeamA := "team-a"
	m.state.Apps = []model.App{
		{Name: "my-app", AppNamespace: &nsArgocd},
		{Name: "my-app", AppNamespace: &nsTeamA},
	}

	msg := model.RollbackExecutedMsg{AppName: "my-app", AppNamespace: &nsTeamA, Success: true, Watch: true}
	newModel, _ := m.Update(msg)
	m = newModel.(*Model)

	if m.state.Navigation.View != model.ViewTree {
		t.Fatalf("expected ViewTree, got %s", m.state.Navigation.View)
	}
	if m.state.UI.TreeApp == nil || m.state.UI.TreeApp.AppNamespace == nil || *m.state.UI.TreeApp.AppNamespace != nsTeamA {
		t.Errorf("expected TreeApp.AppNamespace %q, got %v", nsTeamA, m.state.UI.TreeApp)
	}
}

func buildSyncTestModel(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Mode = model.ModeNormal
	m.state.Navigation.View = model.ViewApps
	m.state.Navigation.SelectedIdx = 0

	m.treeView = treeview.NewTreeView(0, 0)

	m.state.Server = &model.Server{BaseURL: "https://argo.example.com"}
	m.state.APIVersion = "v2.10.3"

	return m
}
