package treeview

import (
	"maps"
	"testing"
)

func TestTreeFollow_CursorStaysOnItsResourceWhenARowAboveGoesAway(t *testing.T) {
	v := p5TwoApps(100, 30)
	v.SetSelectedIndex(p5Index(t, v, "demo::pod2"))

	v.UpsertAppTree("demo", p6DemoTreeWithout("pod1"))

	if v.SelectedUID != "demo::pod2" || v.order[v.SelectedIndex()].uid != "demo::pod2" {
		t.Errorf("cursor on row %d %q, want it to stay on demo::pod2", v.SelectedIndex(), v.SelectedUID)
	}
}

func TestTreeFollow_CursorGoesToANearRowWhenItsResourceGoesAway(t *testing.T) {
	cases := []struct {
		name, cursor string
		gone         []string
		want         string
	}{
		{"the next row", "demo::pod1", []string{"pod1"}, "demo::pod2"},
		{"the next row, when a row far above goes too", "demo::pod1", []string{"cm", "pod1"}, "demo::pod2"},
		{"the row below its whole branch", "demo::pod1", []string{"dep", "rs", "pod1", "pod2"}, "demo::svc"},
		{"the last row, when it was the last one", "demo::svc", []string{"svc"}, "demo::pod2"},
		{"the app row, when the app is empty", "demo::svc", []string{"dep", "rs", "pod1", "pod2", "svc", "cm"}, "demo::__app_root__"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := p5TwoApps(100, 30)
			v.SetSelectedIndex(p5Index(t, v, c.cursor))

			v.UpsertAppTree("demo", p6DemoTreeWithout(c.gone...))

			if v.SelectedUID != c.want || v.SelectedIndex() != p5Index(t, v, c.want) {
				t.Errorf("cursor on row %d %q, want %s", v.SelectedIndex(), v.SelectedUID, c.want)
			}
		})
	}
}

func TestTreeFollow_AResourceThatLeavesTheTreeLosesItsMark(t *testing.T) {
	v := p5TwoApps(100, 30)
	p5Select(t, v, "demo::pod1", "demo::cm", "alpha::jpod")

	v.UpsertAppTree("demo", p6DemoTreeWithout("pod1"))

	if want := map[string]bool{"demo::cm": true, "alpha::jpod": true}; !maps.Equal(v.selectedUIDs, want) {
		t.Errorf("marks on %v, want %v", v.selectedUIDs, want)
	}
}

func TestTreeFollow_AHiddenResourceKeepsItsMark(t *testing.T) {
	hide := map[string]func(v *TreeView){
		"in a folded row":   func(v *TreeView) { p5Collapse(t, v, "demo::rs") },
		"beside the filter": func(v *TreeView) { v.SetFilter("settings") },
	}
	for name, hideRow := range hide {
		t.Run(name, func(t *testing.T) {
			v := p5TwoApps(100, 30)
			p5Select(t, v, "demo::pod1")
			hideRow(v)

			v.UpsertAppTree("alpha", p5Tree())
			v.UpsertAppTree("demo", p6DemoTreeWithout("cm"))

			if want := map[string]bool{"demo::pod1": true}; !maps.Equal(v.selectedUIDs, want) {
				t.Errorf("marks on %v, want %v", v.selectedUIDs, want)
			}
		})
	}
}

func TestTreeFollow_ACursorOnTheFirstRowStaysOnTopWhileMoreAppsLoad(t *testing.T) {
	v := p5OneApp(100, 30)

	v.UpsertAppTree("alpha", p5Tree())

	if v.SelectedUID != "alpha::__app_root__" || v.SelectedIndex() != 0 {
		t.Errorf("cursor on row %d %q, want the first row, alpha", v.SelectedIndex(), v.SelectedUID)
	}
}
