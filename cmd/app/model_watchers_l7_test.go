package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestL7_OnlyLeavingTheTreeViewEndsTheTreeSession(t *testing.T) {
	for _, c := range []struct {
		from, to model.View
		ends     bool
	}{
		{model.ViewTree, model.ViewApps, true},
		{model.ViewTree, model.ViewTree, false},
		{model.ViewApps, model.ViewClusters, false},
		{model.ViewApps, model.ViewTree, false},
	} {
		m := tandemModel()
		m.state.Navigation.View = c.from
		stopped := false
		m.treeWatchCleanups = []func(){func() { stopped = true }}
		m.safeChangeView(c.to)
		if stopped != c.ends {
			t.Errorf("%s to %s: tree watch stopped = %v, want %v", c.from, c.to, stopped, c.ends)
		}
	}
}

func TestL7_ViewChangePutsTheListCursorBackOnTheFirstRow(t *testing.T) {
	m := tandemModel()
	m.listNav.SetItemCount(3)
	m.listNav.SetCursor(2)

	m.safeChangeView(model.ViewClusters)

	if got := m.listNav.Cursor(); got != 0 {
		t.Errorf("the list cursor is on row %d after a view change, want 0", got)
	}
}
