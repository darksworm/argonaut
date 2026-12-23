package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
)

func TestL7_LastReleaseWithTheClustersDefaultIs2172(t *testing.T) {
	for lastSeen, pinned := range map[string]bool{"2.17.1": true, "2.17.2": true, "2.17.3": false} {
		cfg := config.GetDefaultConfig()
		cfg.LastSeenVersion = lastSeen
		if got := shouldPinClustersView(cfg, true); got != pinned {
			t.Errorf("last seen %s: pinned = %v, want %v", lastSeen, got, pinned)
		}
	}
}
