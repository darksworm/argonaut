package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestDirectSyncPolicy_OneAppOpensDialog verifies a, p, and h ask before saving
// The pressed control is already flipped. Nothing is written until y or Enter
func TestDirectSyncPolicy_OneAppOpensDialog(t *testing.T) {
	app := model.App{
		Name:             "web",
		AutoSyncEnabled:  false,
		AutoSyncPrune:    true,
		AutoSyncSelfHeal: false,
	}

	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{app}
	next, cmd := m.handleSyncPolicy("enabled")
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if cmd != nil || m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || !st.Enabled || st.Prune != app.AutoSyncPrune {
		t.Fatalf("a should confirm auto-sync on, mode %s state %+v", m.state.Mode, st)
	}

	m = buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{app}
	next, cmd = m.handleNormalModeGlobalKeys(testKeyMsg("p"))
	m = next.(*Model)
	st = m.state.Modals.SyncPolicy
	if cmd != nil || st == nil || st.Prune || st.Enabled != app.AutoSyncEnabled {
		t.Fatalf("p should confirm prune off, state %+v", st)
	}

	m = buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{app}
	next, cmd = m.handleNormalModeGlobalKeys(testKeyMsg("h"))
	m = next.(*Model)
	st = m.state.Modals.SyncPolicy
	if cmd != nil || st == nil || !st.SelfHeal || st.Enabled {
		t.Fatalf("h should confirm self heal on, state %+v", st)
	}
}

// TestDirectSyncPolicy_SeveralAppsOpenDialog verifies a selection of more
// than one app opens the dialog instead of writing immediately
func TestDirectSyncPolicy_SeveralAppsOpenDialog(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{{Name: "web"}, {Name: "api"}}
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "web")
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "api")

	next, cmd := m.handleSyncPolicy("prune")
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if cmd != nil || m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 2 || !st.Prune {
		t.Fatalf("expected the dialog for two apps with prune on, mode %s state %+v cmd %v", m.state.Mode, st, cmd != nil)
	}
}

// openSyncPolicyForTest puts the popup in front of the given controls
func openSyncPolicyForTest(m *Model, st *model.SyncPolicyState) {
	m.state.Mode = model.ModeConfirmSyncPolicy
	m.state.Modals.SyncPolicy = st
}

// TestConfirmSyncPolicyKeys_ToggleAndClose verifies a mixed control turns on,
// a settled control flips, and Esc or Cancel leaves the popup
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

	ns := "prod"
	openSyncPolicyForTest(m, &model.SyncPolicyState{
		Targets: []model.AppActionTarget{{AppName: "web", AppNamespace: &ns}},
	})
	next, cmd = m.handleConfirmSyncPolicyKeys(testKeyMsg("y"))
	m = next.(*Model)
	st = m.state.Modals.SyncPolicy
	if cmd == nil || st == nil || !st.Loading || st.SaveSeq == 0 {
		t.Fatalf("y should start the save, cmd %v state %+v", cmd != nil, st)
	}
	next, cmd = m.handleConfirmSyncPolicyKeys(testKeyMsg("a"))
	m = next.(*Model)
	if cmd != nil || m.state.Modals.SyncPolicy == nil || !m.state.Modals.SyncPolicy.Loading {
		t.Fatal("keys other than esc should be ignored while loading")
	}
	next, _ = m.handleConfirmSyncPolicyKeys(testKeyMsg("esc"))
	m = next.(*Model)
	if m.state.Mode != model.ModeNormal || m.state.Modals.SyncPolicy != nil {
		t.Fatal("esc should close the popup while the save is still in flight")
	}
}

// TestSyncPolicyWrites_MixedKeepsOwnValue verifies a mixed control stays per app
// and a settled control is written to every target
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
// keeps the popup open, and success closes it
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

// TestApplySyncPolicy_StaleSaveLeavesTheNewDialog verifies a finished save from
// an earlier dialog updates the list without closing the dialog now on screen
func TestApplySyncPolicy_StaleSaveLeavesTheNewDialog(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "prod"
	targets := []model.AppActionTarget{{AppName: "web", AppNamespace: &ns}}
	m.state.Apps = []model.App{{Name: "web", AppNamespace: &ns, AutoSyncEnabled: true}}
	m.switchEpoch = 1
	openSyncPolicyForTest(m, &model.SyncPolicyState{Targets: targets, SaveSeq: 2, Loading: true})

	m.applySyncPolicyError(model.SyncPolicyErrorMsg{
		Targets: targets, Error: "old", SaveSeq: 1, SwitchEpoch: 1,
	})
	st := m.state.Modals.SyncPolicy
	if st == nil || !st.Loading || st.Error != "" || m.state.Mode != model.ModeConfirmSyncPolicy {
		t.Fatalf("stale error touched the new dialog: mode %s state %+v", m.state.Mode, st)
	}

	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
		Targets: targets,
		Applied: []model.SyncPolicyApplied{{
			Target: targets[0], Enabled: false, Prune: true,
		}},
		SaveSeq:     1,
		SwitchEpoch: 1,
	})
	st = m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || st.SaveSeq != 2 {
		t.Fatalf("stale save closed the new dialog: mode %s state %+v", m.state.Mode, st)
	}
	if m.state.Apps[0].AutoSyncEnabled || !m.state.Apps[0].AutoSyncPrune {
		t.Fatal("the finished save should still update the list")
	}
}

// TestApplySyncPolicy_OlderCompletionDoesNotOverwriteNewerListValues verifies
// a later save that finishes first keeps its list values. An older completion
// for another app still applies, so the sequence is per app, not global
func TestApplySyncPolicy_OlderCompletionDoesNotOverwriteNewerListValues(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "prod"
	web := model.AppActionTarget{AppName: "web", AppNamespace: &ns}
	api := model.AppActionTarget{AppName: "api", AppNamespace: &ns}
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &ns, AutoSyncEnabled: true},
		{Name: "api", AppNamespace: &ns, AutoSyncEnabled: true},
	}
	m.switchEpoch = 1

	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
		Targets:     []model.AppActionTarget{web},
		Applied:     []model.SyncPolicyApplied{{Target: web, Enabled: false, Prune: true}},
		SaveSeq:     2,
		SwitchEpoch: 1,
	})
	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
		Targets: []model.AppActionTarget{web, api},
		Applied: []model.SyncPolicyApplied{
			{Target: web, Enabled: true, Prune: false},
			{Target: api, Enabled: false, Prune: true},
		},
		SaveSeq:     1,
		SwitchEpoch: 1,
	})

	if m.state.Apps[0].AutoSyncEnabled || !m.state.Apps[0].AutoSyncPrune {
		t.Fatal("web should keep the newer save")
	}
	if m.state.Apps[1].AutoSyncEnabled || !m.state.Apps[1].AutoSyncPrune {
		t.Fatal("api should still take the older save")
	}
}

// TestApplySyncPolicyError_RemembersSuccessfulWrites verifies a partial save
// still updates the apps that reached the server. The dialog stays open so
// the failed targets can be retried
func TestApplySyncPolicyError_RemembersSuccessfulWrites(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "prod"
	web := model.AppActionTarget{AppName: "web", AppNamespace: &ns}
	api := model.AppActionTarget{AppName: "api", AppNamespace: &ns}
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &ns},
		{Name: "api", AppNamespace: &ns},
	}
	m.switchEpoch = 1
	openSyncPolicyForTest(m, &model.SyncPolicyState{
		Targets: []model.AppActionTarget{web, api},
		SaveSeq: 1,
		Loading: true,
	})

	m.applySyncPolicyError(model.SyncPolicyErrorMsg{
		Targets: []model.AppActionTarget{web, api},
		Applied: []model.SyncPolicyApplied{{
			Target: web, Enabled: true, Prune: true, SelfHeal: true,
		}},
		Error:       "Failed to update 1/2 applications: api: boom",
		SaveSeq:     1,
		SwitchEpoch: 1,
	})

	if !m.state.Apps[0].AutoSyncEnabled || !m.state.Apps[0].AutoSyncPrune || !m.state.Apps[0].AutoSyncSelfHeal {
		t.Fatalf("web flags = %v %v %v", m.state.Apps[0].AutoSyncEnabled, m.state.Apps[0].AutoSyncPrune, m.state.Apps[0].AutoSyncSelfHeal)
	}
	if m.state.Apps[1].AutoSyncEnabled || m.state.Apps[1].AutoSyncPrune {
		t.Fatal("api should stay unchanged")
	}
	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || st.Loading || st.Error == "" || len(st.Targets) != 2 {
		t.Fatalf("dialog should stay open for retry, mode %s state %+v", m.state.Mode, st)
	}
}

// TestApplySyncPolicy_WatchAfterSaveKeepsObservedPolicy verifies a watch that
// lands after the save was issued keeps its policy when the completion arrives
func TestApplySyncPolicy_WatchAfterSaveKeepsObservedPolicy(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "prod"
	web := model.AppActionTarget{AppName: "web", AppNamespace: &ns}
	m.state.Apps = []model.App{{
		Name: "web", AppNamespace: &ns, AutoSyncEnabled: true,
	}}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.switchEpoch = 1
	m.recordSyncPolicyIssue(1, []model.AppActionTarget{web})

	m.applyBatchAppUpdate(model.AppUpdatedMsg{App: model.App{
		Name: "web", AppNamespace: &ns, AutoSyncEnabled: false,
	}})
	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
		Targets: []model.AppActionTarget{web},
		Applied: []model.SyncPolicyApplied{{
			Target: web, Enabled: false, Prune: true, SelfHeal: true,
		}},
		SaveSeq:     1,
		SwitchEpoch: 1,
	})

	app := m.state.Apps[0]
	if app.AutoSyncEnabled || app.AutoSyncPrune || app.AutoSyncSelfHeal {
		t.Fatalf("watch policy overwritten: %v %v %v", app.AutoSyncEnabled, app.AutoSyncPrune, app.AutoSyncSelfHeal)
	}
}

// TestApplySyncPolicy_RemembersValues checks the list flips before the watch
// reports the same change back
func TestApplySyncPolicy_RemembersValues(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "prod"
	m.state.Apps = []model.App{{Name: "web", AppNamespace: &ns}}
	m.switchEpoch = 1

	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
		Targets: []model.AppActionTarget{{AppName: "web", AppNamespace: &ns}},
		Applied: []model.SyncPolicyApplied{{
			Target:   model.AppActionTarget{AppName: "web", AppNamespace: &ns},
			Enabled:  false,
			Prune:    true,
			SelfHeal: true,
		}},
		Version:     "v3.6.3",
		SwitchEpoch: 1,
	})

	app := m.state.Apps[0]
	if app.AutoSyncEnabled || !app.AutoSyncPrune || !app.AutoSyncSelfHeal {
		t.Fatalf("app flags = %v %v %v", app.AutoSyncEnabled, app.AutoSyncPrune, app.AutoSyncSelfHeal)
	}
	if m.state.APIVersion != "v3.6.3" {
		t.Fatalf("version = %q", m.state.APIVersion)
	}
	if m.state.UI.FooterNotice == "" {
		t.Fatal("the status bar stays on Ready, so the result has to be a footer notice")
	}
}
