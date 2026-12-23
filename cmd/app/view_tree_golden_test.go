package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestGolden_TreeView_SelectionStyle(t *testing.T) {
	m := buildBaseModel(100, 24)
	m.state.Navigation.View = "tree"
	ns := "ns-a"
	healthy := "Healthy"
	tree := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "d1", Kind: "Deployment", Name: "web", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "s1", Kind: "Service", Name: "web", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("demo-app", "Healthy", "Synced")
	m.treeView.SetData(&tree)

	out := m.renderTreePanel(12, m.state.Terminal.Cols)
	compareWithGolden(t, "tree_view_selection", out)
}

func TestGolden_TreeView_CtrlD_SingleResource(t *testing.T) {
	m := buildBaseModel(100, 24)
	m.state.Navigation.View = model.ViewTree
	m.state.Mode = model.ModeConfirmResourceDelete

	ns := "production"
	healthy := "Healthy"
	synced := "Synced"
	tree := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "d1", Kind: "Deployment", Name: "api-server", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "s1", Kind: "Service", Name: "api-server", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "cm1", Kind: "ConfigMap", Name: "app-config", Namespace: &ns, Health: &api.ResourceHealth{Status: &synced}},
	}}
	m.treeView.SetAppMeta("my-app", "Healthy", "Synced")
	m.treeView.SetData(&tree)

	m.treeView.SetSelectedIndex(1)

	appName := "my-app"
	m.state.Modals.ResourceDeleteAppName = &appName
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{
		{AppName: "my-app", Kind: "Deployment", Namespace: "production", Name: "api-server"},
	}
	m.state.Modals.ResourceDeleteCascade = true
	m.state.Modals.ResourceDeletePropagationPolicy = "foreground"
	m.state.Modals.ResourceDeleteConfirmationKey = ""
	m.state.Modals.ResourceDeleteLoading = false

	out := m.renderMainLayout()
	compareWithGolden(t, "tree_view_ctrld_single_resource", stripANSI(out))
}

func TestGolden_TreeView_CtrlD_MultiSelect(t *testing.T) {
	m := buildBaseModel(100, 24)
	m.state.Navigation.View = model.ViewTree
	m.state.Mode = model.ModeConfirmResourceDelete

	ns := "staging"
	healthy := "Healthy"
	tree := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "d1", Kind: "Deployment", Name: "frontend", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "d2", Kind: "Deployment", Name: "backend", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "s1", Kind: "Service", Name: "frontend-svc", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "s2", Kind: "Service", Name: "backend-svc", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("multi-app", "Healthy", "Synced")
	m.treeView.SetData(&tree)

	m.treeView.SetSelectedIndex(1)
	m.treeView.ToggleSelection()
	m.treeView.SetSelectedIndex(2)
	m.treeView.ToggleSelection()
	m.treeView.SetSelectedIndex(3)
	m.treeView.ToggleSelection()

	appName := "multi-app"
	m.state.Modals.ResourceDeleteAppName = &appName
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{
		{AppName: "multi-app", Kind: "Deployment", Namespace: "staging", Name: "frontend"},
		{AppName: "multi-app", Kind: "Deployment", Namespace: "staging", Name: "backend"},
		{AppName: "multi-app", Kind: "Service", Namespace: "staging", Name: "frontend-svc"},
	}
	m.state.Modals.ResourceDeleteCascade = true
	m.state.Modals.ResourceDeletePropagationPolicy = "background"
	m.state.Modals.ResourceDeleteConfirmationKey = ""
	m.state.Modals.ResourceDeleteLoading = false

	out := m.renderMainLayout()
	compareWithGolden(t, "tree_view_ctrld_multi_select", stripANSI(out))
}

func TestGolden_TreeView_CtrlD_HighlightPreserved(t *testing.T) {
	m := buildBaseModel(100, 24)
	m.state.Navigation.View = model.ViewTree
	m.state.Mode = model.ModeConfirmResourceDelete

	ns := "default"
	healthy := "Healthy"
	tree := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "d1", Kind: "Deployment", Name: "web", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "s1", Kind: "Service", Name: "web", Namespace: &ns, Health: &api.ResourceHealth{Status: &healthy}},
	}}
	m.treeView.SetAppMeta("highlight-test", "Healthy", "Synced")
	m.treeView.SetData(&tree)

	m.treeView.SetSelectedIndex(1)
	m.treeView.ToggleSelection()

	appName := "highlight-test"
	m.state.Modals.ResourceDeleteAppName = &appName
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{
		{AppName: "highlight-test", Kind: "Deployment", Namespace: "default", Name: "web"},
	}
	m.state.Modals.ResourceDeleteCascade = true
	m.state.Modals.ResourceDeletePropagationPolicy = "foreground"

	m.treeView.SetDesaturateMode(true)
	out := m.renderTreePanel(12, m.state.Terminal.Cols)
	compareWithGolden(t, "tree_view_ctrld_highlight_preserved", out)
}
