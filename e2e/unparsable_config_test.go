//go:build e2e && unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// unparsableConfigLines has an unclosed table header, so the whole config
// file fails to parse. With no last_seen_version, a released build used to
// save defaults over the file at startup.
const unparsableConfigLines = "[appearance\ntheme = \"dracula\""

// A released build must not replace a config file it cannot parse with
// defaults at startup (last_seen_version, default_view pin), and must say so.
func TestUnparsableConfigIsKeptAndReported(t *testing.T) {
	t.Parallel()
	tf := startReleasedBuildWithUnparsableConfig(t)

	if !tf.WaitForPlain("Could not read config", 5*time.Second) {
		t.Fatalf("expected an unreadable-config warning, got:\n%s", tf.Screen())
	}

	data, err := os.ReadFile(filepath.Join(tf.workspace, ".config", "argonaut", "config.toml"))
	if err != nil {
		t.Fatalf("read argonaut config: %v", err)
	}
	content := string(data)
	if !strings.HasPrefix(content, unparsableConfigLines) {
		t.Errorf("the broken lines were replaced:\n%s", content)
	}
	// Comments do not survive a save, so this line proves no rewrite happened.
	if !strings.Contains(content, "# Use lower timeout for E2E tests") {
		t.Errorf("the config file lost its comment, so a save rewrote it:\n%s", content)
	}
	if strings.Contains(content, "last_seen_version") || strings.Contains(content, "default_view") {
		t.Errorf("startup saved into the unparsable config:\n%s", content)
	}
}

func startReleasedBuildWithUnparsableConfig(t *testing.T) *TUITestFramework {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServer()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	tf.binOverride = versionedBinPath
	tf.extraConfig = unparsableConfigLines
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}
	return tf
}
