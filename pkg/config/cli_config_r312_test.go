package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestR312_ConfigPathTriesArgocdConfigThenTheOrderOfTheArgoCDCLI(t *testing.T) {
	home := t.TempDir()
	legacyFile := filepath.Join(home, ".argocd", "config")
	if err := os.MkdirAll(filepath.Dir(legacyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("ARGOCD_CONFIG", filepath.Join(home, "explicit", "file"))
	t.Setenv("ARGOCD_CONFIG_DIR", filepath.Join(home, "dir"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))

	for _, source := range []struct {
		path   string
		remove func()
	}{
		{filepath.Join(home, "explicit", "file"), func() { t.Setenv("ARGOCD_CONFIG", "") }},
		{filepath.Join(home, "dir", "config"), func() { t.Setenv("ARGOCD_CONFIG_DIR", "") }},
		{legacyFile, func() { os.Remove(legacyFile) }},
		{filepath.Join(home, "xdg", "argocd", "config"), func() { t.Setenv("XDG_CONFIG_HOME", "") }},
		{filepath.Join(home, ".config", "argocd", "config"), func() {}},
	} {
		if got := GetConfigPath(); got != source.path {
			t.Errorf("got %s, want %s", got, source.path)
		}
		source.remove()
	}
}

func TestR312_OnlyTheExactServerNamePortForwardMeansPortForwardMode(t *testing.T) {
	for server, want := range map[string]bool{
		"port-forward":                     true,
		"port-forward.example.com":         false,
		"https://port-forward.example.com": false,
		"my-port-forward":                  false,
	} {
		cfg := &ArgoCLIConfig{CurrentContext: "c", Contexts: []ArgoContext{{Name: "c", Server: server}}}
		if got, err := cfg.IsPortForwardMode(); err != nil || got != want {
			t.Errorf("current server %s: got %t, %v, want %t", server, got, err, want)
		}
		if got, err := cfg.IsContextPortForward("c"); err != nil || got != want {
			t.Errorf("context server %s: got %t, %v, want %t", server, got, err, want)
		}
	}
}

func TestR312_AContextOnlyGetsTheTokenOfTheUserWithItsWholeName(t *testing.T) {
	users := []ArgoUser{{Name: "alice", AuthToken: "alice-token"}, {AuthToken: "unnamed-token"}}
	for contextUser, want := range map[string]string{
		"alice": "alice-token",
		"al":    "",
		"":      "",
	} {
		cfg := &ArgoCLIConfig{Contexts: []ArgoContext{{Name: "c", User: contextUser}}, Users: users}
		if got := cfg.TokenForContext("c"); got != want {
			t.Errorf("context user %q: got token %q, want %q", contextUser, got, want)
		}
	}
}
