package main

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestResourcesCodec_DecodeReturnsWhatEncodeWasGiven(t *testing.T) {
	status, message := "Degraded", "back-off"
	want := []api.ResourceStatus{
		{Group: "apps", Kind: "Deployment", Namespace: "web", Name: "api", Version: "v1", Status: "OutOfSync", Health: &api.ResourceHealth{Status: &status, Message: &message}},
		{Kind: "Namespace", Name: "web", Version: "v1", Status: "Synced"},
	}
	got, ok := decodeResourcesJSON(encodeResourcesJSON(want))
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("decoded %+v (ok %v), want %+v", got, ok, want)
	}
}

func TestResourcesCodec_NoResourcesEncodeToNil(t *testing.T) {
	for _, resources := range [][]api.ResourceStatus{nil, {}} {
		if data := encodeResourcesJSON(resources); data != nil {
			t.Errorf("%#v encodes to %q, want nil", resources, data)
		}
	}
}

func TestResourcesCodec_OnlyMissingOrBrokenJSONIsNotOK(t *testing.T) {
	for data, want := range map[string]bool{"": false, "{not json": false, "{}": false, "[]": true, "null": true} {
		if _, ok := decodeResourcesJSON([]byte(data)); ok != want {
			t.Errorf("decoding %q reports ok %v, want %v", data, ok, want)
		}
	}
}

func waysResourceStatusesReachTheTree(resourcesJSON string) map[string]func(*Model) tea.Msg {
	return map[string]func(*Model) tea.Msg{
		"live update": func(m *Model) tea.Msg {
			return model.AppsBatchUpdateMsg{SwitchEpoch: m.switchEpoch, Updates: []model.AppUpdatedMsg{
				{App: m.state.Apps[0], ResourcesJSON: []byte(resourcesJSON)},
			}}
		},
		"loaded tree": func(m *Model) tea.Msg {
			loaded := treeWithThePod(m)
			loaded.ResourcesJSON = []byte(resourcesJSON)
			return loaded
		},
	}
}

func requirePodStatusInTheTree(t *testing.T, resourcesJSON, want string) {
	t.Helper()
	for way, msgFor := range waysResourceStatusesReachTheTree(resourcesJSON) {
		m := buildEventsPaneTestModel()
		m, _ = updated(m, msgFor(m))
		m.treeView.SetSelectedIndex(podRowUnderTheApp)
		if pod, ok := m.treeView.SelectedResourceDetail(); !ok || pod.Status != want {
			t.Errorf("%s with %s: status %q (resource row %v), want %q", way, resourcesJSON, pod.Status, ok, want)
		}
	}
}

func TestResourcesCodec_AHalfReadableListChangesNoStatusInTheTree(t *testing.T) {
	const readablePod = `{"kind":"Pod","namespace":"demo","name":"web-1","status":"OutOfSync"}`
	requirePodStatusInTheTree(t, "["+readablePod+"]", "OutOfSync")
	requirePodStatusInTheTree(t, "["+readablePod+`,{"kind":7}]`, "")
}
