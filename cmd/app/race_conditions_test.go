package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestRace_StartLoadingApplications_ServerReadInGoroutine(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	cmd := m.startLoadingApplications()

	started := make(chan struct{})
	go func() {
		close(started)
		cmd()
	}()
	<-started
	m.state.Server = &model.Server{BaseURL: "https://new.example.com", Token: "tok2"}
}

func TestRace_StartDiffSession_ServerReadInGoroutine(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Diff = &model.DiffState{Loading: true}

	cmd := m.startDiffSession("my-app", nil)

	started := make(chan struct{})
	go func() {
		close(started)
		cmd()
	}()
	<-started
	m.state.Server = &model.Server{BaseURL: "https://other.example.com", Token: "tok2"}
}
