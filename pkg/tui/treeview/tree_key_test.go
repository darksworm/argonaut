package treeview

import "testing"

type bu5KeyReaders struct {
	nodeApp, detailApp, detailUID, selectedApp string
}

func bu5ReadKey(t *testing.T, v *TreeView, key string) bu5KeyReaders {
	t.Helper()
	v.SetSelectedIndex(p5Index(t, v, key))
	detail, ok := v.SelectedResourceDetail()
	if !ok {
		t.Fatalf("%q reads as an app row, want a resource row", key)
	}
	return bu5KeyReaders{
		nodeApp:     v.SelectedNodeApp(),
		detailApp:   detail.AppName,
		detailUID:   detail.UID,
		selectedApp: tandemB2OnlySelectedApp(t, v),
	}
}

func TestTreeKey_OnlySelectedNodeAppReturnsAnEmptyAppName(t *testing.T) {
	v := p5NewView(100, 30)
	v.UpsertAppTree("", p5Tree(p5Res{uid: "dep", kind: "Deployment", name: "web"}))
	v.UpsertAppTree("team::web", p5Tree(p5Res{uid: "svc", kind: "Service", name: "web"}))
	v.SetAppMeta("shown", "", "")
	v.order = append(v.order, &treeNode{uid: "bare", kind: "Pod", name: "bare"})

	for key, want := range map[string]bu5KeyReaders{
		"::dep":          {nodeApp: "", detailApp: "shown", detailUID: "::dep", selectedApp: "shown"},
		"bare":           {nodeApp: "shown", detailApp: "shown", detailUID: "bare", selectedApp: "shown"},
		"team::web::svc": {nodeApp: "team", detailApp: "team", detailUID: "web::svc", selectedApp: "team"},
	} {
		if got := bu5ReadKey(t, v, key); got != want {
			t.Errorf("key %q reads as %+v, want %+v", key, got, want)
		}
	}
}

func TestTreeKey_AppRowIsFoundWhenTheAppNameHoldsTheSeparator(t *testing.T) {
	for _, app := range []string{"plain", "double::colon", ""} {
		v := p5NewView(100, 30)
		v.UpsertAppTree(app, p5Tree(p5Res{uid: "dep", kind: "Deployment", name: "web"}))
		v.SetSelectedIndex(0)
		if _, ok := v.SelectedResourceDetail(); ok || !v.IsSelectedSyntheticRoot() {
			t.Errorf("app %q: its row reads as a resource (detail %v, app row %v)", app, ok, v.IsSelectedSyntheticRoot())
		}
		v.SetSelectedIndex(1)
		if _, ok := v.SelectedResourceDetail(); !ok || v.IsSelectedSyntheticRoot() {
			t.Errorf("app %q: its resource reads as the app row", app)
		}
	}
}
