package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestHandleKeyMsg_CtrlSOpensSyncPolicy verifies Ctrl+S opens the dialog in
// the apps and tree views, with the current targets, and is ignored elsewhere
func TestHandleKeyMsg_CtrlSOpensSyncPolicy(t *testing.T) {
	ns := "prod"
	web := model.App{Name: "web", AppNamespace: &ns}
	api := model.App{Name: "api", AppNamespace: &ns}

	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{web}
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	next, cmd := m.handleKeyMsg(testKeyMsg("ctrl+s"))
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if cmd != nil || m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 1 || st.Targets[0].AppName != "web" {
		t.Fatalf("apps Ctrl+S = mode %s state %+v cmd %v", m.state.Mode, st, cmd != nil)
	}

	m = buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{web, api}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, web.CheckKey())
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, api.CheckKey())
	next, _ = m.handleKeyMsg(testKeyMsg("ctrl+s"))
	m = next.(*Model)
	st = m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 2 {
		t.Fatalf("apps selection Ctrl+S = mode %s targets %+v", m.state.Mode, st)
	}

	m = buildEventsPaneTestModel()
	next, cmd = m.handleKeyMsg(testKeyMsg("ctrl+s"))
	m = next.(*Model)
	st = m.state.Modals.SyncPolicy
	if cmd != nil || m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 1 || st.Targets[0].AppName != "test-app" {
		t.Fatalf("tree Ctrl+S = mode %s state %+v cmd %v", m.state.Mode, st, cmd != nil)
	}

	m = buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{web}
	m.state.Navigation.View = model.ViewClusters
	next, cmd = m.handleKeyMsg(testKeyMsg("ctrl+s"))
	m = next.(*Model)
	if cmd != nil || m.state.Mode != model.ModeNormal || m.state.Modals.SyncPolicy != nil {
		t.Fatalf("clusters Ctrl+S should be ignored, mode %s modal %+v cmd %v", m.state.Mode, m.state.Modals.SyncPolicy, cmd != nil)
	}
}

// TestHandleKeyMsg_CtrlDStillDeletes verifies Ctrl+D is still delete after
// Ctrl+S took the sync-policy shortcut
func TestHandleKeyMsg_CtrlDStillDeletes(t *testing.T) {
	m := buildDeleteTestModel(100, 30)
	next, cmd := m.handleKeyMsg(testKeyMsg("ctrl+d"))
	m = next.(*Model)
	if cmd != nil || m.state.Mode != model.ModeConfirmAppDelete || m.state.Modals.SyncPolicy != nil {
		t.Fatalf("apps Ctrl+D = mode %s modal %+v cmd %v", m.state.Mode, m.state.Modals.SyncPolicy, cmd != nil)
	}

	m = buildEventsPaneTestModel()
	m.treeView.SetSelectedIndex(1)
	next, _ = m.handleKeyMsg(testKeyMsg("ctrl+d"))
	m = next.(*Model)
	if m.state.Mode != model.ModeConfirmResourceDelete || m.state.Modals.SyncPolicy != nil {
		t.Fatalf("tree Ctrl+D = mode %s, want resource delete", m.state.Mode)
	}
}

func TestHandleKeyMsg_SyncPolicySelfHeal(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{{Name: "web"}}
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	next, _ := m.handleKeyMsg(testKeyMsg("ctrl+s"))
	m = next.(*Model)
	next, _ = m.handleKeyMsg(testKeyMsg("s"))
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || !st.SelfHeal || st.Prune || st.Enabled {
		t.Fatalf("s should enable only Self heal, mode %s state %+v", m.state.Mode, st)
	}

	next, _ = m.handleKeyMsg(testKeyMsg("esc"))
	m = next.(*Model)
	if m.state.Mode != model.ModeNormal || m.state.Modals.SyncPolicy != nil {
		t.Fatal("Esc should close the sync policy dialog")
	}
}
