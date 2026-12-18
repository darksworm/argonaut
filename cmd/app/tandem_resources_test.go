package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

const tandemTreeJSON = `{"nodes":[
{"kind":"Deployment","name":"api","namespace":"api","version":"v1","group":"apps","uid":"dep-1"},
{"kind":"Service","name":"api","namespace":"api","version":"v1","group":"","uid":"svc-1"}]}`

const tandemAppJSON = `{"metadata":{"name":"api","namespace":"argocd"},"spec":{"project":"shop"},
"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Degraded"},"resources":[
{"group":"apps","kind":"Deployment","namespace":"api","name":"api","version":"v1","status":"OutOfSync","health":{"status":"Degraded"}},
{"group":"","kind":"Service","namespace":"api","name":"api","version":"v1","status":"Synced","health":{"status":"Healthy"}}]}}`

func tandemTreeRow(t *testing.T, m *Model, kind string) string {
	t.Helper()
	for _, line := range tandemLines(stripANSI(m.treeView.Render())) {
		if strings.Contains(line, kind+" [api/api]") {
			return line
		}
	}
	t.Fatalf("the tree shows no %s row:\n%s", kind, stripANSI(m.treeView.Render()))
	return ""
}

type tandemStatusCheck struct {
	stage string
	want  map[string]string
}

func tandemExpectStatuses(t *testing.T, m *Model, c tandemStatusCheck) int {
	t.Helper()
	for kind, status := range c.want {
		if row := tandemTreeRow(t, m, kind); !strings.Contains(row, status) {
			t.Errorf("%s: the %s row reads %q, want status %s", c.stage, kind, strings.TrimSpace(row), status)
		}
	}
	return len(c.want)
}

func tandemTreeModelAgainst(srv string) (*Model, model.App) {
	m := tandemModel()
	m.state.Server = &model.Server{BaseURL: srv, Token: "tandem"}
	app := m.state.Apps[1]
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(app)
	m.treeView = m.newTreeView()
	return m, app
}

func tandemWatchEvent(app model.App) chan services.ArgoApiEvent {
	ch := make(chan services.ArgoApiEvent, 1)
	app.Sync = "Synced"
	ch <- services.ArgoApiEvent{Type: "app-updated", App: &app, Resources: []api.ResourceStatus{
		{Group: "apps", Kind: "Deployment", Namespace: "api", Name: "api", Version: "v1", Status: "Synced"},
		{Kind: "Service", Namespace: "api", Name: "api", Version: "v1", Status: "OutOfSync"},
	}}
	close(ch)
	return ch
}

func TestTandem_ResourcesSurviveTheMessage(t *testing.T) {
	tandemKeepTheme(t)
	srv, log := charAPI(t)
	log.answer("GET /api/v1/applications/api/resource-tree", http.StatusOK, tandemTreeJSON)
	log.answer("GET /api/v1/applications/api", http.StatusOK, tandemAppJSON)
	m, app := tandemTreeModelAgainst(srv.URL)

	loaded := charRunWithTimeout(t, m.startLoadingResourceTree(app))
	if _, ok := loaded.(model.ResourceTreeLoadedMsg); !ok {
		t.Fatalf("the tree load returned %T, want model.ResourceTreeLoadedMsg; API log:\n%s", loaded, log)
	}
	m.Update(loaded)
	seen := tandemExpectStatuses(t, m, tandemStatusCheck{"tree load", map[string]string{"Deployment": "OutOfSync", "Service": "Synced"}})

	m.watchChan = tandemWatchEvent(app)
	batch := charRunWithTimeout(t, m.consumeWatchEvents())
	if _, ok := batch.(model.AppsBatchUpdateMsg); !ok {
		t.Fatalf("the watch consumer returned %T, want model.AppsBatchUpdateMsg", batch)
	}
	m.Update(batch)
	seen += tandemExpectStatuses(t, m, tandemStatusCheck{"watch event", map[string]string{"Deployment": "Synced", "Service": "OutOfSync"}})
	if seen < 4 {
		t.Fatalf("checked %d resource statuses, want at least 4", seen)
	}
}
