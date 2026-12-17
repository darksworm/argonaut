package model

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Characterization tests for slice P12 (index and state helpers). They pin
// what BuildAppIndex, scopeFilter, ScopedNamespaces, ScopedProjects and
// NewAppState do today, so the refactor can show it changes nothing.

func p12Str(s string) *string { return &s }

// p12Apps holds 2 apps named "web" in different namespaces, first and last
// in the list (ADR-0004), an app whose dimension pointers all point at "",
// and an app with all of them nil.
func p12Apps() []App {
	return []App{
		{Name: "web", ClusterLabel: p12Str("prod"), Namespace: p12Str("team-a"), Project: p12Str("alpha"), ApplicationSet: p12Str("set-1")},
		{Name: "api", ClusterLabel: p12Str("prod"), Namespace: p12Str("team-b"), Project: p12Str("beta")},
		{Name: "db", ClusterLabel: p12Str("dev"), Namespace: p12Str("team-a"), Project: p12Str("alpha"), ApplicationSet: p12Str("set-2")},
		{Name: "blank", ClusterLabel: p12Str(""), Namespace: p12Str(""), Project: p12Str(""), ApplicationSet: p12Str("")},
		{Name: "bare"},
		{Name: "cache", ClusterLabel: p12Str("dev"), Namespace: p12Str("team-c"), Project: p12Str("gamma"), ApplicationSet: p12Str("set-1")},
		{Name: "web", ClusterLabel: p12Str("dev"), Namespace: p12Str("team-b"), Project: p12Str("beta"), ApplicationSet: p12Str("set-2")},
	}
}

func p12Set(values ...string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func TestChar_P12_BuildAppIndex(t *testing.T) {
	idx := BuildAppIndex(p12Apps())
	want := &AppIndex{
		Clusters:         []string{"dev", "prod"},
		Namespaces:       []string{"team-a", "team-b", "team-c"},
		Projects:         []string{"alpha", "beta", "gamma"},
		ApplicationSets:  []string{"set-1", "set-2"},
		ByCluster:        map[string][]int{"prod": {0, 1}, "dev": {2, 5, 6}},
		ByNamespace:      map[string][]int{"team-a": {0, 2}, "team-b": {1, 6}, "team-c": {5}},
		ByProject:        map[string][]int{"alpha": {0, 2}, "beta": {1, 6}, "gamma": {5}},
		ByApplicationSet: map[string][]int{"set-1": {0, 5}, "set-2": {2, 6}},
		// Keyed by name only: the last-listed "web" wins (board finding of 2026-12-15).
		NameToIndex: map[string]int{"web": 6, "api": 1, "db": 2, "blank": 3, "bare": 4, "cache": 5},
		Total:       7,
	}
	if !reflect.DeepEqual(idx, want) {
		t.Fatalf("BuildAppIndex:\n got %#v\nwant %#v", idx, want)
	}
}

func TestChar_P12_BuildAppIndexEmpty(t *testing.T) {
	for name, apps := range map[string][]App{"nil": nil, "empty": {}, "only blank and bare": p12Apps()[3:5]} {
		idx := BuildAppIndex(apps)
		p12CheckEmptyIndex(t, name, idx)
		if idx.NameToIndex == nil || idx.Total != len(apps) || len(idx.NameToIndex) != len(apps) {
			t.Errorf("%s: NameToIndex=%#v Total=%d", name, idx.NameToIndex, idx.Total)
		}
	}
}

// p12CheckEmptyIndex checks that the dimension lists and maps of idx are
// empty but not nil.
func p12CheckEmptyIndex(t *testing.T, name string, idx *AppIndex) {
	t.Helper()
	for dim, got := range map[string][]string{"Clusters": idx.Clusters, "Namespaces": idx.Namespaces, "Projects": idx.Projects, "ApplicationSets": idx.ApplicationSets} {
		if got == nil || len(got) != 0 {
			t.Errorf("%s: %s = %#v, want a non-nil empty slice", name, dim, got)
		}
	}
	for dim, got := range map[string]map[string][]int{"ByCluster": idx.ByCluster, "ByNamespace": idx.ByNamespace, "ByProject": idx.ByProject, "ByApplicationSet": idx.ByApplicationSet} {
		if got == nil || len(got) != 0 {
			t.Errorf("%s: %s = %#v, want a non-nil empty map", name, dim, got)
		}
	}
}

// p12Expected is the spec of scopeFilter: app i is in when, for every
// non-empty scope, the scope holds the app's value with true.
func p12Expected(apps []App, scopes [4]map[string]bool) []int {
	result := []int{}
	for i, app := range apps {
		if p12InScopes(app, scopes) {
			result = append(result, i)
		}
	}
	return result
}

func p12InScopes(app App, scopes [4]map[string]bool) bool {
	values := [4]*string{app.ClusterLabel, app.Namespace, app.Project, app.ApplicationSet}
	for d, scope := range scopes {
		v := ""
		if values[d] != nil {
			v = *values[d]
		}
		if len(scope) > 0 && (v == "" || !scope[v]) {
			return false
		}
	}
	return true
}

type p12ScopeCase struct {
	name   string
	scopes [4]map[string]bool
	want   []int
}

func p12ScopeCases() []p12ScopeCase {
	return []p12ScopeCase{
		{"no scope", [4]map[string]bool{}, []int{0, 1, 2, 3, 4, 5, 6}},
		{"empty maps", [4]map[string]bool{{}, {}, {}, {}}, []int{0, 1, 2, 3, 4, 5, 6}},
		{"cluster", [4]map[string]bool{p12Set("prod"), nil, nil, nil}, []int{0, 1}},
		{"namespace", [4]map[string]bool{nil, p12Set("team-b"), nil, nil}, []int{1, 6}},
		{"project", [4]map[string]bool{nil, nil, p12Set("alpha"), nil}, []int{0, 2}},
		{"appset", [4]map[string]bool{nil, nil, nil, p12Set("set-2")}, []int{2, 6}},
		{"cluster+namespace", [4]map[string]bool{p12Set("dev"), p12Set("team-b"), nil, nil}, []int{6}},
		{"cluster+project", [4]map[string]bool{p12Set("prod"), nil, p12Set("beta"), nil}, []int{1}},
		{"cluster+appset", [4]map[string]bool{p12Set("dev"), nil, nil, p12Set("set-1")}, []int{5}},
		{"namespace+project", [4]map[string]bool{nil, p12Set("team-a"), p12Set("alpha"), nil}, []int{0, 2}},
		{"namespace+appset", [4]map[string]bool{nil, p12Set("team-a"), nil, p12Set("set-1")}, []int{0}},
		{"project+appset", [4]map[string]bool{nil, nil, p12Set("beta"), p12Set("set-2")}, []int{6}},
		{"cluster+namespace+project", [4]map[string]bool{p12Set("prod"), p12Set("team-a"), p12Set("alpha"), nil}, []int{0}},
		{"cluster+namespace+appset", [4]map[string]bool{p12Set("dev"), p12Set("team-a", "team-c"), nil, p12Set("set-1")}, []int{5}},
		{"cluster+project+appset", [4]map[string]bool{p12Set("dev"), nil, p12Set("alpha", "beta"), p12Set("set-2")}, []int{2, 6}},
		{"namespace+project+appset", [4]map[string]bool{nil, p12Set("team-b"), p12Set("beta"), p12Set("set-2")}, []int{6}},
		{"all four", [4]map[string]bool{p12Set("dev"), p12Set("team-b"), p12Set("beta"), p12Set("set-2")}, []int{6}},
		{"all four, no match", [4]map[string]bool{p12Set("prod"), p12Set("team-b"), p12Set("beta"), p12Set("set-2")}, []int{}},
		{"false entries only", [4]map[string]bool{{"prod": false}, nil, nil, nil}, []int{}},
		{"false namespace only", [4]map[string]bool{nil, {"team-a": false}, nil, nil}, []int{}},
		{"false project only", [4]map[string]bool{nil, nil, {"alpha": false}, nil}, []int{}},
		{"false appset only", [4]map[string]bool{nil, nil, nil, {"set-1": false}}, []int{}},
		{"mixed true and false", [4]map[string]bool{{"prod": false, "dev": true}, nil, nil, nil}, []int{2, 5, 6}},
		{"unknown value", [4]map[string]bool{p12Set("nowhere"), nil, nil, nil}, []int{}},
		{"empty-string value", [4]map[string]bool{p12Set(""), nil, nil, nil}, []int{}},
	}
}

func TestChar_P12_ScopeFilterTable(t *testing.T) {
	idx := BuildAppIndex(p12Apps())
	for _, tc := range p12ScopeCases() {
		got := idx.scopeFilter(tc.scopes[0], tc.scopes[1], tc.scopes[2], tc.scopes[3])
		if got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

// TestChar_P12_ScopeFilterAllCombinations crosses 6 scope shapes over the 4
// dimensions (1296 cases) and compares with the spec in p12Expected.
func TestChar_P12_ScopeFilterAllCombinations(t *testing.T) {
	apps := p12Apps()
	idx := BuildAppIndex(apps)
	values := [4][2]string{{"prod", "dev"}, {"team-a", "team-b"}, {"alpha", "beta"}, {"set-1", "set-2"}}
	for n := 0; n < 6*6*6*6; n++ {
		var scopes [4]map[string]bool
		for d, k := 0, n; d < 4; d, k = d+1, k/6 {
			scopes[d] = p12ScopeShape(k%6, values[d])
		}
		got := idx.scopeFilter(scopes[0], scopes[1], scopes[2], scopes[3])
		if want := p12Expected(apps, scopes); !reflect.DeepEqual(got, want) {
			t.Errorf("scopes %v: got %v, want %v", scopes, got, want)
		}
	}
}

// p12ScopeShape returns scope shape k of 6: nil, empty, one value, one false
// value, two values, and a false and a true value.
func p12ScopeShape(k int, v [2]string) map[string]bool {
	return []map[string]bool{nil, {}, p12Set(v[0]), {v[0]: false}, p12Set(v[0], v[1]), {v[0]: false, v[1]: true}}[k]
}

func TestChar_P12_ScopeFilterBadIndex(t *testing.T) {
	cases := map[string]*AppIndex{
		"cluster":   {Total: 1, ByCluster: map[string][]int{"x": {3}}},
		"namespace": {Total: 1, ByNamespace: map[string][]int{"x": {3}}},
		"project":   {Total: 1, ByProject: map[string][]int{"x": {3}}},
		"appset":    {Total: 1, ByApplicationSet: map[string][]int{"x": {3}}},
	}
	scopes := map[string][4]map[string]bool{
		"cluster": {p12Set("x"), nil, nil, nil}, "namespace": {nil, p12Set("x"), nil, nil},
		"project": {nil, nil, p12Set("x"), nil}, "appset": {nil, nil, nil, p12Set("x")},
	}
	for name, idx := range cases {
		s := scopes[name]
		got := p12Panic(func() { idx.scopeFilter(s[0], s[1], s[2], s[3]) })
		if !strings.Contains(got, "index out of range [3] with length 1") {
			t.Errorf("%s: panic = %q", name, got)
		}
	}
	// A matched index below Total with Total past the apps still comes back.
	idx := &AppIndex{Total: 3, ByCluster: map[string][]int{"x": {2, 0}}}
	if got := idx.scopeFilter(p12Set("x"), nil, nil, nil); !reflect.DeepEqual(got, []int{0, 2}) {
		t.Errorf("unsorted index list: got %v", got)
	}
	if got := (&AppIndex{}).scopeFilter(nil, nil, nil, nil); got == nil || len(got) != 0 {
		t.Errorf("zero index: got %#v", got)
	}
}

func p12Panic(fn func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	fn()
	return "no panic"
}

type p12ListCase struct {
	name   string
	apps   []App
	cl, ns map[string]bool
	want   []string
}

func p12NamespaceCases(apps []App) []p12ListCase {
	all := []string{"team-a", "team-b", "team-c"}
	return []p12ListCase{
		{"nil scope gives all", apps, nil, nil, all},
		{"empty scope gives all", apps, map[string]bool{}, nil, all},
		{"prod", apps, p12Set("prod"), nil, []string{"team-a", "team-b"}},
		{"dev", apps, p12Set("dev"), nil, all},
		{"false entry", apps, map[string]bool{"prod": false}, nil, []string{}},
		{"mixed", apps, map[string]bool{"prod": false, "dev": true}, nil, all},
		{"unknown cluster", apps, p12Set("nowhere"), nil, []string{}},
		{"apps shorter than the index", apps[:6], p12Set("dev"), nil, []string{"team-a", "team-c"}},
		{"no apps", nil, p12Set("dev"), nil, []string{}},
	}
}

func TestChar_P12_ScopedNamespaces(t *testing.T) {
	apps := p12Apps()
	idx := BuildAppIndex(apps)
	for _, tc := range p12NamespaceCases(apps) {
		got := idx.ScopedNamespaces(tc.apps, tc.cl)
		if got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %#v, want %#v", tc.name, got, tc.want)
		}
	}
	if got := idx.ScopedNamespaces(apps, nil); &got[0] != &idx.Namespaces[0] {
		t.Errorf("empty scope must return the index's own slice")
	}
}

func TestChar_P12_ScopedNamespacesOddInput(t *testing.T) {
	// A cluster entry whose app has no namespace adds nothing.
	odd := &AppIndex{ByCluster: map[string][]int{"x": {0, 1}}}
	oddApps := []App{{Name: "nil-ns"}, {Name: "empty-ns", Namespace: p12Str("")}}
	if got := odd.ScopedNamespaces(oddApps, p12Set("x")); got == nil || len(got) != 0 {
		t.Errorf("apps without namespace: got %#v", got)
	}
	var nilIdx *AppIndex
	if got := nilIdx.ScopedNamespaces(p12Apps(), p12Set("prod")); got != nil {
		t.Errorf("nil index: got %#v", got)
	}
}

func p12ProjectCases(apps []App) []p12ListCase {
	all := []string{"alpha", "beta", "gamma"}
	return []p12ListCase{
		{"no scopes", apps, nil, nil, all},
		{"empty scopes", apps, map[string]bool{}, map[string]bool{}, all},
		{"cluster", apps, p12Set("prod"), nil, []string{"alpha", "beta"}},
		{"namespace", apps, nil, p12Set("team-b"), []string{"beta"}},
		{"both", apps, p12Set("dev"), p12Set("team-a", "team-c"), []string{"alpha", "gamma"}},
		{"false cluster", apps, map[string]bool{"dev": false}, nil, []string{}},
		{"false namespace", apps, nil, map[string]bool{"team-a": false}, []string{}},
		{"no match", apps, p12Set("prod"), p12Set("team-c"), []string{}},
		{"apps shorter than the index", apps[:6], p12Set("dev"), nil, []string{"alpha", "gamma"}},
		{"no apps", nil, p12Set("dev"), nil, []string{}},
	}
}

func TestChar_P12_ScopedProjects(t *testing.T) {
	apps := p12Apps()
	idx := BuildAppIndex(apps)
	for _, tc := range p12ProjectCases(apps) {
		got := idx.ScopedProjects(tc.apps, tc.cl, tc.ns)
		if got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %#v, want %#v", tc.name, got, tc.want)
		}
	}
	for _, empty := range []map[string]bool{nil, {}} {
		if got := idx.ScopedProjects(apps, empty, empty); &got[0] != &idx.Projects[0] {
			t.Errorf("empty scopes must return the index's own slice")
		}
	}
}

func TestChar_P12_ScopedProjectsOddInput(t *testing.T) {
	odd := &AppIndex{Total: 2, ByNamespace: map[string][]int{"x": {0, 1}}}
	oddApps := []App{{Name: "nil-proj"}, {Name: "empty-proj", Project: p12Str("")}}
	if got := odd.ScopedProjects(oddApps, nil, p12Set("x")); got == nil || len(got) != 0 {
		t.Errorf("apps without project: got %#v", got)
	}
	var nilIdx *AppIndex
	if got := nilIdx.ScopedProjects(p12Apps(), p12Set("prod"), nil); got != nil {
		t.Errorf("nil index: got %#v", got)
	}
}

// TestChar_P12_ScopedListsAreSorted runs the scoped lists over a larger
// index so map order cannot leak into the output.
func TestChar_P12_ScopedListsAreSorted(t *testing.T) {
	var apps []App
	for i := 0; i < 40; i++ {
		apps = append(apps, App{
			Name:         fmt.Sprintf("app-%d", i%7),
			ClusterLabel: p12Str(fmt.Sprintf("c%d", i%3)),
			Namespace:    p12Str(fmt.Sprintf("ns-%02d", (i*7)%13)),
			Project:      p12Str(fmt.Sprintf("p-%02d", (i*5)%11)),
		})
	}
	idx := BuildAppIndex(apps)
	for _, got := range [][]string{
		idx.ScopedNamespaces(apps, p12Set("c0", "c2")),
		idx.ScopedProjects(apps, p12Set("c1"), nil),
		idx.ScopedProjects(apps, nil, p12Set("ns-01", "ns-05", "ns-09")),
		idx.Clusters, idx.Namespaces, idx.Projects,
	} {
		if !sort.StringsAreSorted(got) || len(got) == 0 {
			t.Errorf("not sorted or empty: %v", got)
		}
	}
	if got := idx.ScopedProjects(apps, p12Set("c1"), p12Set("ns-00", "ns-03")); !reflect.DeepEqual(got, []string{"p-07", "p-10"}) {
		t.Errorf("c1 projects in ns-00 and ns-03: %v", got)
	}
}

func TestChar_P12_NewAppStateSubStates(t *testing.T) {
	s := NewAppState()
	if s.Mode != ModeNormal {
		t.Errorf("Mode = %q", s.Mode)
	}
	if s.Terminal != (TerminalState{Rows: 24, Cols: 80}) {
		t.Errorf("Terminal = %#v", s.Terminal)
	}
	if !reflect.DeepEqual(s.Navigation, NavigationState{View: ViewApps}) {
		t.Errorf("Navigation = %#v", s.Navigation)
	}
	if !reflect.DeepEqual(s.UI, UIState{Sort: DefaultSortConfig()}) {
		t.Errorf("UI = %#v", s.UI)
	}
	if !reflect.DeepEqual(s.Modals, ModalState{ConfirmSyncWatch: true}) {
		t.Errorf("Modals = %#v", s.Modals)
	}
	if !reflect.DeepEqual(s.Selections, *NewSelectionState()) {
		t.Errorf("Selections = %#v", s.Selections)
	}
}

func TestChar_P12_NewAppStateTopLevel(t *testing.T) {
	s := NewAppState()
	if s.Apps == nil || len(s.Apps) != 0 {
		t.Errorf("Apps = %#v, want a non-nil empty slice", s.Apps)
	}
	if s.Server != nil || s.Index != nil || s.APIVersion != "" || s.ContextNames != nil {
		t.Errorf("Server=%v Index=%v APIVersion=%q ContextNames=%v", s.Server, s.Index, s.APIVersion, s.ContextNames)
	}
	if s.Diff != nil || s.Rollback != nil || s.Events != nil || s.CurrentError != nil || s.ErrorState != nil {
		t.Errorf("Diff=%v Rollback=%v Events=%v CurrentError=%v ErrorState=%v", s.Diff, s.Rollback, s.Events, s.CurrentError, s.ErrorState)
	}
	if s.SavedNavigation != nil || s.SavedSelections != nil {
		t.Errorf("SavedNavigation=%v SavedSelections=%v", s.SavedNavigation, s.SavedSelections)
	}
}

func TestChar_P12_NewAppStateIsFresh(t *testing.T) {
	a, b := NewAppState(), NewAppState()
	a.Selections.AddCluster("prod")
	a.Selections.AddSelectedApp("web")
	a.Apps = append(a.Apps, App{Name: "web"})
	a.Modals.ConfirmSyncWatch = false
	if len(b.Selections.ScopeClusters) != 0 || len(b.Selections.SelectedApps) != 0 || len(b.Apps) != 0 || !b.Modals.ConfirmSyncWatch {
		t.Errorf("states share data: %v %v %v %v", b.Selections.ScopeClusters, b.Selections.SelectedApps, b.Apps, b.Modals.ConfirmSyncWatch)
	}
	for name, set := range map[string]map[string]bool{
		"ScopeClusters": b.Selections.ScopeClusters, "ScopeNamespaces": b.Selections.ScopeNamespaces,
		"ScopeProjects": b.Selections.ScopeProjects, "ScopeApplicationSets": b.Selections.ScopeApplicationSets,
		"SelectedApps": b.Selections.SelectedApps,
	} {
		if set == nil {
			t.Errorf("%s is nil", name)
		}
	}
}
