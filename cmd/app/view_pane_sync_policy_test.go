package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestRenderAppSyncPolicyLines_NilAndValues verifies an empty pane for a missing
// app, and Enabled or Off for each control when the app is present
func TestRenderAppSyncPolicyLines_NilAndValues(t *testing.T) {
	if lines := renderAppSyncPolicyLines(nil, 40); lines != nil {
		t.Fatalf("nil app = %#v, want no lines", lines)
	}

	text := stripANSI(strings.Join(renderAppSyncPolicyLines(&model.App{
		AutoSyncEnabled:  true,
		AutoSyncPrune:    false,
		AutoSyncSelfHeal: true,
	}, 40), "\n"))
	for label, want := range map[string]string{"Auto-Sync": "Enabled", "Prune": "Off", "Self heal": "Enabled"} {
		line := optionLine(t, text, label)
		if got := strings.TrimSpace(strings.TrimPrefix(line, label)); got != want {
			t.Errorf("%s = %q, want %q", label, got, want)
		}
	}
}
