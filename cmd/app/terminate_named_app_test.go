package main

import (
	"net/http"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func namedTerminateListModel(t *testing.T, checked ...string) (*Model, *charAPILog) {
	t.Helper()
	m := sameNameCheckedModel(t, checked...)
	for i := range m.state.Apps {
		m.state.Apps[i].SyncOp = &model.SyncOpSummary{Phase: runningPhase}
	}
	sameNameMoveCursorTo(t, m, "team-a")
	apiLog := h4API(t, m)
	for _, name := range []string{"api", "web"} {
		apiLog.answer(terminateRoute(name), http.StatusOK, "{}")
	}
	return m, apiLog
}

func TestTerminateCommand_WithANameStopsOnlyTheSyncOfThatApp(t *testing.T) {
	for start, checked := range map[string][]string{"cursor on another app": nil, "another app checked": {"team-a"}} {
		for command, want := range map[string]string{
			"terminate api":        "DELETE /api/v1/applications/api/operation?appNamespace=argocd",
			"terminate team-b/web": "DELETE /api/v1/applications/web/operation?appNamespace=team-b",
		} {
			t.Run(start+", "+command, func(t *testing.T) {
				m, apiLog := namedTerminateListModel(t, checked...)

				s4Enter(m, command)
				sameNameFeedKeys(t, m, "y")

				treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDelete), want)
			})
		}
	}
}

func TestTerminateCommand_WithANameLeavesTheChecksAlone(t *testing.T) {
	m, apiLog := namedTerminateListModel(t, "team-a")

	s4Enter(m, "terminate api")
	m = sameNameFeedKeys(t, m, "y")

	treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDelete),
		"DELETE /api/v1/applications/api/operation?appNamespace=argocd")
	expectChecks(t, m, "web")
}

func TestTerminateCommand_OfANamedAppWithoutARunningSyncSaysSo(t *testing.T) {
	m, apiLog := namedTerminateListModel(t)
	m.state.Apps[m.watchAppIndex("api", charStr("argocd"))].SyncOp = nil

	s4Enter(m, "terminate api")
	sameNameFeedKeys(t, m, "y")

	expectFooterNotice(t, m, "No running sync in api")
	if got := apiLog.Requests(); len(got) != 0 {
		t.Errorf("want no request, got %v", got)
	}
}

func TestTerminateCommand_CompletesAPartOfANameLikeTheOtherAppCommands(t *testing.T) {
	m, _ := namedTerminateListModel(t)

	s4Enter(m, "terminate ap")

	if st := m.state.Modals.Terminate; st == nil || targetNames(st.Targets) != "argocd/api" {
		t.Errorf("want the dialog for argocd/api, got %+v", st)
	}
}

func TestTerminateCommand_WithANameThatFitsSeveralAppsStopsNothingAndSaysWhy(t *testing.T) {
	for start, checked := range map[string][]string{"cursor on a running app": nil, "a running app checked": {"team-a"}} {
		t.Run(start, func(t *testing.T) {
			m, apiLog := namedTerminateListModel(t, checked...)

			s4Enter(m, "terminate web")
			sameNameFeedKeys(t, m, "y")

			expectFooterNotice(t, m, namedAppAmbiguousNotice)
			if got := apiLog.Requests(); len(got) != 0 {
				t.Errorf("want no request, got %v", got)
			}
		})
	}
}
