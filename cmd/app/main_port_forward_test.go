//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const s7Kubectl = `#!/bin/sh
case "$1" in
get) echo argocd-server-abc123 ;;
port-forward) echo "Forwarding from 127.0.0.1:31007 -> 8080"; exec sleep 60 ;;
esac
`

func TestS7_PortForwardServerIsLocalAndSkipsTLSVerification(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(s7Kubectl), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	m := s0Model()
	manager := m.startStartupPortForward(&PortForwardModeError{Token: "tok-pf"}, &config.ArgonautConfig{})
	t.Cleanup(manager.Stop)
	want := model.Server{BaseURL: "http://127.0.0.1:31007", Token: "tok-pf", Insecure: true}
	if got := *m.state.Server; got != want {
		t.Errorf("server %+v, want %+v", got, want)
	}
}
