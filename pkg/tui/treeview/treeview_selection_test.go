package treeview

import "testing"

func TestS5_SetSelectedIndexStaysOnARow(t *testing.T) {
	v := p5OneApp(100, 30)
	last := v.VisibleCount() - 1
	for idx, want := range map[int]int{-3: 0, 0: 0, last: last, last + 1: last, 99: last} {
		v.SetSelectedIndex(idx)
		if v.SelectedIndex() != want || v.SelectedUID != v.order[want].uid {
			t.Errorf("SetSelectedIndex(%d): cursor on row %d %q, want row %d", idx, v.SelectedIndex(), v.SelectedUID, want)
		}
	}
}

func TestS5_VisibleCountLeavesOutCollapsedRows(t *testing.T) {
	v := p5OneApp(100, 30)
	before := v.VisibleCount()
	p5Collapse(t, v, "demo::dep")
	if hidden := before - v.VisibleCount(); hidden != 3 {
		t.Errorf("collapsing a node with 3 descendants hides %d rows, want 3", hidden)
	}
}

func TestS5_SelectedResourceNamesTheCursorRow(t *testing.T) {
	v := p6RichApp()
	v.SetSelectedIndex(p5Index(t, v, "demo::dep"))
	group, kind, namespace, name, ok := v.SelectedResource()
	got := [4]string{group, kind, namespace, name}
	if want := [4]string{"apps", "Deployment", "prod", "web"}; got != want || !ok {
		t.Errorf("SelectedResource() = %v %v, want %v true", got, ok, want)
	}
	for _, idx := range []int{-1, v.VisibleCount()} {
		v.selIdx = idx
		if _, _, _, _, ok := v.SelectedResource(); ok {
			t.Errorf("cursor at %d: ok is true for a row that does not exist", idx)
		}
	}
}

func TestS5_ApplicationRowsCannotBeSelected(t *testing.T) {
	v := p5TwoApps(100, 30)
	for _, uid := range []string{"demo::__app_root__", "alpha::child"} {
		v.SetSelectedIndex(p5Index(t, v, uid))
		if v.ToggleSelection() || v.HasSelection() {
			t.Errorf("%s was selected", uid)
		}
	}
}

func TestS5_AMissingResourceCannotBeSelected(t *testing.T) {
	cases := []struct {
		status, health string
		missing        bool
	}{
		{" MISSING ", "", true},
		{"", " MISSING ", true},
		{"Missing", "Healthy", true},
		{"Synced", "Missing", true},
		{"Synced", "Healthy", false},
	}
	for _, c := range cases {
		v := p5OneApp(100, 30)
		v.SetSelectedIndex(p5Index(t, v, "demo::svc"))
		node := v.nodesByUID["demo::svc"]
		node.status, node.health = c.status, c.health
		if got := v.CurrentResourceIsMissing(); got != c.missing {
			t.Errorf("status %q health %q: missing is %v, want %v", c.status, c.health, got, c.missing)
		}
		if got := v.ToggleSelection(); got == c.missing {
			t.Errorf("status %q health %q: toggled is %v, want %v", c.status, c.health, got, !c.missing)
		}
	}
}
