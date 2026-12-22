package treeview

import (
	"fmt"
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
)

type tandemB2App struct {
	name       string
	readBackAs string
	resource   string
	uid        string
}

func tandemB2Apps() []tandemB2App {
	apps := []tandemB2App{
		{name: "plain-app", readBackAs: "plain-app"},
		{name: "argocd/team-app", readBackAs: "argocd/team-app"},
		{name: "приложение-應用-é", readBackAs: "приложение-應用-é"},
		{name: "one:colon", readBackAs: "one:colon"},
		{name: "double::colon", readBackAs: "double"},
		{name: "colon-at-the-end:", readBackAs: "colon-at-the-end"},
	}
	for i := range apps {
		apps[i].resource = fmt.Sprintf("resource-%d", i)
		apps[i].uid = fmt.Sprintf("uid-%d", i)
	}
	return apps
}

func tandemB2ViewOf(apps []tandemB2App) *TreeView {
	v := NewTreeView(100, 40)
	for _, app := range apps {
		v.UpsertAppTree(app.name, &api.ResourceTree{Nodes: []api.ResourceNode{
			{Kind: "ConfigMap", Name: app.resource, Version: "v1", UID: app.uid},
		}})
	}
	return v
}

type tandemB2Row struct{ kind, name string }

func tandemB2MoveTo(t *testing.T, v *TreeView, row tandemB2Row) {
	t.Helper()
	for i := 0; i < v.VisibleCount(); i++ {
		v.SetSelectedIndex(i)
		if _, kind, _, name, ok := v.SelectedResource(); ok && row == (tandemB2Row{kind, name}) {
			return
		}
	}
	t.Fatalf("the tree shows no %s %q", row.kind, row.name)
}

func tandemB2OnlySelectedApp(t *testing.T, v *TreeView) string {
	t.Helper()
	selected := v.GetSelectedResources()
	if len(selected) != 1 {
		t.Fatalf("GetSelectedResources returns %d resources, want 1", len(selected))
	}
	return selected[0].AppName
}

func tandemB2AppsReadBack(t *testing.T, v *TreeView, app tandemB2App) map[string]string {
	t.Helper()
	read := map[string]string{}
	appRow, resourceRow := tandemB2Row{"Application", app.name}, tandemB2Row{"ConfigMap", app.resource}
	tandemB2MoveTo(t, v, appRow)
	read["SelectedNodeApp on the app row"] = v.SelectedNodeApp()
	tandemB2MoveTo(t, v, resourceRow)
	read["SelectedNodeApp on a resource row"] = v.SelectedNodeApp()
	read["GetSelectedResources of the cursor row"] = tandemB2OnlySelectedApp(t, v)
	detail, _ := v.SelectedResourceDetail()
	read["SelectedResourceDetail"] = detail.AppName
	if app.name == app.readBackAs && detail.UID != app.uid {
		t.Errorf("app %q: SelectedResourceDetail returns the uid %q, want %q", app.name, detail.UID, app.uid)
	}
	if !v.ToggleSelection() {
		t.Fatalf("%s cannot be selected", app.resource)
	}
	tandemB2MoveTo(t, v, appRow)
	read["GetSelectedResources of a selected row"] = tandemB2OnlySelectedApp(t, v)
	v.ClearSelection()
	return read
}

func tandemB2CheckReadBack(t *testing.T, app tandemB2App, read map[string]string) {
	t.Helper()
	for reader, got := range read {
		if got != app.readBackAs {
			t.Errorf("app %q: %s returns %q, want %q", app.name, reader, got, app.readBackAs)
		}
	}
}

func TestTandem_NodeKeyRoundTrip(t *testing.T) {
	apps := tandemB2Apps()
	v := tandemB2ViewOf(apps)
	checked := 0
	for _, app := range apps {
		read := tandemB2AppsReadBack(t, v, app)
		tandemB2CheckReadBack(t, app, read)
		checked += len(read)
	}
	if checked < 30 {
		t.Fatalf("read back %d app names, want at least 30", checked)
	}
}
