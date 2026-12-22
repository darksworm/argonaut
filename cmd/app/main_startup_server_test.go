package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestS7_StartupWithoutArgoConfigAsksForLogin(t *testing.T) {
	m := s0Model()
	missing := filepath.Join(t.TempDir(), "no-such-config")
	if manager := m.connectStartupServer(missing, &config.ArgonautConfig{}); manager != nil {
		t.Fatal("a missing config started a port-forward")
	}
	if m.state.Server != nil {
		t.Errorf("server %+v, want none", m.state.Server)
	}
	result, ok := m.validateAuthentication()().(model.AuthValidationResultMsg)
	if !ok || result.Mode != model.ModeAuthRequired {
		t.Errorf("auth result %+v, want mode %s", result, model.ModeAuthRequired)
	}
}

func TestS7_StartupWithAServerLeavesTheLoadingScreenToInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	yaml := m1ArgoYAMLFor("argocd.example.com", "    plain-text: true\n", "    auth-token: tok-main\n")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	m := s0Model()
	before := m.state.Mode
	m.connectStartupServer(path, &config.ArgonautConfig{})
	if m.state.Server == nil {
		t.Fatal("no server from a valid config")
	}
	if m.state.Mode != before {
		t.Errorf("mode %s, want it left at %s", m.state.Mode, before)
	}
}
