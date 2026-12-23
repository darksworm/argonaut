package config

import "testing"

func TestToServerConfigWithoutATokenGivesAServerWithAnEmptyToken(t *testing.T) {
	for _, context := range []string{"no-user", "unknown-user", "empty-token", "dup-user"} {
		cfg := p12CLI()
		cfg.CurrentContext = context
		got, err := cfg.ToServerConfig()
		p12ServerCase{context: context, want: p12TokenlessServer()}.check(t, got, err)
	}
}

func TestAServerNameOfAnyLengthGetsAScheme(t *testing.T) {
	for server, want := range map[string]string{
		"a":            "https://a",
		"argocd":       "https://argocd",
		"argocd1":      "https://argocd1",
		"argocd12":     "https://argocd12",
		"http://a":     "http://a",
		"https://a":    "https://a",
		"http://argo1": "http://argo1",
	} {
		cfg := &ArgoCLIConfig{Contexts: []ArgoContext{{Name: "c", Server: server}}, Servers: []ArgoServer{{Server: server}}}
		got, err := cfg.ToServerConfigForContext("c")
		if err != nil || got.BaseURL != want {
			t.Errorf("%s: got %+v, %v, want %s", server, got, err, want)
		}
	}
}

func TestToServerConfigStillNeedsAServer(t *testing.T) {
	for context, want := range map[string]string{
		"":               "no current context set in ArgoCD config",
		"missing":        "context missing not found in ArgoCD config",
		"no-server":      "no server specified for context no-server",
		"unknown-server": "server configuration not found for missing.example.com",
	} {
		cfg := p12CLI()
		cfg.CurrentContext = context
		got, err := cfg.ToServerConfig()
		p12ServerCase{context: context, err: want}.check(t, got, err)
	}
}
