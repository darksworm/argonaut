package treeview

import (
	"slices"
	"testing"
)

func TestS5_SetDataShowsOnlyTheTreeOfTheCurrentApp(t *testing.T) {
	v := p5NewView(100, 30)
	v.SetAppMeta("one", "Healthy", "Synced")
	v.SetData(p5DemoTree())
	v.SetSelectedIndex(v.VisibleCount() - 1)

	v.SetAppMeta("two", "Healthy", "Synced")
	v.SetData(p5Tree(p5Res{uid: "job", kind: "Job", name: "migrate"}))

	var rows []string
	for _, n := range v.order {
		rows = append(rows, n.uid)
	}
	if want := []string{"two::__app_root__", "two::job"}; !slices.Equal(rows, want) {
		t.Errorf("rows are %v, want %v", rows, want)
	}
	if v.SelectedUID != "two::__app_root__" {
		t.Errorf("cursor on %q, want the root of the new app", v.SelectedUID)
	}
}
