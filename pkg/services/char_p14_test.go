package services

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func p14Ptr(s string) *string { return &s }

// p14SameNameApps holds 2 apps named web in different namespaces (ADR-0004).
func p14SameNameApps() []interface{} {
	return []interface{}{
		model.App{Name: "web", AppNamespace: p14Ptr("team-a"), Namespace: p14Ptr("team-a")},
		model.App{Name: "web", AppNamespace: p14Ptr("team-b"), Namespace: p14Ptr("team-b")},
	}
}

func p14View(v model.View) *model.View { return &v }

func p14Set(keys ...string) map[string]bool {
	set := map[string]bool{}
	for _, k := range keys {
		set[k] = true
	}
	return set
}

type p14DrillCase struct {
	name  string
	view  model.View
	items []interface{}
	idx   int
	want  *NavigationUpdate
}

func p14Drill(view model.View, scope map[string]bool) *NavigationUpdate {
	u := &NavigationUpdate{ShouldResetNavigation: true, ShouldClearLowerLevelSelections: true}
	switch view {
	case model.ViewNamespaces:
		u.ScopeClusters = scope
	case model.ViewProjects:
		u.ScopeNamespaces = scope
	case model.ViewApps:
		u.ScopeProjects = scope
	}
	u.NewView = p14View(view)
	return u
}

var p14DrillCases = []p14DrillCase{
	{"clusters", model.ViewClusters, []interface{}{"c0", "c1"}, 1, p14Drill(model.ViewNamespaces, p14Set("c1"))},
	{"namespaces", model.ViewNamespaces, []interface{}{"ns"}, 0, p14Drill(model.ViewProjects, p14Set("ns"))},
	{"projects", model.ViewProjects, []interface{}{"p"}, 0, p14Drill(model.ViewApps, p14Set("p"))},
	{"appsets", model.ViewApplicationSets, []interface{}{"set"}, 0, &NavigationUpdate{
		NewView: p14View(model.ViewApps), ScopeApplicationSets: p14Set("set"),
		ShouldResetNavigation: true, ShouldClearLowerLevelSelections: true}},
	{"apps view", model.ViewApps, []interface{}{"a"}, 0, nil},
	{"tree view", model.ViewTree, []interface{}{"a"}, 0, nil},
	{"contexts view", model.ViewContexts, []interface{}{"a"}, 0, nil},
	{"unknown view", model.View("x"), []interface{}{"a"}, 0, nil},
	{"idx = len", model.ViewClusters, []interface{}{"c0"}, 1, nil},
	{"idx < 0", model.ViewClusters, []interface{}{"c0"}, -1, nil},
	{"no items", model.ViewClusters, nil, 0, nil},
	{"nil item", model.ViewClusters, []interface{}{nil}, 0, nil},
	{"app value", model.ViewClusters, p14SameNameApps(), 0, p14Drill(model.ViewNamespaces, p14Set("web"))},
	{"second same-name app", model.ViewClusters, p14SameNameApps(), 1, p14Drill(model.ViewNamespaces, p14Set("web"))},
	{"app pointer", model.ViewNamespaces, []interface{}{&model.App{Name: "api"}}, 0, p14Drill(model.ViewProjects, p14Set("api"))},
	{"nil app pointer", model.ViewNamespaces, []interface{}{(*model.App)(nil)}, 0, p14Drill(model.ViewProjects, p14Set(""))},
	{"int item", model.ViewProjects, []interface{}{42}, 0, p14Drill(model.ViewApps, p14Set(""))},
	{"empty string", model.ViewProjects, []interface{}{""}, 0, p14Drill(model.ViewApps, p14Set(""))},
}

func TestChar_P14_DrillDown(t *testing.T) {
	svc := NewNavigationService()
	for _, tc := range p14DrillCases {
		got := svc.DrillDown(tc.view, "ignored-selected-item", tc.items, tc.idx)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %s, want %s", tc.name, p14Fmt(got), p14Fmt(tc.want))
		}
	}
}

func p14Fmt(u *NavigationUpdate) string {
	if u == nil {
		return "nil"
	}
	view := "nil"
	if u.NewView != nil {
		view = string(*u.NewView)
	}
	return fmt.Sprintf("view=%s %+v", view, *u)
}

func TestChar_P14_DrillDownFreshValues(t *testing.T) {
	svc := NewNavigationService()
	items := []interface{}{"c1"}
	a := svc.DrillDown(model.ViewClusters, nil, items, 0)
	b := svc.DrillDown(model.ViewClusters, nil, items, 0)
	if a.NewView == b.NewView {
		t.Fatalf("2 calls share the NewView pointer")
	}
	*a.NewView = model.ViewTree
	a.ScopeClusters["extra"] = true
	if *b.NewView != model.ViewNamespaces || len(b.ScopeClusters) != 1 {
		t.Fatalf("2 calls share state: %v %v", *b.NewView, b.ScopeClusters)
	}
	if a.SelectedApps != nil || a.ScopeNamespaces != nil {
		t.Fatalf("unset scopes are not nil")
	}
}

type p14ToggleCase struct {
	name    string
	view    model.View
	items   []interface{}
	idx     int
	current map[string]bool
	want    *SelectionUpdate
}

func p14Sel(keys ...string) *SelectionUpdate { return &SelectionUpdate{SelectedApps: p14Set(keys...)} }

var p14ToggleCases = []p14ToggleCase{
	{"select", model.ViewApps, []interface{}{model.App{Name: "web"}}, 0, p14Set("other"), p14Sel("other", "web")},
	{"deselect", model.ViewApps, []interface{}{model.App{Name: "web"}}, 0, p14Set("other", "web"), p14Sel("other")},
	{"stored false", model.ViewApps, []interface{}{model.App{Name: "web"}}, 0, map[string]bool{"web": false}, p14Sel("web")},
	{"nil current", model.ViewApps, []interface{}{model.App{Name: "web"}}, 0, nil, p14Sel("web")},
	{"pointer", model.ViewApps, []interface{}{&model.App{Name: "api"}}, 0, nil, p14Sel("api")},
	{"pointer to an app with a namespace", model.ViewApps, []interface{}{&model.App{Name: "api", AppNamespace: p14Ptr("team-a")}}, 0, nil, p14Sel("team-a/api")},
	{"nil pointer", model.ViewApps, []interface{}{(*model.App)(nil)}, 0, nil, p14Sel("")},
	{"string item", model.ViewApps, []interface{}{"web"}, 0, p14Set(""), p14Sel()},
	{"second item", model.ViewApps, []interface{}{model.App{Name: "a"}, model.App{Name: "b"}}, 1, nil, p14Sel("b")},
	{"first same-name app", model.ViewApps, p14SameNameApps(), 0, nil, p14Sel("team-a/web")},
	{"second same-name app joins the first", model.ViewApps, p14SameNameApps(), 1, p14Set("team-a/web"), p14Sel("team-a/web", "team-b/web")},
	{"clusters view", model.ViewClusters, []interface{}{model.App{Name: "web"}}, 0, nil, nil},
	{"tree view", model.ViewTree, []interface{}{model.App{Name: "web"}}, 0, nil, nil},
	{"idx = len", model.ViewApps, []interface{}{model.App{Name: "web"}}, 1, nil, nil},
	{"idx < 0", model.ViewApps, []interface{}{model.App{Name: "web"}}, -1, nil, nil},
	{"nil item", model.ViewApps, []interface{}{nil}, 0, nil, nil},
}

func TestChar_P14_ToggleSelection(t *testing.T) {
	svc := NewNavigationService()
	for _, tc := range p14ToggleCases {
		got := svc.ToggleSelection(tc.view, model.App{Name: "ignored"}, tc.items, tc.idx, tc.current)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestChar_P14_ToggleSelectionCopiesInput(t *testing.T) {
	svc := NewNavigationService()
	current := p14Set("web", "other")
	items := []interface{}{model.App{Name: "web"}}
	got := svc.ToggleSelection(model.ViewApps, nil, items, 0, current)
	if !reflect.DeepEqual(current, p14Set("web", "other")) {
		t.Fatalf("input map changed: %v", current)
	}
	got.SelectedApps["new"] = true
	if current["new"] {
		t.Fatalf("result shares the input map")
	}
	again := svc.ToggleSelection(model.ViewApps, nil, items, 0, got.SelectedApps)
	if !reflect.DeepEqual(again.SelectedApps, p14Set("web", "other", "new")) {
		t.Fatalf("second toggle = %v", again.SelectedApps)
	}
}
