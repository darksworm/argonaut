//go:build unix

package portforward

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const recordingKubectl = `#!/bin/sh
echo "$*" >> "$KUBECTL_CALLS"
case "$1" in
config) [ -n "$KUBECTL_CONTEXT" ] && echo "$KUBECTL_CONTEXT" ;;
get) echo argocd-server-abc123 ;;
port-forward) echo "Forwarding from 127.0.0.1:31009 -> 8080"; exec sleep 60 ;;
esac
`

func recordKubectl(t *testing.T, kubeContext string) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(recordingKubectl), 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "calls")
	t.Setenv("KUBECTL_CALLS", log)
	t.Setenv("KUBECTL_CONTEXT", kubeContext)
	t.Setenv("PATH", dir+string(filepath.ListSeparator)+os.Getenv("PATH"))
	return func() []string {
		data, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

func TestCurrentKubeContext(t *testing.T) {
	for _, want := range []string{"kind-prod", ""} {
		recordKubectl(t, want)
		if got := CurrentKubeContext(context.Background()); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if got := CurrentKubeContext(context.Background()); got != "" {
		t.Errorf("without kubectl: got %q", got)
	}
}

func TestTheTunnelStaysInItsKubeContext(t *testing.T) {
	calls := recordKubectl(t, "")
	manager := NewManager(Options{KubeContext: "kind-prod"})
	if _, err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	manager.Stop()
	for _, call := range calls() {
		if !strings.HasSuffix(call, " --context kind-prod") {
			t.Errorf("kubectl ran without the context: %s", call)
		}
	}
}
