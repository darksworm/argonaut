package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// openSyncPolicyForTest puts the popup in front of the given controls.
func openSyncPolicyForTest(m *Model, st *model.SyncPolicyState) {
	m.state.Mode = model.ModeConfirmSyncPolicy
	m.state.Modals.SyncPolicy = st
}

// TestConfirmSyncPolicyKeys_ToggleAndClose verifies a mixed control turns on,
// a settled control flips, and Esc or Cancel leaves the popup.
func TestConfirmSyncPolicyKeys_ToggleAndClose(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	openSyncPolicyForTest(m, &model.SyncPolicyState{
		EnabledMixed: true,
		Prune:        false,
	})

	next, _ := m.handleConfirmSyncPolicyKeys(testKeyMsg("a"))
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if st == nil || !st.Enabled || st.EnabledMixed {
		t.Fatalf("mixed auto-sync after a = %+v, want on", st)
	}

	next, _ = m.handleConfirmSyncPolicyKeys(testKeyMsg("p"))
	m = next.(*Model)
	if !m.state.Modals.SyncPolicy.Prune {
		t.Fatal("settled prune should flip to on")
	}

	next, _ = m.handleConfirmSyncPolicyKeys(testKeyMsg("esc"))
	m = next.(*Model)
	if m.state.Mode != model.ModeNormal || m.state.Modals.SyncPolicy != nil {
		t.Fatal("esc should close the popup")
	}

	openSyncPolicyForTest(m, &model.SyncPolicyState{ConfirmSelected: 1})
	next, cmd := m.handleConfirmSyncPolicyKeys(testKeyMsg("enter"))
	m = next.(*Model)
	if cmd != nil || m.state.Mode != model.ModeNormal || m.state.Modals.SyncPolicy != nil {
		t.Fatal("cancel should close the popup without saving")
	}
}

// TestSyncPolicyWrites_MixedKeepsOwnValue verifies a mixed control stays per app
// and a settled control is written to every target.
func TestSyncPolicyWrites_MixedKeepsOwnValue(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	nsWeb := "prod"
	nsAPI := "dev"
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &nsWeb, AutoSyncEnabled: true},
		{Name: "api", AppNamespace: &nsAPI, AutoSyncEnabled: false},
	}
	writes := m.syncPolicyWrites(&model.SyncPolicyState{
		Targets: []model.AppActionTarget{
			{AppName: "web", AppNamespace: &nsWeb},
			{AppName: "api", AppNamespace: &nsAPI},
		},
		EnabledMixed: true,
		Prune:        true,
	})
	if len(writes) != 2 {
		t.Fatalf("writes = %d, want 2", len(writes))
	}
	if !writes[0].enabled || writes[1].enabled {
		t.Fatalf("enabled = %v %v, want each app's own value", writes[0].enabled, writes[1].enabled)
	}
	if !writes[0].prune || !writes[1].prune {
		t.Fatal("settled prune should apply to both apps")
	}
}

// TestApplySyncPolicy_EpochAndModal verifies a stale result is ignored, an error
// keeps the popup open, and success closes it.
func TestApplySyncPolicy_EpochAndModal(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "prod"
	targets := []model.AppActionTarget{{AppName: "web", AppNamespace: &ns}}
	m.switchEpoch = 1
	openSyncPolicyForTest(m, &model.SyncPolicyState{Targets: targets, Loading: true})

	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{Targets: targets, SwitchEpoch: 0})
	if m.state.Modals.SyncPolicy == nil || m.statusService.GetCurrentStatus() != "" {
		t.Fatal("stale success should leave the popup and the status alone")
	}

	m.applySyncPolicyError(model.SyncPolicyErrorMsg{Targets: targets, Error: "old", SwitchEpoch: 0})
	if !m.state.Modals.SyncPolicy.Loading || m.state.Modals.SyncPolicy.Error != "" {
		t.Fatal("stale error should leave the popup loading")
	}

	m.applySyncPolicyError(model.SyncPolicyErrorMsg{Targets: targets, Error: "boom", SwitchEpoch: 1})
	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || st.Loading || st.Error != "boom" {
		t.Fatalf("matching error = mode %s state %+v", m.state.Mode, st)
	}
	if m.statusService.GetCurrentStatus() != "Sync policy failed: boom" {
		t.Fatalf("status = %q", m.statusService.GetCurrentStatus())
	}

	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{Targets: targets, SwitchEpoch: 1})
	if m.state.Mode != model.ModeNormal || m.state.Modals.SyncPolicy != nil {
		t.Fatal("matching success should close the popup")
	}
	if m.statusService.GetCurrentStatus() != "Sync policy updated for web" {
		t.Fatalf("status = %q", m.statusService.GetCurrentStatus())
	}
}
