package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestDirectSyncPolicy_SeveralAppsOpenDialog verifies a selection of more
// than one app opens one dialog on the current values
func TestDirectSyncPolicy_SeveralAppsOpenDialog(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{{Name: "web"}, {Name: "api"}}
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "web")
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "api")

	next, cmd := m.handleSyncPolicy()
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if cmd != nil || m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 2 || st.Prune {
		t.Fatalf("expected the dialog for two apps with prune off, mode %s state %+v cmd %v", m.state.Mode, st, cmd != nil)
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
	for _, key := range []string{"a", "esc", "q"} {
		next, cmd = m.handleConfirmSyncPolicyKeys(testKeyMsg(key))
		m = next.(*Model)
		st = m.state.Modals.SyncPolicy
		if cmd != nil || m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || !st.Loading {
			t.Fatalf("%s should leave the save in flight, mode %s state %+v", key, m.state.Mode, st)
		}
	}

	// Ctrl+C is intercepted by handleKeyMsg's global quit route before the
	// modal dispatch, so it quits even while the save is in flight.
	_, cmd = m.handleKeyMsg(testKeyMsg("ctrl+c"))
	if cmd == nil {
		t.Fatal("ctrl+c should quit through the global route even while a save is in flight")
	}
	msg := cmd()
	if _, ok := msg.(model.QuitMsg); !ok {
		t.Fatalf("ctrl+c cmd = %T, want QuitMsg", msg)
	}
}

// TestSyncPolicyWrites_MixedKeepsOwnValue verifies a mixed control stays per app
// and a settled control is written to every target
func TestSyncPolicyWrites_MixedKeepsOwnValue(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	nsWeb := "prod"
	nsAPI := "dev"
	// Another namespace's web app can appear after the targets were chosen.
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &nsAPI, AutoSyncEnabled: false},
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
		t.Fatalf("enabled = %v %v, want each app's own value (web in prod, not web in dev)", writes[0].enabled, writes[1].enabled)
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
		t.Fatal("api should still take the older save: the save sequence is per app")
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

// A prior watch establishes the baseline. Only a later change can supersede
// the in-flight save, even when the watch changes just Self heal.
func TestApplySyncPolicy_WatchTiming(t *testing.T) {
	ns := "prod"
	web := model.App{Name: "web", AppNamespace: &ns}
	enabled := web
	enabled.AutoSyncEnabled = true
	healing := enabled
	healing.AutoSyncSelfHeal = true

	for _, tc := range []struct {
		name                                 string
		laterWatch                           *model.App
		wantEnabled, wantPrune, wantSelfHeal bool
	}{
		{"prior watch only", nil, true, true, false},
		{"Self heal changed during save", &healing, true, false, true},
		{"Auto-sync disabled during save", &web, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := buildSyncTestModel(100, 30)
			m.state.Apps = []model.App{web}
			m.state.Index = model.BuildAppIndex(m.state.Apps)
			m.applyBatchAppUpdate(model.AppUpdatedMsg{App: enabled})

			m.handleSyncPolicy()
			st := m.state.Modals.SyncPolicy
			if st == nil || len(st.Targets) != 1 {
				t.Fatalf("expected one target, got %+v", st)
			}
			st.Prune = true
			_, cmd := m.executeSyncPolicy()
			if cmd == nil || !st.Loading || st.SaveSeq == 0 {
				t.Fatal("expected an in-flight save")
			}
			if tc.laterWatch != nil {
				m.applyBatchAppUpdate(model.AppUpdatedMsg{App: *tc.laterWatch})
			}
			m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
				Targets:     st.Targets,
				Applied:     []model.SyncPolicyApplied{{Target: st.Targets[0], Enabled: true, Prune: true}},
				SaveSeq:     st.SaveSeq,
				SwitchEpoch: m.switchEpoch,
			})

			got := m.state.Apps[0]
			if got.AutoSyncEnabled != tc.wantEnabled || got.AutoSyncPrune != tc.wantPrune || got.AutoSyncSelfHeal != tc.wantSelfHeal {
				t.Fatalf("unexpected policy after completion: enabled=%v prune=%v selfHeal=%v", got.AutoSyncEnabled, got.AutoSyncPrune, got.AutoSyncSelfHeal)
			}
		})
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
		t.Fatalf("app flags before the watch reports the save = %v %v %v, want off on on", app.AutoSyncEnabled, app.AutoSyncPrune, app.AutoSyncSelfHeal)
	}
	if m.state.APIVersion != "v3.6.3" {
		t.Fatalf("version = %q", m.state.APIVersion)
	}
	if m.state.UI.FooterNotice == "" {
		t.Fatal("the status bar stays on Ready, so the result has to be a footer notice")
	}
}

func TestSyncPolicy_CursorAndSaveRespectAppNamespace(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	dev, prod := "dev", "prod"
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &dev},
		{Name: "web", AppNamespace: &prod, AutoSyncEnabled: true},
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Navigation.SelectedIdx = 1

	next, _ := m.handleKeyMsg(testKeyMsg("ctrl+s"))
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if st == nil || len(st.Targets) != 1 || st.Targets[0].AppNamespace == nil || *st.Targets[0].AppNamespace != prod || !st.Enabled {
		t.Fatalf("expected prod/web and its policy, got %+v", st)
	}

	m.handleKeyMsg(testKeyMsg("p"))
	_, cmd := m.handleKeyMsg(testKeyMsg("enter"))
	if cmd == nil || !st.Loading || !st.Prune {
		t.Fatalf("expected a pending save with Prune enabled, got %+v", st)
	}
	m.applySyncPolicyCompleted(model.SyncPolicyCompletedMsg{
		Targets:     st.Targets,
		Applied:     []model.SyncPolicyApplied{{Target: st.Targets[0], Enabled: true, Prune: true}},
		SaveSeq:     st.SaveSeq,
		SwitchEpoch: m.switchEpoch,
	})
	if m.state.Apps[0].AutoSyncPrune || !m.state.Apps[1].AutoSyncPrune {
		t.Fatalf("Prune should change only for prod/web, got dev=%v prod=%v", m.state.Apps[0].AutoSyncPrune, m.state.Apps[1].AutoSyncPrune)
	}
}
