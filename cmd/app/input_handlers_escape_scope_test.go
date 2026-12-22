package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestS3_EscInAppsView_ClearsTheSelectedApps(t *testing.T) {
	m := h2Model()
	m.state.Navigation.View = model.ViewApps
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api"})

	m.handleKeyMsg(charKey("esc"))

	if m.state.Navigation.View != model.ViewProjects {
		t.Fatalf("view = %s, want projects", m.state.Navigation.View)
	}
	if len(m.state.Selections.SelectedApps) != 0 {
		t.Errorf("selected apps = %v, want none", m.state.Selections.SelectedApps)
	}
}

func TestS3_EscFromTreeToApps_RestartsTheWatchOnlyForAChangedProjectScope(t *testing.T) {
	for name, c := range map[string]struct {
		watched  []string
		restarts int
	}{
		"scope changed": {nil, 1},
		"same scope":    {[]string{"shop"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			m := h2TreeModel()
			m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
			m.watchScopeProjects = c.watched
			before := m.scopeVersion

			_, cmd := m.handleKeyMsg(charKey("esc"))

			if m.state.Navigation.View != model.ViewApps {
				t.Fatalf("view = %s, want apps", m.state.Navigation.View)
			}
			if got := int(m.scopeVersion - before); got != c.restarts || (cmd != nil) != (c.restarts == 1) {
				t.Errorf("%d watch restarts scheduled, command set: %t; want %d", got, cmd != nil, c.restarts)
			}
		})
	}
}
