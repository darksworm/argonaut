package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestPaneFetch_WithoutAnAppName_FetchesNothing(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Events = &model.EventsState{
		Target:         model.EventsTarget{},
		Loading:        true,
		DetailsLoading: true,
		LoadSeq:        1,
	}

	if cmd := m.paneFetchCmds(); cmd != nil {
		t.Error("expected no request until the tree has named the app: it would GET /api/v1/applications/ " +
			"and the server's 403 surfaces as a bare \"permission denied\"")
	}
}

func TestPaneFetch_WithAnAppName_Fetches(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Events = &model.EventsState{
		Target:         model.EventsTarget{AppName: "demo-app"},
		Loading:        true,
		DetailsLoading: true,
		LoadSeq:        1,
	}

	if cmd := m.paneFetchCmds(); cmd == nil {
		t.Error("expected the pane to fetch once the app is known")
	}
}

func TestPaneFetch_WithoutAnAppName_StaysLoadingSoTheRefreshRetries(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Events = &model.EventsState{
		Target:         model.EventsTarget{},
		Loading:        true,
		DetailsLoading: true,
		LoadSeq:        1,
	}

	m.paneFetchCmds()

	if !m.state.Events.Loading || !m.state.Events.DetailsLoading {
		t.Error("expected the pane to remain loading so the next refresh picks the app up")
	}
}

func TestPaneRefresh_WithoutAnAppName_FetchesNothing(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Events = &model.EventsState{
		Target:  model.EventsTarget{},
		LoadSeq: 1,
	}

	if cmd := m.paneRefreshCmds(); cmd != nil {
		t.Error("expected the scheduled refresh to skip an unnamed application")
	}
}

func TestPaneRefresh_WithAnAppName_Fetches(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Events = &model.EventsState{
		Target:  model.EventsTarget{AppName: "demo-app"},
		LoadSeq: 1,
	}

	if cmd := m.paneRefreshCmds(); cmd == nil {
		t.Error("expected the refresh to fetch once the app is known")
	}
}

func TestResourceTreeLoaded_NamesAndFetchesAnAlreadyOpenPane(t *testing.T) {
	m := buildEventsPaneTestModel()
	m.state.Events = &model.EventsState{
		Target:         model.EventsTarget{},
		Loading:        true,
		DetailsLoading: true,
		LoadSeq:        1,
	}

	teaModel, cmd := m.Update(model.ResourceTreeLoadedMsg{
		AppName: "test-app", AppNamespace: "test-namespace", SwitchEpoch: m.switchEpoch,
	})
	mm := teaModel.(*Model)

	want := model.EventsTarget{AppName: "test-app", AppNamespace: "test-namespace"}
	if mm.state.Events.Target != want {
		t.Errorf("expected the loaded tree to name the pane target %+v, got %+v", want, mm.state.Events.Target)
	}
	if cmd == nil {
		t.Error("expected the named pane to start its pending fetches, with refresh disabled nothing else does")
	}
}

func TestResourceTreeLoaded_OutOfOrderSameNameOnlyNamesMatchingPane(t *testing.T) {
	m := buildEventsPaneTestModel()
	m.state.Events = &model.EventsState{
		Loading:        true,
		DetailsLoading: true,
		LoadSeq:        1,
	}

	teaModel, cmd := m.Update(model.ResourceTreeLoadedMsg{
		AppName: "test-app", AppNamespace: "other-namespace", SwitchEpoch: m.switchEpoch,
	})
	m = teaModel.(*Model)
	if m.state.Events.Target.AppName != "" || cmd != nil {
		t.Fatalf("expected the other namespace's completion to leave the unnamed pane pending, got target %+v", m.state.Events.Target)
	}

	teaModel, cmd = m.Update(model.ResourceTreeLoadedMsg{
		AppName: "test-app", AppNamespace: "test-namespace", SwitchEpoch: m.switchEpoch,
	})
	m = teaModel.(*Model)
	want := model.EventsTarget{AppName: "test-app", AppNamespace: "test-namespace"}
	if m.state.Events.Target != want {
		t.Errorf("expected the matching completion to name the pane target %+v, got %+v", want, m.state.Events.Target)
	}
	if cmd == nil {
		t.Error("expected the matching completion to start the pending fetches")
	}
}
