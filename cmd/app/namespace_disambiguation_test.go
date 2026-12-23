package main

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func TestResCommand_CursorPos_PreservesNamespace(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	nsArgocd := "argocd"
	nsTeamA := "team-a"
	m.state.Apps = []model.App{
		{Name: "my-app", AppNamespace: &nsArgocd},
		{Name: "my-app", AppNamespace: &nsTeamA},
	}
	m.state.Navigation.View = model.ViewApps
	m.state.Navigation.SelectedIdx = 1

	m.state.Mode = model.ModeCommand
	m.inputComponents.SetCommandValue("r")
	m.state.UI.Command = "r"

	newModel, _ := m.handleEnhancedCommandModeKeys(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = newModel.(*Model)

	if m.state.Navigation.View != model.ViewTree {
		t.Fatalf("expected ViewTree after :r command, got %s", m.state.Navigation.View)
	}
	if m.state.UI.TreeApp == nil {
		t.Fatal("expected TreeApp to be set after :r command")
	}
	if m.state.UI.TreeApp.AppNamespace == nil || *m.state.UI.TreeApp.AppNamespace != nsTeamA {
		t.Errorf("expected TreeApp.AppNamespace %q (the app under the cursor, not the first my-app in the list), got %v",
			nsTeamA, m.state.UI.TreeApp.AppNamespace)
	}
}

func TestHandleOpenK9s_UsesAppNamespaceForClusterLookup(t *testing.T) {
	dir := t.TempDir()
	kubeconfigPath := filepath.Join(dir, "kubeconfig")
	content := `
apiVersion: v1
kind: Config
contexts:
  - name: cluster-b
    context:
      cluster: cluster-b
      user: user-b
clusters:
  - name: cluster-b
    cluster:
      server: https://cluster-b.example.com:6443
users:
  - name: user-b
    user:
      token: test
current-context: cluster-b
`
	if err := os.WriteFile(kubeconfigPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write kubeconfig: %v", err)
	}
	t.Setenv("KUBECONFIG", kubeconfigPath)

	m := buildSyncTestModel(100, 30)

	nsArgocd := "argocd"
	nsTeamA := "team-a"
	clusterWithoutContext := "cluster-a"
	clusterWithContext := "cluster-b"
	m.state.Apps = []model.App{
		{Name: "my-app", AppNamespace: &nsArgocd, ClusterID: &clusterWithoutContext},
		{Name: "my-app", AppNamespace: &nsTeamA, ClusterID: &clusterWithContext},
	}

	m.state.UI.TreeApp = &model.TreeAppInfo{
		Name:         "my-app",
		AppNamespace: &nsTeamA,
	}
	m.state.Navigation.View = model.ViewTree

	m.treeView = treeview.NewTreeView(0, 0)
	ns := "default"
	healthy := "Healthy"
	resourceOpenedThroughItsCluster := api.ResourceNode{
		UID: "d1", Kind: "Deployment", Name: "my-deploy", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy},
	}
	tree := api.ResourceTree{Nodes: []api.ResourceNode{resourceOpenedThroughItsCluster}}
	m.treeView.SetAppMeta("my-app", "Healthy", "Synced")
	m.treeView.UpsertAppTree("my-app", &tree)
	rowBelowTheApplicationRoot := 1
	m.treeView.SetSelectedIndex(rowBelowTheApplicationRoot)

	newModel, _ := m.handleOpenK9s()
	m = newModel.(*Model)

	if m.state.Mode == model.ModeK9sContextSelect {
		t.Errorf("expected context to be found (mode should not be ModeK9sContextSelect); " +
			"the wrong cluster (cluster-a) was likely used instead of cluster-b")
	}
}
