package model

import (
	"fmt"
	"strings"
	"testing"
)

const (
	markerToken    = "MARKER-TOKEN-5d1f"
	markerPassword = "MARKER-PASSWORD-77ac"
)

func serverWithSecrets() Server {
	return Server{BaseURL: "https://argocd.example.com", Token: markerToken, Username: "alice", Password: markerPassword}
}

func TestPrintingAServerHidesItsSecrets(t *testing.T) {
	server := serverWithSecrets()
	values := map[string]any{
		"value":           server,
		"pointer":         &server,
		"field":           struct{ Target Server }{server},
		"pointer field":   struct{ Target *Server }{&server},
		"slice of values": []Server{server},
	}
	for name, value := range values {
		requireNoSecretInAnyVerb(t, name, value)
	}
}

func requireNoSecretInAnyVerb(t *testing.T, name string, value any) {
	t.Helper()
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		got := fmt.Sprintf(verb, value)
		if strings.Contains(got, markerToken) || strings.Contains(got, markerPassword) {
			t.Errorf("%s with %s shows a secret: %s", name, verb, got)
		}
	}
}

func TestPrintingAServerShowsWhetherItHasAToken(t *testing.T) {
	server := serverWithSecrets()
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		if got := fmt.Sprintf(verb, server); !strings.Contains(got, "[redacted]") || !strings.Contains(got, server.BaseURL) {
			t.Errorf("%s: got %s, want the URL and [redacted]", verb, got)
		}
		if got := fmt.Sprintf(verb, Server{BaseURL: server.BaseURL}); strings.Contains(got, "[redacted]") {
			t.Errorf("%s: a server without secrets prints %s", verb, got)
		}
	}
}

func TestPrintingAServerLeavesItUnchanged(t *testing.T) {
	server := serverWithSecrets()
	_ = fmt.Sprintf("%+v %#v", &server, &server)
	if server != serverWithSecrets() {
		t.Error("printing changed the server")
	}
}
