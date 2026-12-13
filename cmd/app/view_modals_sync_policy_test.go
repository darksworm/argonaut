package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestSyncPolicyModal_ShowsMixedWithoutClause verifies a mixed control renders
// as Mixed and does not pick up the sync modal's option clauses
func TestSyncPolicyModal_ShowsMixedWithoutClause(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmSyncPolicy
	m.state.Modals.SyncPolicy = &model.SyncPolicyState{
		Targets:       []model.AppActionTarget{{AppName: "web"}, {AppName: "api"}},
		EnabledMixed:  true,
		Prune:         true,
		PruneMixed:    true,
		SelfHealMixed: true,
	}

	out := stripANSI(m.renderSyncPolicyConfirmModal())
	for _, label := range []string{"Auto-sync", "Prune", "Self heal"} {
		if line := optionLine(t, out, label); !strings.Contains(line, "Mixed") {
			t.Errorf("%s line = %q, want Mixed", label, line)
		}
	}
	if strings.Contains(out, "delete & recreate") || strings.Contains(out, "validates only") {
		t.Fatalf("option clause should be absent:\n%s", out)
	}
}
