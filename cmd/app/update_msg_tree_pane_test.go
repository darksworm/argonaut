package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestS1_TreeLoaded_PaneThatAlreadyKnowsItsAppIsNotFetchedAgain(t *testing.T) {
	m := buildEventsPaneTestModel()
	m.state.Events = &model.EventsState{
		Target:         model.EventsTarget{AppName: "test-app", AppNamespace: "test-namespace"},
		Loading:        true,
		DetailsLoading: true,
		LoadSeq:        1,
	}

	_, cmd := m.Update(model.ResourceTreeLoadedMsg{AppName: "test-app", AppNamespace: "test-namespace"})

	if cmd != nil {
		t.Error("the loaded tree started a second fetch for a pane whose load is in flight")
	}
}
