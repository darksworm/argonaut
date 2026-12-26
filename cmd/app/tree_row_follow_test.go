package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func treeRowStreamServicesOfAPI(m *Model, services ...string) *Model {
	nodes := make([]string, len(services))
	for i, name := range services {
		nodes[i] = fmt.Sprintf(`{"uid":"%s-uid","version":"v1","kind":"Service","name":"%s","namespace":"shop"}`, name, name)
	}
	next, _ := m.Update(model.ResourceTreeStreamMsg{
		AppName: "api", AppNamespace: "argocd", TreeJSON: []byte(`{"nodes":[` + strings.Join(nodes, ",") + `]}`),
	})
	return next.(*Model)
}

func TestTreeResourceSync_AfterTheCheckedResourceIsGoneOffersTheRowUnderTheCursor(t *testing.T) {
	m, _ := treeRowModel(t, []string{"argocd/api"})
	m = treeRowStreamServicesOfAPI(m, "a", "b", "c")
	m = sameNameFeedKeys(t, m, "down", "space", "down")
	treeRowRequireCursorOn(t, m, "Service b")

	m = treeRowStreamServicesOfAPI(m, "b", "c")
	m = sameNameFeedKeys(t, m, "s")

	if m.state.Mode != model.ModeConfirmResourceSync || m.state.Modals.ConfirmTarget != nil {
		t.Errorf("want only the resource sync dialog, got mode %s for the app %s", m.state.Mode, m5BoolStr(m.state.Modals.ConfirmTarget))
	}
	want := []model.ResourceSyncTarget{{AppName: "api", Kind: "Service", Namespace: "shop", Name: "b"}}
	if got := m.state.Modals.ResourceSyncTargets; !slices.Equal(got, want) {
		t.Errorf("want targets %+v, got %+v", want, got)
	}
}
