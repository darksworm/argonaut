package main

import (
	"strings"
	"testing"
)

func styleOpening(render func(...string) string) string {
	return strings.SplitN(render("x"), "x", 2)[0]
}

func listLineWith(t *testing.T, list, name string) string {
	t.Helper()
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, name) {
			return line
		}
	}
	t.Fatalf("no list line holds %q:\n%s", name, list)
	return ""
}

func TestAppList_CursorOnASelectedRowStandsOutFromOtherSelectedRows(t *testing.T) {
	m := buildTestModelWithApps(100, 30)
	m.state.Selections.AddSelectedApp("app-a")
	m.state.Selections.AddSelectedApp("app-b")
	list := m.renderListView(10)

	cursorOpening := styleOpening(cursorOnSelectedStyle.Render)
	if cursorOpening == styleOpening(selectedStyle.Render) {
		t.Fatalf("cursor-on-selected and selected styles open alike: %q", cursorOpening)
	}
	if line := listLineWith(t, list, "app-b"); !strings.Contains(line, cursorOpening) {
		t.Errorf("cursor row app-b lacks the cursor-on-selected style %q: %q", cursorOpening, line)
	}
	if line := listLineWith(t, list, "app-a"); strings.Contains(line, cursorOpening) {
		t.Errorf("selected row app-a without the cursor has the cursor-on-selected style: %q", line)
	}
}
