package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestSetAPIVersionMsg_StaleEpochIgnored(t *testing.T) {
	m := NewModel(nil)
	server := &model.Server{BaseURL: "https://argo.example.com"}
	m.state.Server = server
	m.switchEpoch = 5
	m.state.APIVersion = "v3.6.3"

	result, cmd := m.Update(model.SetAPIVersionMsg{
		Version:     "v2.14.11",
		Server:      server,
		SwitchEpoch: 4,
	})
	newM := result.(*Model)
	if newM.state.APIVersion != "v3.6.3" {
		t.Fatalf("stale epoch wrote version %q", newM.state.APIVersion)
	}
	if cmd != nil {
		t.Fatal("expected nil cmd for a discarded version")
	}
}

func TestSetAPIVersionMsg_CurrentEpochApplied(t *testing.T) {
	m := NewModel(nil)
	server := &model.Server{BaseURL: "https://argo.example.com"}
	m.state.Server = server
	m.switchEpoch = 5

	result, _ := m.Update(model.SetAPIVersionMsg{
		Version:     "v3.6.3",
		Server:      server,
		SwitchEpoch: 5,
	})
	newM := result.(*Model)
	if newM.state.APIVersion != "v3.6.3" {
		t.Fatalf("version = %q, want v3.6.3", newM.state.APIVersion)
	}
}

func TestSetAPIVersionMsg_DifferentServerIgnored(t *testing.T) {
	m := NewModel(nil)
	oldServer := &model.Server{BaseURL: "https://old.example.com"}
	newServer := &model.Server{BaseURL: "https://new.example.com"}
	m.state.Server = newServer
	m.switchEpoch = 1

	result, _ := m.Update(model.SetAPIVersionMsg{
		Version:     "v2.14.11",
		Server:      oldServer,
		SwitchEpoch: 1,
	})
	newM := result.(*Model)
	if newM.state.APIVersion != "" {
		t.Fatalf("other server wrote version %q", newM.state.APIVersion)
	}
}

func TestSetServerMsg_ClearsAPIVersion(t *testing.T) {
	m := NewModel(nil)
	m.state.APIVersion = "v3.6.3"

	result, _ := m.Update(model.SetServerMsg{
		Server: &model.Server{BaseURL: "https://new.example.com"},
	})
	newM := result.(*Model)
	if newM.state.APIVersion != "" {
		t.Fatalf("APIVersion = %q, want empty until the new fetch returns", newM.state.APIVersion)
	}
}

func TestContextSwitch_FetchesNewServerVersion(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"username":"admin"}`))
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Version":"v3.6.3"}`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	m := buildSyncTestModel(100, 30)
	next, cmd := m.handleContextSwitchResult(model.ContextSwitchResultMsg{
		ContextName: "prod",
		Server:      &model.Server{BaseURL: server.URL, Token: "test-token"},
	})
	m = next.(*Model)
	for _, msg := range collectMsgs(t, cmd) {
		if version, ok := msg.(model.SetAPIVersionMsg); ok {
			next, _ = m.Update(version)
			m = next.(*Model)
		}
	}
	if m.state.APIVersion != "v3.6.3" {
		t.Fatalf("version after context switch = %q, want v3.6.3", m.state.APIVersion)
	}
}
