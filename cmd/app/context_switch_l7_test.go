package main

import (
	"slices"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestL7_ContextSwitchStopsTheAppWatchBeforeTheTreeWatches(t *testing.T) {
	m := tandemModel()
	var stopped []string
	m.appWatchCleanup = func() { stopped = append(stopped, "app watch") }
	m.treeWatchCleanups = []func(){func() { stopped = append(stopped, "tree watch") }}

	m.Update(model.ContextSwitchResultMsg{
		Server: &model.Server{BaseURL: "http://127.0.0.1:1"}, ContextName: "other", ContextNames: []string{"other"},
	})

	if want := []string{"app watch", "tree watch"}; !slices.Equal(stopped, want) {
		t.Errorf("stopped %q, want %q", stopped, want)
	}
}
