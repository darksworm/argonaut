//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const s7Kubectl = `#!/bin/sh
echo "$*" >> "$KUBECTL_CALLS_OF_THE_TEST"
case "$1" in
config) echo "$KUBE_CONTEXT_OF_THE_TEST" ;;
get) echo argocd-server-abc123 ;;
port-forward) echo "Forwarding from 127.0.0.1:31007 -> 8080"; exec sleep 60 ;;
esac
`

func s7FakeKubectlOnPath(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(s7Kubectl), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBE_CONTEXT_OF_THE_TEST", "kind-prod")
	t.Setenv("KUBECTL_CALLS_OF_THE_TEST", filepath.Join(bin, "calls"))
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
}

func TestPortForwardWithoutATokenStartsTheTunnel(t *testing.T) {
	s7FakeKubectlOnPath(t)
	m := startWithArgoConfig(t, m1ArgoYAMLFor("port-forward", "    plain-text: true\n", ""))
	want := model.Server{BaseURL: "http://127.0.0.1:31007", Insecure: true}
	if m.state.Server == nil || *m.state.Server != want {
		t.Errorf("server %+v, want %+v", m.state.Server, want)
	}
	if target := m.loginTarget(); !target.tunnelled || target.kubeContext != "kind-prod" {
		t.Errorf("tunnelled %t to %q, want the tunnel to kind-prod", target.tunnelled, target.kubeContext)
	}
	calls, err := os.ReadFile(os.Getenv("KUBECTL_CALLS_OF_THE_TEST"))
	if err != nil || !strings.Contains(string(calls), "port-forward -n argocd argocd-server-abc123 :8080 --context kind-prod") {
		t.Errorf("kubectl calls %q, %v, want a tunnel pinned to kind-prod", calls, err)
	}
}

func TestS7_PortForwardServerIsLocalAndSkipsTLSVerification(t *testing.T) {
	s7FakeKubectlOnPath(t)
	m := s0Model()
	manager := m.startStartupPortForward(&PortForwardModeError{Token: "tok-pf"}, &config.ArgonautConfig{})
	t.Cleanup(manager.Stop)
	want := model.Server{BaseURL: "http://127.0.0.1:31007", Token: "tok-pf", Insecure: true}
	if got := *m.state.Server; got != want {
		t.Errorf("server %+v, want %+v", got, want)
	}
}
