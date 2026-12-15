package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestSyncPolicyCmd_NoServer(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Server = nil
	m.switchEpoch = 3
	target := model.AppActionTarget{AppName: "web"}

	msg := m.syncPolicyCmd([]syncPolicyWrite{{target: target}}, 7)()
	got, ok := msg.(model.SyncPolicyErrorMsg)
	if !ok || got.Error != "No server configured" || got.SaveSeq != 7 || got.SwitchEpoch != 3 ||
		len(got.Targets) != 1 || got.Targets[0] != target {
		t.Fatalf("expected the missing-server error for this save, got %#v", msg)
	}
}

// Disabling automatic sync needs the server version even if startup's
// version request has not returned yet.
func TestSyncPolicyCmd_FetchesUnknownVersionBeforeDisable(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Version":"v3.1.0"}`))
	})
	mux.HandleFunc("PATCH /api/v1/applications/web", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	m := buildSyncTestModel(100, 30)
	m.state.Server = &model.Server{BaseURL: server.URL, Token: "test-token"}
	m.state.APIVersion = ""
	target := model.AppActionTarget{AppName: "web"}
	writes := []syncPolicyWrite{{target: target, enabled: false, prune: true}}
	msg := m.syncPolicyCmd(writes, 1)()
	got, ok := msg.(model.SyncPolicyCompletedMsg)
	want := model.SyncPolicyApplied{Target: target, Enabled: false, Prune: true}
	if !ok || got.Version != "v3.1.0" || len(got.Applied) != 1 || got.Applied[0] != want {
		t.Fatalf("expected a v3.1 disable that preserves Prune, got %#v", msg)
	}
}
