package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func raceTestServer(t *testing.T, path, body string) *model.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || r.Header.Get("Authorization") != "Bearer original" {
			t.Errorf("request = %s, authorization = %q; want %s and original token", r.URL.Path, r.Header.Get("Authorization"), path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return &model.Server{BaseURL: srv.URL, Token: "original"}
}

func TestRace_StartLoadingApplications_ServerReadInGoroutine(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Server = raceTestServer(t, "/api/v1/applications", `{"metadata":{"resourceVersion":"123"},"items":[{"metadata":{"name":"original-app","namespace":"argocd"}}]}`)

	cmd := m.startLoadingApplications()

	started := make(chan struct{})
	done := make(chan tea.Msg, 1)
	go func() {
		close(started)
		done <- cmd()
	}()
	<-started
	m.state.Server = &model.Server{BaseURL: m.state.Server.BaseURL, Token: "tok2"}

	// A command must finish before the next test can reset global log capture.
	msg := <-done
	if loaded, ok := msg.(model.AppsLoadedMsg); !ok || loaded.ResourceVersion != "123" {
		t.Fatalf("load result = %#v; want AppsLoadedMsg from original server", msg)
	}
}

func TestRace_StartDiffSession_ServerReadInGoroutine(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Server = raceTestServer(t, "/api/v1/applications/my-app/managed-resources", `[]`)
	m.state.Diff = &model.DiffState{Loading: true}

	cmd := m.startDiffSession("my-app", nil)

	started := make(chan struct{})
	done := make(chan tea.Msg, 1)
	go func() {
		close(started)
		done <- cmd()
	}()
	<-started
	m.state.Server = &model.Server{BaseURL: m.state.Server.BaseURL, Token: "tok2"}

	msg := <-done
	if mode, ok := msg.(model.SetModeMsg); !ok || mode.Mode != model.ModeNoDiff {
		t.Fatalf("diff result = %#v; want NoDiff from original server", msg)
	}
}
