package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestS3_K9sContext_OnlyAnExactNameMatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	cfg := "apiVersion: v1\nkind: Config\ncurrent-context: staging\ncontexts:\n" +
		"- name: prod-eu\n  context:\n    cluster: prod-eu\n" +
		"- name: staging\n  context:\n    cluster: staging\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	m := h2Model()

	if got, err := m.findK9sContext("prod-eu"); err != nil || got != "prod-eu" {
		t.Errorf("exact name: got %q, %v", got, err)
	}
	for _, near := range []string{"prod", "prod-eu-1", "PROD-EU", " prod-eu", ""} {
		if got, err := m.findK9sContext(near); err == nil {
			t.Errorf("cluster %q opened context %q, want an error", near, got)
		}
	}
}
