package treeview

import "testing"

func s5FilteredApps(query string) *TreeView {
	v := p5TwoApps(100, 30)
	v.SetFilter(query)
	return v
}

type s5MatchStep struct {
	name  string
	move  func() bool
	moved bool
	uid   string
	index int
}

func s5CheckMatchSteps(t *testing.T, v *TreeView, steps []s5MatchStep) {
	t.Helper()
	for i, s := range steps {
		if got := s.move(); got != s.moved {
			t.Errorf("step %d %s returned %v, want %v", i, s.name, got, s.moved)
		}
		if v.SelectedUID != s.uid || v.CurrentMatchIndex() != s.index {
			t.Errorf("step %d %s: cursor on %q at match %d, want %q at match %d", i, s.name, v.SelectedUID, v.CurrentMatchIndex(), s.uid, s.index)
		}
	}
}

func TestS5_MatchNavigationWrapsAtBothEnds(t *testing.T) {
	v := s5FilteredApps("migrate")
	s5CheckMatchSteps(t, v, []s5MatchStep{
		{"first", v.JumpToFirstMatch, true, "alpha::job", 1},
		{"next", v.NextMatch, true, "alpha::jpod", 2},
		{"next past the last", v.NextMatch, true, "alpha::job", 1},
		{"previous before the first", v.PrevMatch, true, "alpha::jpod", 2},
		{"first again", v.JumpToFirstMatch, true, "alpha::job", 1},
	})
}

func TestS5_MatchNavigationWithoutAMatchLeavesTheCursor(t *testing.T) {
	v := s5FilteredApps("no such resource")
	v.SetSelectedIndex(p5Index(t, v, "demo::svc"))
	s5CheckMatchSteps(t, v, []s5MatchStep{
		{"first", v.JumpToFirstMatch, false, "demo::svc", 0},
		{"next", v.NextMatch, false, "demo::svc", 0},
		{"previous", v.PrevMatch, false, "demo::svc", 0},
	})
}

func TestS5_FilterMatchesEveryFieldOfARowInAnyCase(t *testing.T) {
	v := p5NewView(100, 30)
	v.UpsertAppTree("shop", p5Tree(
		p5Res{uid: "db", kind: "StatefulSet", name: "Billing", ns: "Payments", health: "Degraded", status: "OutOfSync"},
		p5Res{uid: "cm", kind: "ConfigMap", name: "settings", ns: "prod", health: "Healthy", status: "Synced"},
	))
	for _, query := range []string{"statefulset", "billing", "payments", "degraded", "outofsync", "BILLING", "  billing "} {
		v.SetSelectedIndex(0)
		v.SetFilter(query)
		v.JumpToFirstMatch()
		if v.MatchCount() != 1 || v.SelectedUID != "shop::db" {
			t.Errorf("filter %q: %d matches, first on %q, want 1 on shop::db", query, v.MatchCount(), v.SelectedUID)
		}
	}
}
