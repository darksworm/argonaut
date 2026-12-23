package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestR313_SyncPolicyCommandWithoutAnAppUsesTheAppUnderTheCursor(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	m.state.Apps = []model.App{{Name: "api"}, {Name: "web"}}
	m.state.Navigation.SelectedIdx = 1

	m.handleSyncPolicyCommand("")

	st := m.state.Modals.SyncPolicy
	if st == nil || len(st.Targets) != 1 || st.Targets[0].AppName != "web" {
		t.Fatalf("want the dialog for web, the app under the cursor, got %+v", st)
	}
}

func TestR313_SyncPolicyRefusalIsShownInTheFooterAndRecordedAsAStatus(t *testing.T) {
	const refusal = "No application selected"
	m := buildSyncTestModel(100, 30)

	cmd := m.syncPolicyNotice(refusal)

	if got := m.state.UI.FooterNotice; got != refusal {
		t.Errorf("footer notice %q, want %q", got, refusal)
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("want 2 commands, the footer timer and the status, got %#v", batch)
	}
	if got, want := batch[1](), (model.StatusChangeMsg{Status: refusal}); got != want {
		t.Errorf("status message %#v, want %#v", got, want)
	}
}

func TestR313_SyncPolicyTargetIsQualifiedOnlyWithBothNamespaceAndName(t *testing.T) {
	for _, arg := range []string{"/web", "team-a/", "/"} {
		namespace, name, qualified := splitSyncPolicyTarget(arg)
		if namespace != "" || name != arg || qualified {
			t.Errorf("%q: got namespace %q, name %q, qualified %t; want the whole text as a bare name", arg, namespace, name, qualified)
		}
	}
}
