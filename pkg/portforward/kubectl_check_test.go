//go:build linux

package portforward

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS6_CheckKubectlFailsWhenKubectlIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := CheckKubectl(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "kubectl not found or not configured: ") {
		t.Errorf("got error %v", err)
	}
}

func TestS6_CheckKubectlAsksOnlyForTheClientVersion(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := "#!/bin/sh\necho \"$*\" > '" + argsFile + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if err := CheckKubectl(context.Background()); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(args)); got != "version --client --output=json" {
		t.Errorf("kubectl was called with %q", got)
	}
}
