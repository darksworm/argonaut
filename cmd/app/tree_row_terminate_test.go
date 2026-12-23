package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func (p treeRowPlace) request(method, endpoint string) string {
	app := p.ownerApp()
	request := method + " /api/v1/applications/" + app.Name + endpoint
	if namespace := appNamespaceOrEmpty(app.AppNamespace); namespace != "" {
		request += "?appNamespace=" + namespace
	}
	return request
}

func treeRowRequests(apiLog *charAPILog, isWanted func(charAPIRequest) bool) []string {
	var requests []string
	for _, req := range apiLog.Requests() {
		if isWanted(req) {
			requests = append(requests, strings.TrimSuffix(req.Method+" "+req.Path+"?"+req.Query, "?"))
		}
	}
	return requests
}

func treeRowRequireOnly(t *testing.T, got []string, want string) {
	t.Helper()
	if !slices.Equal(got, []string{want}) {
		t.Errorf("want only %q, got %q", want, got)
	}
}

func treeRowIsDelete(req charAPIRequest) bool {
	return req.Method == http.MethodDelete
}

func treeRowAnswerRunningSyncs(apiLog *charAPILog) {
	for _, name := range []string{"api", "web"} {
		route := "/api/v1/applications/" + name
		apiLog.answer("GET "+route, http.StatusOK, `{"metadata":{"name":"`+name+`"},"spec":{},"status":{"operationState":{"phase":"Running"}}}`)
		apiLog.answer("DELETE "+route+"/operation", http.StatusOK, "{}")
	}
}

func treeRowLoadRunningPaneDetails(t *testing.T, m *Model, apiLog *charAPILog) *Model {
	t.Helper()
	treeRowAnswerRunningSyncs(apiLog)
	st := m.state.Events
	target := model.SyncStatusTarget{AppName: st.Target.AppName, AppNamespace: st.Target.AppNamespace}
	next, _ := m.Update(charRunWithTimeout(t, m.loadSyncStatus(target, st.LoadSeq)))
	m = next.(*Model)
	if details := m.state.Events.Details; details == nil || details.Phase != runningPhase {
		t.Fatalf("the pane shows no running sync: %+v", details)
	}
	return m
}

func TestTreeTerminate_StopsOnlyTheSyncOfTheAppUnderTheCursor(t *testing.T) {
	for _, place := range treeRowPlaces() {
		t.Run(place.String(), func(t *testing.T) {
			m, apiLog := treeRowModelAt(t, place)
			m = treeRowLoadRunningPaneDetails(t, m, apiLog)

			sameNameFeedKeys(t, m, "t", "y")

			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDelete), place.request(http.MethodDelete, "/operation"))
		})
	}
}

func TestTreeTerminate_AfterALiveUpdateStopsOnlyTheSyncOfTheAppNowUnderTheCursor(t *testing.T) {
	for _, update := range treeRowLiveUpdates() {
		t.Run(update.String(), func(t *testing.T) {
			m, apiLog := treeRowAfterLiveUpdate(t, update)
			m = treeRowLoadRunningPaneDetails(t, m, apiLog)

			sameNameFeedKeys(t, m, "t", "y")

			owner := treeRowPlace{owner: update.ownerAfter}
			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDelete), owner.request(http.MethodDelete, "/operation"))
		})
	}
}

func treeRowListSyncPhase(m *Model, phase string) {
	for i := range m.state.Apps {
		m.state.Apps[i].SyncOp = &model.SyncOpSummary{Phase: phase}
	}
}

var treeRowPanesWithoutDetailsOfTheRow = map[string]func(m *Model){
	"pane closed": func(m *Model) { m.closePane() },
	"pane details loading": func(m *Model) {
		m.state.Events.Details = nil
		m.state.Events.DetailsLoading = true
	},
	"pane on another app": func(m *Model) {
		m.state.Events.Target = model.EventsTarget{AppName: "worker", AppNamespace: "argocd"}
		m.state.Events.Details = &model.SyncStatusDetails{Phase: runningPhase}
	},
	"pane on the app of the same name in another namespace": func(m *Model) {
		m.state.Events.Target.AppNamespace = "elsewhere"
		m.state.Events.Details = &model.SyncStatusDetails{Phase: runningPhase}
	},
}

func TestTreeTerminate_WithoutPaneDetailsOfTheRowTakesTheSyncStateFromTheList(t *testing.T) {
	for name, changePane := range treeRowPanesWithoutDetailsOfTheRow {
		for _, place := range slices.Concat(treeRowPlacesInOneTree(), treeRowPlacesInTwoTrees()) {
			t.Run(name+", "+place.String(), func(t *testing.T) {
				m, apiLog := treeRowModelAt(t, place)
				treeRowAnswerRunningSyncs(apiLog)
				treeRowListSyncPhase(m, runningPhase)
				changePane(m)

				sameNameFeedKeys(t, m, "t", "y")

				treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDelete), place.request(http.MethodDelete, "/operation"))
			})
		}
	}
}

func TestTreeTerminate_WithoutPaneDetailsOfTheRowDoesNothingWhenThatAppIsNotSyncing(t *testing.T) {
	for name, changePane := range treeRowPanesWithoutDetailsOfTheRow {
		t.Run(name, func(t *testing.T) {
			m, _ := treeRowModel(t, []string{"argocd/api", "team-b/web"})
			treeRowListSyncPhase(m, "Succeeded")
			changePane(m)

			m = sameNameFeedKeys(t, m, "t")

			if m.state.Modals.Terminate != nil {
				t.Errorf("want no dialog, got one for %+v", m.state.Modals.Terminate.Targets)
			}
		})
	}
}

func treeRowListApp(m *Model, namespaceAndName, phase string) {
	app := treeRowApp(namespaceAndName)
	app.SyncOp = &model.SyncOpSummary{Phase: phase}
	m.state.Apps = append(m.state.Apps, app)
	m.state.Index = model.BuildAppIndex(m.state.Apps)
}

var treeRowLoadOrdersWithWeb = [][]string{{"team-b/web"}, {"argocd/api", "team-b/web"}, {"team-b/web", "argocd/api"}}

func TestTreeTerminate_OnAChildAppStopsOnlyTheSyncOfTheChild(t *testing.T) {
	for _, paneIsOpen := range []bool{true, false} {
		for _, loadOrder := range treeRowLoadOrdersWithWeb {
			t.Run(fmt.Sprintf("trees loaded %q, pane open %t", loadOrder, paneIsOpen), func(t *testing.T) {
				m, apiLog := treeRowModel(t, loadOrder)
				treeRowListApp(m, "team-a/child", runningPhase)
				treeRowListApp(m, "team-c/child", runningPhase)
				apiLog.answer("DELETE /api/v1/applications/child/operation", http.StatusOK, "{}")
				m = treeRowMoveToChildAppOfWeb(t, m, "team-c/child")
				m = treeRowLoadRunningPaneDetails(t, m, apiLog)
				if !paneIsOpen {
					m.closePane()
				}

				sameNameFeedKeys(t, m, "t", "y")

				child := treeRowPlace{owner: "team-c/child"}
				treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDelete), child.request(http.MethodDelete, "/operation"))
			})
		}
	}
}

func TestTreeTerminate_OnAChildAppThatIsNotSyncingLeavesTheRunningParentAlone(t *testing.T) {
	for _, loadOrder := range treeRowLoadOrdersWithWeb {
		t.Run(strings.Join(loadOrder, " then "), func(t *testing.T) {
			m, apiLog := treeRowModel(t, loadOrder)
			treeRowListSyncPhase(m, runningPhase)
			treeRowListApp(m, "team-c/child", "Succeeded")
			m = treeRowMoveToChildAppOfWeb(t, m, "team-c/child")
			m = treeRowLoadRunningPaneDetails(t, m, apiLog)

			m = sameNameFeedKeys(t, m, "t")

			if m.state.Modals.Terminate != nil {
				t.Errorf("want no dialog, got one for %+v", m.state.Modals.Terminate.Targets)
			}
		})
	}
}
