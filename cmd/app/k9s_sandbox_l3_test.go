//go:build unix

package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
)

func TestL3_ConfiguredK9sContextOverridesTheContextOfTheCluster(t *testing.T) {
	m := &Model{config: &config.ArgonautConfig{}}
	fromCluster := K9sResourceParams{Context: "cluster-context"}
	if got := m.k9sContextWithConfigOverride(fromCluster); got != "cluster-context" {
		t.Errorf("nothing configured: got %q", got)
	}
	m.config.K9s.Context = "configured-context"
	if got := m.k9sContextWithConfigOverride(fromCluster); got != "configured-context" {
		t.Errorf("context configured: got %q", got)
	}
}
