package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestSyncPolicyCommand_OneMatchOpensThatApp verifies a unique typed name
// still opens the popup for that app, including its namespace.
func TestSyncPolicyCommand_OneMatchOpensThatApp(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	ns := "argocd"
	m.state.Apps = []model.App{{Name: "guestbook", AppNamespace: &ns}}

	next, _ := m.handleSyncPolicyCommand("guestbook")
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
// share a name do not open the popup. The status asks for namespace/name or a selection.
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
// selects the app in that application namespace when names collide.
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
// matches two apps does not open the popup. Both rows look selected.
func TestSyncPolicySelection_DuplicateNameDoesNotOpen(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	nsProd := "prod"
	nsDev := "dev"
	m.state.Apps = []model.App{
		{Name: "web", AppNamespace: &nsProd},
		{Name: "web", AppNamespace: &nsDev},
	}
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "web")

	next, _ := m.handleSyncPolicy("")
	m = next.(*Model)

	if m.state.Mode == model.ModeConfirmSyncPolicy || m.state.Modals.SyncPolicy != nil {
		t.Fatal("ambiguous selection must not open the sync policy popup")
	}
	const want = "Multiple apps named web — clear the selection and edit that row"
	if m.state.UI.FooterNotice != want {
		t.Fatalf("footer notice %q, want %q", m.state.UI.FooterNotice, want)
	}
}

// TestSyncPolicySelection_DistinctNamesOpen verifies several different app
// names still open together.
func TestSyncPolicySelection_DistinctNamesOpen(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{{Name: "web"}, {Name: "api"}}
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "web")
	m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, "api")

	next, _ := m.handleSyncPolicy("")
	m = next.(*Model)

	st := m.state.Modals.SyncPolicy
	if m.state.Mode != model.ModeConfirmSyncPolicy || st == nil || len(st.Targets) != 2 {
		t.Fatalf("expected two targets, mode %s state %+v", m.state.Mode, st)
	}
}
