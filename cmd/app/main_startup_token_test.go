package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

func startWithArgoConfig(t *testing.T, yaml string) *Model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	m := s0Model()
	if manager := m.connectStartupServer(path, &config.ArgonautConfig{}); manager != nil {
		t.Cleanup(manager.Stop)
	}
	return m
}

func TestStartupWithoutATokenKeepsTheServer(t *testing.T) {
	m := startWithArgoConfig(t, m1ArgoYAMLFor("argocd.example.com", "    insecure: true\n", ""))
	want := model.Server{BaseURL: "https://argocd.example.com", Insecure: true}
	if m.state.Server == nil || *m.state.Server != want {
		t.Errorf("server %+v, want %+v", m.state.Server, want)
	}
}

func TestStartupInCoreModeWithoutATokenShowsTheCoreScreen(t *testing.T) {
	core := m1ArgoYAMLFor("kubernetes", "    core: true\n", "")
	for name, yaml := range map[string]string{
		"empty token":  core,
		"no user":      strings.Replace(core, "    user: main-user\n", "", 1),
		"unknown user": strings.Replace(core, "  - name: main-user\n", "  - name: other-user\n", 1),
	} {
		m := startWithArgoConfig(t, yaml)
		if m.state.Mode != model.ModeCoreDetected || m.state.Server != nil {
			t.Errorf("%s: mode %s with server %+v, want %s and no server", name, m.state.Mode, m.state.Server, model.ModeCoreDetected)
		}
	}
}
