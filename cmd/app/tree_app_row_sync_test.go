package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func treeRowApp(namespaceAndName string) model.App {
	namespace, name, _ := strings.Cut(namespaceAndName, "/")
	return model.App{Name: name, AppNamespace: charStr(namespace)}
}

func treeRowModel(t *testing.T, loadOrder []string) (*Model, *charAPILog) {
	t.Helper()
	namespaces := sameNameNamespacesOf(loadOrder)
	m := sameNameCheckedModel(t, namespaces...)
	sameNameMoveCursorTo(t, m, namespaces[0])
	apiLog := h4API(t, m)
	next, _ := m.handleOpenResourcesForSelection()
	for _, shown := range loadOrder {
		app := treeRowApp(shown)
		base := "/api/v1/applications/" + app.Name
		apiLog.answer("GET "+base+"/resource-tree", http.StatusOK,
			fmt.Sprintf(`{"nodes":[{"uid":"svc-uid","version":"v1","kind":"Service","name":"%s-svc","namespace":"shop"}]}`, app.Name))
		apiLog.answer("POST "+base+"/sync", http.StatusOK, "{}")
		m = next.(*Model)
		next, _ = m.Update(charRunWithTimeout(t, m.startLoadingResourceTree(m.checkedApp(app.CheckKey()))))
	}
	return next.(*Model), apiLog
}

func treeRowUnderCursor(m *Model) string {
	_, kind, _, name, _ := m.treeView.SelectedResource()
	return fmt.Sprintf("%s %s, app row: %t", kind, name, m.treeView.IsSelectedSyntheticRoot())
}

func treeRowSyncRequests(apiLog *charAPILog) []string {
	var syncs []string
	for _, req := range apiLog.Requests() {
		if req.Method == http.MethodPost {
			syncs = append(syncs, strings.TrimSuffix(req.Path+"?"+req.Query, "?"))
		}
	}
	return syncs
}

type treeRowCase struct {
	loadOrder []string
	moves     string
	app       string
	request   string
}

const (
	treeRowSyncAPI          = "/api/v1/applications/api/sync?appNamespace=argocd"
	treeRowSyncWebInTeamA   = "/api/v1/applications/web/sync?appNamespace=team-a"
	treeRowSyncWebInTeamB   = "/api/v1/applications/web/sync?appNamespace=team-b"
	treeRowSyncWebNowhere   = "/api/v1/applications/web/sync"
	treeRowToWeb            = "down down"
	treeRowToWebAndBack     = "down down up up"
	treeRowToWebBackAndAway = "down down up up down down"
)

func treeRowCases() []treeRowCase {
	cases := []treeRowCase{
		{[]string{"argocd/api"}, "", "api", treeRowSyncAPI},
		{[]string{"team-a/web"}, "", "web", treeRowSyncWebInTeamA},
		{[]string{"team-b/web"}, "", "web", treeRowSyncWebInTeamB},
		{[]string{"/web"}, "", "web", treeRowSyncWebNowhere},
	}
	for web, request := range map[string]string{"team-b/web": treeRowSyncWebInTeamB, "/web": treeRowSyncWebNowhere} {
		for _, loadOrder := range [][]string{{"argocd/api", web}, {web, "argocd/api"}} {
			cases = append(cases,
				treeRowCase{loadOrder, "", "api", treeRowSyncAPI},
				treeRowCase{loadOrder, treeRowToWeb, "web", request},
				treeRowCase{loadOrder, treeRowToWebAndBack, "api", treeRowSyncAPI},
				treeRowCase{loadOrder, treeRowToWebBackAndAway, "web", request},
			)
		}
	}
	return cases
}

func TestTreeAppRowSync_GoesToTheAppUnderTheCursor(t *testing.T) {
	for _, c := range treeRowCases() {
		t.Run(fmt.Sprintf("trees loaded %q, moves %q, on %s", c.loadOrder, c.moves, c.app), func(t *testing.T) {
			m, apiLog := treeRowModel(t, c.loadOrder)
			m = sameNameFeedKeys(t, m, strings.Fields(c.moves)...)
			if got, want := treeRowUnderCursor(m), "Application "+c.app+", app row: true"; got != want {
				t.Fatalf("the cursor is on %q, want %q", got, want)
			}

			m = sameNameFeedKeys(t, m, "s")
			if offered := m.state.Modals.ConfirmTarget; offered == nil || *offered != c.app {
				t.Errorf("want the dialog to offer %s, got %s", c.app, m5BoolStr(offered))
			}
			sameNameFeedKeys(t, m, "y")

			if got := treeRowSyncRequests(apiLog); !slices.Equal(got, []string{c.request}) {
				t.Errorf("want the sync request %s, got %q", c.request, got)
			}
		})
	}
}

func TestTreeResourceSync_InATreeOfSeveralAppsOffersTheResourceNotTheApp(t *testing.T) {
	keysToSync := map[string]string{
		"cursor on the resource":                     "down down down s",
		"resource checked, cursor on the row of api": "down down down space up up up s",
		"resource checked, cursor on the row of web": "down down down space up s",
	}
	want := []model.ResourceSyncTarget{{AppName: "web", Kind: "Service", Namespace: "shop", Name: "web-svc"}}
	for name, keys := range keysToSync {
		t.Run(name, func(t *testing.T) {
			m, _ := treeRowModel(t, []string{"team-b/web", "argocd/api"})

			m = sameNameFeedKeys(t, m, strings.Fields(keys)...)

			if m.state.Mode != model.ModeConfirmResourceSync || m.state.Modals.ConfirmTarget != nil {
				t.Errorf("want only the resource sync dialog, got mode %s", m.state.Mode)
			}
			if got := m.state.Modals.ResourceSyncTargets; !slices.Equal(got, want) {
				t.Errorf("want targets %+v, got %+v", want, got)
			}
		})
	}
}
