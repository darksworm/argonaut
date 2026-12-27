package treeview

import (
	"maps"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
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

func TestTreeFollow_ACursorOnTheFirstRowFollowsItsAppWhenALiveUpdateReordersTheApps(t *testing.T) {
	v := p5TwoApps(100, 30)
	v.SetSort(model.SortConfig{Field: model.SortFieldName, Direction: model.SortDesc})
	v.SetSelectedIndex(0)

	v.UpsertAppTree("alpha", p5Tree())

	if v.SelectedUID != "demo::__app_root__" || v.SelectedIndex() != p5Index(t, v, "demo::__app_root__") {
		t.Errorf("cursor on row %d %q, want it to stay on demo", v.SelectedIndex(), v.SelectedUID)
	}
}

func TestTreeFollow_CursorStaysOnItsRowOfAResourceWithTwoParents(t *testing.T) {
	shared := p5Res{uid: "shared", kind: "Pod", name: "shared", parents: []string{"a", "b"}}
	parentA, parentB := p5Res{uid: "a", kind: "Deployment", name: "a"}, p5Res{uid: "b", kind: "Deployment", name: "b"}
	aboveBoth := p5Res{uid: "top", kind: "ConfigMap", name: "0"}
	for _, underB := range []bool{false, true} {
		v := p5NewView(100, 30)
		v.UpsertAppTree("demo", p5Tree(aboveBoth, parentA, parentB, shared))
		cursor := p5Index(t, v, "demo::a") + 1
		if underB {
			cursor = p5Index(t, v, "demo::b") + 1
		}
		v.SetSelectedIndex(cursor)

		v.UpsertAppTree("demo", p5Tree(aboveBoth, parentA, parentB, shared))
		if v.SelectedIndex() != cursor {
			t.Errorf("under b %t: the same tree again moved the cursor from row %d to %d", underB, cursor, v.SelectedIndex())
		}

		v.SetSelectedIndex(cursor)
		v.UpsertAppTree("demo", p5Tree(parentA, parentB, shared))
		if v.SelectedIndex() != cursor-1 || v.SelectedUID != "demo::shared" {
			t.Errorf("under b %t: a row above is gone, cursor on row %d %q, want row %d", underB, v.SelectedIndex(), v.SelectedUID, cursor-1)
		}
	}
}

func TestTreeFollow_AResourceWithANewParentKeepsTheCursor(t *testing.T) {
	v := p5NewView(100, 30)
	a, b := p5Res{uid: "a", kind: "Deployment", name: "a"}, p5Res{uid: "b", kind: "Deployment", name: "b"}
	v.UpsertAppTree("demo", p5Tree(a, b, p5Res{uid: "pod", kind: "Pod", name: "pod", parents: []string{"a"}}))
	v.SetSelectedIndex(p5Index(t, v, "demo::pod"))

	v.UpsertAppTree("demo", p5Tree(a, b, p5Res{uid: "pod", kind: "Pod", name: "pod", parents: []string{"b"}}))

	if v.SelectedUID != "demo::pod" || v.SelectedIndex() != p5Index(t, v, "demo::pod") {
		t.Errorf("cursor on row %d %q, want it to stay on the pod, now under b", v.SelectedIndex(), v.SelectedUID)
	}
}

func TestTreeFollow_CursorStaysUnderItsParentWhenACopyOfTheResourceAppearsAbove(t *testing.T) {
	v := p5NewView(100, 30)
	a, b := p5Res{uid: "a", kind: "Deployment", name: "a"}, p5Res{uid: "b", kind: "Deployment", name: "b"}
	x := p5Res{uid: "x", kind: "Pod", name: "x", parents: []string{"a"}}
	v.UpsertAppTree("demo", p5Tree(a, x, b, p5Res{uid: "shared", kind: "Pod", name: "shared", parents: []string{"b"}}))
	v.SetSelectedIndex(p5Index(t, v, "demo::shared"))

	v.UpsertAppTree("demo", p5Tree(a, b, p5Res{uid: "shared", kind: "Pod", name: "shared", parents: []string{"a", "b"}}))

	if want := p5Index(t, v, "demo::b") + 1; v.SelectedIndex() != want || v.SelectedUID != "demo::shared" {
		t.Errorf("cursor on row %d %q, want row %d, shared under b", v.SelectedIndex(), v.SelectedUID, want)
	}
}

func TestTreeFollow_CursorGoesToANearRowWhenItsCopyOfTheResourceGoesAway(t *testing.T) {
	v := p5NewView(100, 30)
	a, b := p5Res{uid: "a", kind: "Deployment", name: "a"}, p5Res{uid: "b", kind: "Deployment", name: "b"}
	v.UpsertAppTree("demo", p5Tree(a, b, p5Res{uid: "shared", kind: "Pod", name: "shared", parents: []string{"a", "b"}}))
	v.SetSelectedIndex(p5Index(t, v, "demo::a") + 1)

	v.UpsertAppTree("demo", p5Tree(b, p5Res{uid: "shared", kind: "Pod", name: "shared", parents: []string{"b"}}))

	if v.SelectedUID != "demo::b" {
		t.Errorf("cursor on row %d %q, want b, the row below the copy that is gone", v.SelectedIndex(), v.SelectedUID)
	}
}

func TestTreeFollow_CursorStaysOnItsCopyOfAResourceWhenTheTreeIsSorted(t *testing.T) {
	v := p5NewView(100, 30)
	a, b := p5Res{uid: "a", kind: "Deployment", name: "a"}, p5Res{uid: "b", kind: "Deployment", name: "b"}
	v.UpsertAppTree("demo", p5Tree(a, b, p5Res{uid: "shared", kind: "Pod", name: "shared", parents: []string{"a", "b"}}))
	v.SetSelectedIndex(p5Index(t, v, "demo::b") + 1)

	v.SetSort(model.SortConfig{Field: model.SortFieldName, Direction: model.SortDesc})

	if want := p5Index(t, v, "demo::b") + 1; v.SelectedIndex() != want || v.SelectedUID != "demo::shared" {
		t.Errorf("cursor on row %d %q, want row %d, shared under b", v.SelectedIndex(), v.SelectedUID, want)
	}
}
