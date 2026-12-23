package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

var r313App = model.App{Name: "payments-api", Sync: "Synced", Health: "Healthy", AutoSyncEnabled: true}

func r313ListModel(cols int) *Model {
	m := buildTestModelWithApps(cols, 30)
	m.state.UI.Sort = model.DefaultSortConfig()
	return m
}

func r313EndCell(t *testing.T, line, text string) int {
	t.Helper()
	plain := stripANSI(line)
	at := strings.LastIndex(plain, text)
	if at < 0 {
		t.Fatalf("no %q in %q", text, plain)
	}
	return lipgloss.Width(plain[:at+len(text)])
}

var r313StatusUnderLabel = map[string]string{" SYNC": "Synced", "HEALTH": "Healthy", "AUTO-SYNC": "Enabled"}

func r313CheckLabelEnds(t *testing.T, cols int) (checked int) {
	t.Helper()
	m := r313ListModel(cols)
	header, row := m.renderListHeader(), m.renderAppRow(r313App, false)
	for label, status := range r313StatusUnderLabel {
		at, want := r313EndCell(t, header, label), r313EndCell(t, row, status)
		if at != want {
			t.Errorf("%d columns: %s ends at cell %d, %s ends at cell %d", cols, label, at, status, want)
		}
		checked++
	}
	return checked
}

func TestR313_AppListHeaderLabelsEndWhereTheStatusTextsEnd(t *testing.T) {
	const narrowestWithLabels = 51
	checked := 0
	for cols := narrowestWithLabels; cols <= 160; cols++ {
		checked += r313CheckLabelEnds(t, cols)
	}
	if checked < 300 {
		t.Fatalf("made %d checks, want at least 300", checked)
	}
}

func TestR313_AppListHeaderIsAsWideAsTheRows(t *testing.T) {
	const narrowestWithoutOverflow = 16
	for cols := narrowestWithoutOverflow; cols <= 160; cols++ {
		m := r313ListModel(cols)
		header, row := lipgloss.Width(m.renderListHeader()), lipgloss.Width(m.renderAppRow(r313App, false))
		if header != row || row != m.contentInnerWidth() {
			t.Errorf("%d columns: header %d cells, row %d cells, want both %d", cols, header, row, m.contentInnerWidth())
		}
	}
}

func TestR313_StylingARowNeverMakesItWiderThanTheList(t *testing.T) {
	m := r313ListModel(100)
	app := r313App
	app.Name = "tab\tthat-the-style-turns-into-spaces"
	unclipped := lipgloss.Width(selectedStyle.Render(app.Name)) - lipgloss.Width(app.Name)
	if unclipped <= 0 {
		t.Fatalf("the scenario needs a style that makes the name wider, got %d more cells", unclipped)
	}
	if got, want := lipgloss.Width(m.renderAppRow(app, true)), m.contentInnerWidth(); got != want {
		t.Fatalf("the styled row is %d cells wide, want %d", got, want)
	}
}

func TestR313_CheckedScopesAreHighlightedWithoutTheCursor(t *testing.T) {
	for _, tc := range []struct {
		view  model.View
		check func(*model.SelectionState, map[string]bool)
	}{
		{model.ViewClusters, func(s *model.SelectionState, set map[string]bool) { s.ScopeClusters = set }},
		{model.ViewNamespaces, func(s *model.SelectionState, set map[string]bool) { s.ScopeNamespaces = set }},
		{model.ViewProjects, func(s *model.SelectionState, set map[string]bool) { s.ScopeProjects = set }},
	} {
		t.Run(fmt.Sprint(tc.view), func(t *testing.T) {
			m := r313ListModel(100)
			m.state.Navigation.View = tc.view
			tc.check(&m.state.Selections, map[string]bool{"checked": true})
			highlight := styleOpening(selectedStyle.Render)
			if row := m.renderSimpleRow("checked", false); !strings.HasPrefix(row, highlight) {
				t.Errorf("the checked row has no highlight: %q", row)
			}
			if row := m.renderSimpleRow("other", false); strings.Contains(row, highlight) {
				t.Errorf("a row that is not checked has a highlight: %q", row)
			}
		})
	}
}

func TestR313_ANameTooLongForASimpleListEndsInAnEllipsis(t *testing.T) {
	m := r313ListModel(40)
	m.state.Navigation.View = model.ViewProjects
	width := m.contentInnerWidth()
	if got, want := m.renderSimpleRow(strings.Repeat("n", width+1), false), strings.Repeat("n", width-3)+"..."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
