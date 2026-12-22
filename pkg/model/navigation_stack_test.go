package model

import (
	"reflect"
	"testing"
)

func drilledDownTwice() *AppState {
	s := NewAppState()
	s.Navigation.SelectedIdx = 3
	s.UI.SearchQuery, s.UI.ActiveFilter = "web", "health:Degraded"
	s.Selections.AddCluster("prod")
	s.Selections.AddSelectedApp("web")
	s.SaveNavigationState()
	s.Navigation.View, s.Navigation.SelectedIdx = ViewTree, 7
	s.UI.TreeApp = &TreeAppInfo{Name: "parent"}
	s.UI.SearchQuery, s.UI.ActiveFilter = "", ""
	s.SaveNavigationState()
	return s
}

func TestSaveNavigationState_StacksEachDrillDownWithItsFilters(t *testing.T) {
	s := drilledDownTwice()
	want := []NavigationState{
		{View: ViewApps, SelectedIdx: 3, SavedSearchQuery: "web", SavedActiveFilter: "health:Degraded"},
		{View: ViewTree, SelectedIdx: 7, TreeApp: &TreeAppInfo{Name: "parent"}},
	}
	if !reflect.DeepEqual(s.SavedNavigation, want) {
		t.Errorf("SavedNavigation = %+v, want %+v", s.SavedNavigation, want)
	}
	if !s.SavedSelections.HasCluster("prod") || !s.SavedSelections.HasSelectedApp("web") {
		t.Errorf("SavedSelections = %+v, want cluster prod and app web", s.SavedSelections)
	}
}

func TestSaveNavigationState_LaterSelectionsLeaveTheSavedOnesAlone(t *testing.T) {
	s := drilledDownTwice()
	s.Selections.AddSelectedApp("api")
	if s.SavedSelections.HasSelectedApp("api") {
		t.Errorf("SavedSelections = %+v, want no app api", s.SavedSelections)
	}
}

func TestRestoreNavigationState_PopsTheLastDrillDownFirst(t *testing.T) {
	s := drilledDownTwice()
	s.Navigation = NavigationState{View: ViewTree}
	for i, want := range []NavigationState{{View: ViewTree, SelectedIdx: 7}, {View: ViewApps, SelectedIdx: 3}, {View: ViewApps, SelectedIdx: 3}} {
		s.RestoreNavigationState()
		if !reflect.DeepEqual(s.Navigation, want) {
			t.Errorf("restore %d: Navigation = %+v, want %+v", i+1, s.Navigation, want)
		}
	}
	if len(s.SavedNavigation) != 0 {
		t.Errorf("SavedNavigation = %+v, want it empty", s.SavedNavigation)
	}
}

func TestClearSelectionsAfterDetailView_KeepsTheScopeOfTheList(t *testing.T) {
	s := drilledDownTwice()
	s.Selections.AddNamespace("ns")
	s.Selections.AddProject("shop")
	s.ClearSelectionsAfterDetailView()
	if len(s.Selections.SelectedApps) != 0 || s.SavedSelections != nil {
		t.Errorf("SelectedApps = %v and SavedSelections = %+v, want both gone", s.Selections.SelectedApps, s.SavedSelections)
	}
	if !s.Selections.HasCluster("prod") || !s.Selections.HasNamespace("ns") || !s.Selections.HasProject("shop") {
		t.Errorf("Selections = %+v, want cluster prod, namespace ns and project shop", s.Selections)
	}
}
