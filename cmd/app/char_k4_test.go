package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type k4Case struct {
	name   string
	setup  func(t *testing.T, m *Model)
	arrive []string
	press  string
	status bool
}

func k4Model(t *testing.T) *Model {
	t.Helper()
	srv, _ := charAPI(t)
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	t.Cleanup(func() { m.cleanupTreeWatchers() })
	return m
}

func k4Nodes() []api.ResourceNode {
	ns := "argocd"
	var nodes []api.ResourceNode
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("child-%02d", i)
		nodes = append(nodes, api.ResourceNode{UID: name, Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: name, Namespace: &ns})
	}
	teamB := "team-b"
	return append(nodes,
		api.ResourceNode{UID: "web", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "web", Namespace: &teamB},
		api.ResourceNode{UID: "settings", Version: "v1", Kind: "ConfigMap", Name: "settings", Namespace: &ns})
}

func k4SelectRow(t *testing.T, m *Model, row string) {
	t.Helper()
	for i := 0; i < m.treeView.VisibleCount(); i++ {
		m.treeView.SetSelectedIndex(i)
		_, k, _, n, ok := m.treeView.SelectedResource()
		if ok && k+"/"+n == row && !m.treeView.IsSelectedSyntheticRoot() {
			return
		}
	}
	t.Fatalf("the tree has no row %s", row)
}

func k4ScrolledTree(t *testing.T, m *Model, row string) {
	t.Helper()
	app := m.state.UI.TreeApp
	m.treeView = m.newTreeView()
	m.treeView.SetAppMeta(app.Name, "Healthy", "Synced")
	m.treeView.UpsertAppTree(app.Name, &api.ResourceTree{Nodes: k4Nodes()})
	k4SelectRow(t, m, row)
	m.treeNav.SetItemCount(m.treeView.VisibleCount())
	m.treeNav.SetViewportHeight(10)
	m.treeNav.SetCursor(m.treeView.SelectedIndex())
	if m.treeNav.Cursor() == 0 || m.treeNav.ScrollOffset() == 0 {
		t.Fatalf("the tree is not scrolled: %s", k4Scroll(m))
	}
}

func k4ApiTree(row string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.setTreeApp(m.state.Apps[1])
		k4ScrolledTree(t, m, row)
	}
}

func k4ChildTree(t *testing.T, m *Model) {
	k4ApiTree("Application/web")(t, m)
	k4Press(t, m, "enter")
	if app := m.state.UI.TreeApp; app == nil || app.Name != "web" {
		t.Fatalf("enter did not open the child tree: %s", k4Place(m))
	}
	k4ScrolledTree(t, m, "ConfigMap/settings")
}

func k4All(setups ...func(t *testing.T, m *Model)) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		for _, setup := range setups {
			setup(t, m)
		}
	}
}

func k4Checked(names ...string) func(t *testing.T, m *Model) {
	return func(_ *testing.T, m *Model) { m.state.Selections.SelectedApps = model.StringSetFromSlice(names) }
}

func k4Listed(apps []model.App) func(t *testing.T, m *Model) {
	return func(_ *testing.T, m *Model) {
		m.state.Apps = apps
		m.state.Index = model.BuildAppIndex(apps)
	}
}

func k4Send(t *testing.T, m *Model, key tea.KeyPressMsg) tea.Cmd {
	t.Helper()
	next, cmd := m.Update(key)
	if next != tea.Model(m) {
		t.Fatalf("key %q replaced the model", key.String())
	}
	return cmd
}

func k4Press(t *testing.T, m *Model, press string) tea.Cmd {
	t.Helper()
	if !strings.HasPrefix(press, ":") {
		return k4Send(t, m, charKey(press))
	}
	for _, r := range press {
		k4Send(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := ":" + m.inputComponents.GetCommandValue(); got != press {
		t.Fatalf("typed %q, the command bar holds %q", press, got)
	}
	return k4Send(t, m, charKey("enter"))
}

func k4Scroll(m *Model) string {
	return fmt.Sprintf("tree cursor %d, scroll offset %d", m.treeNav.Cursor(), m.treeNav.ScrollOffset())
}

func k4Place(m *Model) string {
	place := fmt.Sprintf("%s view", m.state.Navigation.View)
	if app := m.state.UI.TreeApp; app != nil {
		place += fmt.Sprintf(" of %s/%s", *app.AppNamespace, app.Name)
	}
	if m.treeLoading {
		place += ", tree loading"
	}
	if m.paneOpen() {
		place += ", side pane open"
	}
	return place
}

func k4Status(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "status: none\n"
	}
	msg, ok := charRunWithTimeout(t, cmd).(model.StatusChangeMsg)
	if !ok {
		t.Fatal("the command returned no status")
	}
	return fmt.Sprintf("status: %s\n", msg.Status)
}

func k4Run(t *testing.T, c k4Case) string {
	t.Helper()
	m := k4Model(t)
	c.setup(t, m)
	for _, key := range c.arrive {
		k4Press(t, m, key)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### %s\n", c.name)
	fmt.Fprintf(&b, "before: %s; %s\n", k4Scroll(m), k4Place(m))
	cmd := k4Press(t, m, c.press)
	fmt.Fprintf(&b, "press %s\n", c.press)
	fmt.Fprintf(&b, "after: %s; %s\n", k4Scroll(m), k4Place(m))
	if c.status {
		b.WriteString(k4Status(t, cmd))
	}
	return b.String() + "\n"
}

func k4Golden(t *testing.T, golden string, cases []k4Case) {
	t.Helper()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	t.Setenv("ARGONAUT_LOG_FILE", filepath.Join(t.TempDir(), "argonaut.log"))
	var b strings.Builder
	for _, c := range cases {
		b.WriteString(k4Run(t, c))
	}
	compareWithGolden(t, golden, b.String())
}

func TestChar_K4_ResourcesCommandOneApp(t *testing.T) {
	tree := k4ApiTree("Application/web")
	k4Golden(t, "char_k4_resources_one_app", []k4Case{
		{name: "apps view after a scrolled tree, app at the cursor: reset", setup: tree, arrive: []string{"q"}, press: ":resources"},
		{name: "apps view after a scrolled tree, 1 app checked: reset", setup: tree, arrive: []string{"q", "down", "space"}, press: ":resources"},
		{name: "tree view, app named: reset", setup: tree, press: ":resources worker"},
		{name: "tree view, no app named: kept", setup: tree, press: ":resources", status: true},
		{name: "tree view, unknown app named: kept", setup: tree, press: ":resources nope"},
		{name: "apps view, no apps listed: kept", setup: k4All(tree, k4Listed(nil)), arrive: []string{"q"}, press: ":resources", status: true},
	})
}

func TestChar_K4_ResourcesCommandSeveralApps(t *testing.T) {
	tree := k4ApiTree("Application/web")
	k4Golden(t, "char_k4_resources_several_apps", []k4Case{
		{name: "apps view after a scrolled tree, 2 apps checked: reset", setup: tree, arrive: []string{"q", "space", "down", "space"}, press: ":resources"},
		{name: "tree view, 2 apps checked: reset", setup: k4All(tree, k4Checked("api", "worker")), press: ":resources"},
	})
}

func TestChar_K4_EnterInTree(t *testing.T) {
	k4Golden(t, "char_k4_enter_in_tree", []k4Case{
		{name: "child application: reset", setup: k4ApiTree("Application/web"), press: "enter"},
		{name: "child application that is not listed: kept", setup: k4ApiTree("Application/child-30"), press: "enter", status: true},
		{name: "resource, its events open: kept", setup: k4ApiTree("ConfigMap/settings"), press: "enter"},
	})
}

func TestChar_K4_EscInTree(t *testing.T) {
	k4Golden(t, "char_k4_esc_in_tree", []k4Case{
		{name: "child tree, back to the parent tree: reset", setup: k4ChildTree, press: "esc"},
		{name: "child tree, the parent is no longer listed: kept", setup: k4All(k4ChildTree, k4Listed(charApps()[2:])), press: "esc"},
		{name: "tree without a parent tree, back to the apps: kept", setup: k4ApiTree("Application/web"), press: "esc"},
	})
}
