package main

import (
	"slices"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestSyncPolicyCommand_OneMatchOpensThatApp verifies a unique typed name
// still opens the popup for that app, including its namespace
func TestSyncPolicyCommand_OneMatchOpensThatApp(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "argocd"
	m.state.Apps = []model.App{{Name: "guestbook", AppNamespace: &ns}}

	next, _ := m.handleSyncPolicyCommand("GuestBook")
	m = next.(*Model)

	if m.state.Mode != model.ModeConfirmSyncPolicy {
		t.Fatalf("expected sync policy popup, got mode %s", m.state.Mode)
	}
	st := m.state.Modals.SyncPolicy
	if st == nil || len(st.Targets) != 1 {
		t.Fatalf("expected one target, got %+v", st)
	}
	if st.Targets[0].AppName != "guestbook" || st.Targets[0].AppNamespace == nil || *st.Targets[0].AppNamespace != ns {
		t.Fatalf("expected guestbook in %s, got %+v", ns, st.Targets[0])
	}
}

// TestSyncPolicyCommand_DuplicateNameAsksForNamespace verifies two apps that
// share a name do not open the popup. The status asks for namespace/name or a selection
func TestSyncPolicyCommand_DuplicateNameAsksForNamespace(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	nsArgocd := "argocd"
	nsTeamA := "team-a"
	m.state.Apps = []model.App{
		{Name: "guestbook", AppNamespace: &nsArgocd},
		{Name: "guestbook", AppNamespace: &nsTeamA},
	}

	next, cmd := m.handleSyncPolicyCommand("guestbook")
	m = next.(*Model)

	if m.state.Mode == model.ModeConfirmSyncPolicy || m.state.Modals.SyncPolicy != nil {
		t.Fatal("duplicate name must not open the sync policy popup")
	}
	if cmd == nil {
		t.Fatal("expected a status command")
	}
	const want = "Multiple apps named guestbook — pass namespace/name or select one"
	if m.state.UI.FooterNotice != want {
		t.Fatalf("footer notice %q, want %q", m.state.UI.FooterNotice, want)
	}
}

// TestSyncPolicyCommand_NamespaceQualifiedOpensThatApp verifies namespace/name
// selects the app in that application namespace when names collide
func TestSyncPolicyCommand_NamespaceQualifiedOpensThatApp(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	nsArgocd := "argocd"
	nsTeamA := "team-a"
	m.state.Apps = []model.App{
		{Name: "guestbook", AppNamespace: &nsArgocd, AutoSyncEnabled: true},
		{Name: "guestbook", AppNamespace: &nsTeamA, AutoSyncPrune: true},
	}

	next, _ := m.handleSyncPolicyCommand("team-a/guestbook")
	m = next.(*Model)

	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 1 {
		t.Fatalf("expected one popup target, mode %s state %+v", m.state.Mode, st)
	}
	if st.Targets[0].AppNamespace == nil || *st.Targets[0].AppNamespace != nsTeamA {
		t.Fatalf("expected namespace %s, got %+v", nsTeamA, st.Targets[0])
	}
	if st.Enabled || !st.Prune {
		t.Fatalf("expected the team-a app's policy, enabled %v prune %v", st.Enabled, st.Prune)
	}
}

// TestSyncPolicySelection_DuplicateNameDoesNotOpen verifies a checked name that
// matches two apps does not open the popup. Both rows look selected
func TestSyncPolicySelection_DuplicateNameDoesNotOpen(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	nsProd := "prod"
	nsDev := "dev"
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &nsProd},
		{Name: "web", AppNamespace: &nsDev},
	}
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "web")

	next, _ := m.handleSyncPolicy()
	m = next.(*Model)

	if m.state.Mode == model.ModeConfirmSyncPolicy || m.state.Modals.SyncPolicy != nil {
		t.Fatal("ambiguous selection must not open the sync policy popup")
	}
	const want = "Multiple apps named web — clear the selection and edit that row"
	if m.state.UI.FooterNotice != want {
		t.Fatalf("footer notice %q, want %q", m.state.UI.FooterNotice, want)
	}
}

// Untouched Mixed controls keep each app's value when other controls change.
func TestSyncPolicySelection_MixedControls(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{
		{Name: "web", AutoSyncPrune: true},
		{Name: "api", AutoSyncEnabled: true, AutoSyncSelfHeal: true},
	}
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "web")
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "api")

	next, _ := m.handleSyncPolicy()
	m = next.(*Model)

	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 2 {
		t.Fatalf("expected two targets, mode %s state %+v", m.state.Mode, st)
	}
	if !st.EnabledMixed || !st.PruneMixed || !st.SelfHealMixed {
		t.Fatalf("expected all three controls to be Mixed, got %+v", st)
	}

	want := []syncPolicyWrite{
		{target: model.AppActionTarget{AppName: "web"}, prune: true},
		{target: model.AppActionTarget{AppName: "api"}, enabled: true, selfHeal: true},
	}
	if got := m.syncPolicyWrites(st); !slices.Equal(got, want) {
		t.Fatalf("untouched controls: got %+v, want %+v", got, want)
	}

	// Set Auto-sync and Prune, leaving only Self heal Mixed.
	m.handleKeyMsg(testKeyMsg("a"))
	m.handleKeyMsg(testKeyMsg("p"))
	want[0].enabled = true
	want[1].prune = true
	if got := m.syncPolicyWrites(st); !slices.Equal(got, want) {
		t.Fatalf("after setting Auto-sync and Prune: got %+v, want %+v", got, want)
	}
}

func TestSyncPolicyCommand_ValidateAndDispatch(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{{Name: "api"}, {Name: "web"}}
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	m = runCommand(t, m, "syncpolicy missing")
	if m.state.Mode != model.ModeCommand || !m.state.UI.CommandInvalid || m.state.Modals.SyncPolicy != nil {
		t.Fatalf("unknown app should stay in command mode, mode %s invalid %v", m.state.Mode, m.state.UI.CommandInvalid)
	}

	m = runCommand(t, m, "syncpolicy web")
	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 1 || st.Targets[0].AppName != "web" {
		t.Fatalf("expected the named app instead of the cursor row, mode %s state %+v", m.state.Mode, st)
	}
}

func TestSplitSyncPolicyTarget_ExtraSlash(t *testing.T) {
	ns, name, qualified := splitSyncPolicyTarget("a/b/c")
	if qualified || ns != "" || name != "a/b/c" {
		t.Fatalf("expected an unqualified argument, got namespace=%q name=%q qualified=%v", ns, name, qualified)
	}
}
