package main

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

const treeWithoutStatusesJSON = `{"nodes":[
{"group":"apps","kind":"Deployment","name":"test","namespace":"default","version":"v1","uid":"dep-1"},
{"kind":"Service","name":"s1","namespace":"default","version":"v1","uid":"svc-1"},
{"kind":"Namespace","name":"kube-system","version":"v1","uid":"ns-1"}]}`

type treeRowState struct {
	Status, Health string
}

func treeRowStatesByKind(m *Model) map[string]treeRowState {
	states := map[string]treeRowState{}
	for i := range m.treeView.VisibleCount() {
		m.treeView.SetSelectedIndex(i)
		if row, ok := m.treeView.SelectedResourceDetail(); ok && row.Status+row.Health != "" {
			states[row.Kind] = treeRowState{Status: row.Status, Health: row.Health}
		}
	}
	return states
}

func TestResourcesJSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		jsonData []byte
		want     map[string]treeRowState
	}{
		{
			name:     "unmarshal valid single resource",
			jsonData: []byte(`[{"group":"apps","kind":"Deployment","name":"test","namespace":"default","status":"Synced","version":"v1"}]`),
			want:     map[string]treeRowState{"Deployment": {Status: "Synced"}},
		},
		{
			name:     "unmarshal valid multiple resources",
			jsonData: []byte(`[{"group":"apps","kind":"Deployment","name":"test","namespace":"default","status":"Synced"},{"group":"","kind":"Service","name":"s1","namespace":"default","status":"OutOfSync"}]`),
			want:     map[string]treeRowState{"Deployment": {Status: "Synced"}, "Service": {Status: "OutOfSync"}},
		},
		{name: "unmarshal empty array", jsonData: []byte(`[]`)},
		{name: "unmarshal nil/empty data", jsonData: nil},
		{name: "unmarshal empty byte slice", jsonData: []byte{}},
		{name: "unmarshal invalid JSON", jsonData: []byte(`{not valid json}`)},
		{name: "unmarshal wrong type (object instead of array)", jsonData: []byte(`{"group":"apps","kind":"Deployment"}`)},
		{
			name:     "unmarshal resource with health status",
			jsonData: []byte(`[{"group":"apps","kind":"Deployment","name":"test","namespace":"default","status":"Synced","health":{"status":"Healthy","message":"OK"}}]`),
			want:     map[string]treeRowState{"Deployment": {Status: "Synced", Health: "Healthy"}},
		},
		{
			name:     "unmarshal resource with empty namespace",
			jsonData: []byte(`[{"group":"","kind":"Namespace","name":"kube-system","status":"Synced"}]`),
			want:     map[string]treeRowState{"Namespace": {Status: "Synced"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := buildSyncTestModel(100, 30)
			m.state.Navigation.View = model.ViewTree
			m.Update(model.ResourceTreeLoadedMsg{
				AppName:       "test-app",
				TreeJSON:      []byte(treeWithoutStatusesJSON),
				ResourcesJSON: tt.jsonData,
				SwitchEpoch:   m.switchEpoch,
			})

			if rows := m.treeView.VisibleCount(); rows < 4 {
				t.Fatalf("the tree shows %d rows, want the application and its 3 resources", rows)
			}
			if got := treeRowStatesByKind(m); !maps.Equal(got, tt.want) {
				t.Errorf("tree rows with a status = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConsumeWatchEventResourcesMarshal(t *testing.T) {
	tests := []struct {
		name          string
		event         services.ArgoApiEvent
		wantResources bool
	}{
		{
			name: "app-updated with resources",
			event: services.ArgoApiEvent{
				Type: "app-updated",
				App:  &model.App{Name: "app1"},
				Resources: []api.ResourceStatus{
					{Group: "apps", Kind: "Deployment", Name: "d1", Status: "Synced"},
				},
			},
			wantResources: true,
		},
		{
			name: "app-updated without resources",
			event: services.ArgoApiEvent{
				Type:      "app-updated",
				App:       &model.App{Name: "app2"},
				Resources: nil,
			},
			wantResources: false,
		},
		{
			name: "app-updated with empty resources",
			event: services.ArgoApiEvent{
				Type:      "app-updated",
				App:       &model.App{Name: "app3"},
				Resources: []api.ResourceStatus{},
			},
			wantResources: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resourcesData := appUpdatedResult(tt.event).update.ResourcesJSON

			hasResources := len(resourcesData) > 0
			if hasResources != tt.wantResources {
				t.Errorf("hasResources = %v, want %v", hasResources, tt.wantResources)
			}

			if tt.wantResources {
				var decoded []api.ResourceStatus
				if err := json.Unmarshal(resourcesData, &decoded); err != nil {
					t.Errorf("invalid JSON produced: %v", err)
				}
				if len(decoded) != len(tt.event.Resources) {
					t.Errorf("decoded %d resources, expected %d", len(decoded), len(tt.event.Resources))
				}
			}
		})
	}
}
