package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

const podRowUnderTheApp = 1

func treeWithThePod(m *Model) model.ResourceTreeLoadedMsg {
	return model.ResourceTreeLoadedMsg{
		AppName: "test-app", AppNamespace: "test-namespace", Health: "Healthy", Sync: "Synced", SwitchEpoch: m.switchEpoch,
		TreeJSON: []byte(`{"nodes":[{"uid":"pod-uid","version":"v1","kind":"Pod","name":"web-1","namespace":"demo"}]}`),
	}
}

func TestAPaneThatOpensByItselfShowsTheRowUnderTheCursor(t *testing.T) {
	for name, open := range map[string]func(*Model) *Model{
		"tree loaded": func(m *Model) *Model {
			m, _ = updated(m, treeWithThePod(m))
			return m
		},
		":events on": func(m *Model) *Model {
			m, _ = updated(m, testKeyMsg(":"))
			return runCommand(t, m, "events on")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := buildEventsPaneTestModel()
			m.treeView.SetSelectedIndex(podRowUnderTheApp)
			m = open(m)
			if m.state.Events == nil || m.state.Events.Target.Resource.UID != "pod-uid" {
				t.Errorf("pane %+v, want it open on the pod under the cursor", m.state.Events)
			}
		})
	}
}
