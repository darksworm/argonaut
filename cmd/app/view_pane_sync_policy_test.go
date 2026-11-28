package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestRenderAppSyncPolicyLines_NilAndValues verifies an empty pane for a missing
// app, and Enabled or Off for each control when the app is present.
func TestRenderAppSyncPolicyLines_NilAndValues(t *testing.T) {
	if lines := renderAppSyncPolicyLines(nil, 40); lines != nil {
		t.Fatalf("nil app = %#v, want no lines", lines)
	}

	text := strings.Join(renderAppSyncPolicyLines(&model.App{
		AutoSyncEnabled:  true,
		AutoSyncPrune:    false,
		AutoSyncSelfHeal: true,
	}, 40), "\n")
	for _, want := range []string{"Auto-Sync", "Enabled", "Prune", "Off", "Self heal"} {
		if !strings.Contains(text, want) {
			t.Fatalf("pane %q, missing %q", text, want)
		}
	}
}
