package main

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

const anotherOperationInProgress = "error setting app operation: rpc error: code = FailedPrecondition desc = another operation is already in progress"

func syncModel(t *testing.T, busy ...string) (*Model, *a1Server) {
	t.Helper()
	a1ShortDelays(t)
	s := a1API(t)
	m := a1Model(s)
	m.state.Mode = model.ModeNormal
	m.state.Navigation.View = model.ViewApps
	a4Answers(s, m)
	for _, app := range busy {
		s.log.answer(a4SyncRoute(app), http.StatusBadRequest, a1ArgoError(9, anotherOperationInProgress))
	}
	return m, s
}

func confirmSync(t *testing.T, m *Model) *Model {
	t.Helper()
	m.handleKeyMsg(testKeyMsg("s"))
	_, cmd := m.handleKeyMsg(testKeyMsg("y"))
	if cmd == nil {
		t.Fatal("the confirmed sync sent nothing")
	}
	m, _ = updated(m, charRunWithTimeout(t, cmd))
	return m
}

func shownError(t *testing.T, m *Model) string {
	t.Helper()
	if m.state.Mode != model.ModeError {
		t.Fatalf("mode %q, want the error screen", m.state.Mode)
	}
	return strings.Join(strings.Fields(stripANSI(m.errorViewBody())), " ")
}

func TestSync_OfABusyAppNamesItAndTheWayOut(t *testing.T) {
	m, _ := syncModel(t, "api")
	putCursorOn(t, m, "api")

	m = confirmSync(t, m)

	shown := shownError(t, m)
	want := "Message: argocd/api already has a running operation, so its sync did not start. " +
		"Suggestion: Wait until the operation ends, then sync again. Or stop it: once its resource tree shows Phase Running, run :terminate on argocd/api."
	if !strings.Contains(shown, want) {
		t.Errorf("the error screen shows\n%s\nwant\n%s", shown, want)
	}
	if strings.Contains(shown, "{") || strings.Contains(shown, "Cause:") {
		t.Errorf("the error screen shows the raw server answer:\n%s", shown)
	}
}

func TestSync_OfSeveralAppsNamesTheBusyOnesAndSyncsTheRest(t *testing.T) {
	m, s := syncModel(t, "api", "worker")
	m.state.Selections.SelectedApps = charCheckSet("api", "web", "worker")

	m = confirmSync(t, m)

	shown := shownError(t, m)
	want := "Message: These apps already have a running operation, so their sync did not start: argocd/api, argocd/worker. " +
		"The sync of the other app started."
	if !strings.Contains(shown, want) {
		t.Errorf("the error screen shows\n%s\nwant\n%s", shown, want)
	}
	if got := len(s.log.Requests()); got != 3 {
		t.Errorf("%d sync requests, want 1 for each of the 3 apps", got)
	}
}

func TestSync_KeepsOnlyTheBusyAppsCheckedForTerminate(t *testing.T) {
	m, _ := syncModel(t, "api", "worker")
	m.state.Selections.SelectedApps = charCheckSet("api", "web", "worker")

	m = confirmSync(t, m)

	if got, want := m.state.Selections.SelectedApps, charCheckSet("api", "worker"); !maps.Equal(got, want) {
		t.Errorf("checked after the sync: %v, want only the busy apps %v", got, want)
	}
}

func TestSync_KeepsTheAppsThatWereCheckedWhileItRan(t *testing.T) {
	m, _ := syncModel(t, "api")
	m.state.Selections.SelectedApps = charCheckSet("api", "web")

	m = toggleCheckDuringSync(t, m, "worker")

	if got, want := m.state.Selections.SelectedApps, charCheckSet("api", "worker"); !maps.Equal(got, want) {
		t.Errorf("checked after the sync: %v, want the busy app and the app checked meanwhile %v", got, want)
	}
}

func TestSync_ChecksABusyAppAgainThatWasUncheckedWhileItRan(t *testing.T) {
	m, _ := syncModel(t, "api", "worker")
	m.state.Selections.SelectedApps = charCheckSet("api", "web", "worker")

	m = toggleCheckDuringSync(t, m, "worker")

	if got, want := m.state.Selections.SelectedApps, charCheckSet("api", "worker"); !maps.Equal(got, want) {
		t.Errorf("checked after the sync: %v, want both busy apps for :terminate %v", got, want)
	}
}

func toggleCheckDuringSync(t *testing.T, m *Model, app string) *Model {
	t.Helper()
	wasChecked := m.state.Selections.SelectedApps[charCheckKey(app)]
	m.handleKeyMsg(testKeyMsg("s"))
	_, sync := m.handleKeyMsg(testKeyMsg("y"))
	m.handleKeyMsg(charKey("esc"))
	putCursorOn(t, m, app)
	m.handleKeyMsg(charKey("space"))
	if m.state.Selections.SelectedApps[charCheckKey(app)] == wasChecked {
		t.Fatalf("space did not change the check of %s during the sync", app)
	}
	m, _ = updated(m, charRunWithTimeout(t, sync))
	return m
}

func TestSync_ThatFailsOtherwiseAfterABusyAppShowsThatFailure(t *testing.T) {
	m, s := syncModel(t, "api")
	s.log.answer(a4SyncRoute("worker"), http.StatusForbidden, a1ArgoError(7, "permission denied"))
	sync := multiAppSync{apps: []string{"argocd/api", "argocd/worker", "team-a/web"}, epoch: m.switchEpoch, server: m.state.Server}

	failed, ok := sync.run().(model.StructuredErrorMsg)

	if !ok || failed.Error.Code != "SYNC_FAILED" || failed.Context["appName"] != "worker" {
		t.Errorf("got %+v, want the SYNC_FAILED of worker", failed)
	}
	if got := len(s.log.Requests()); got != 2 {
		t.Errorf("%d sync requests, want none after the failure of worker", got)
	}
}

func TestSync_OfBusyAppsInAnotherContextChangesNothing(t *testing.T) {
	m, _ := syncModel(t)
	m.state.Selections.SelectedApps = charCheckSet("web")
	busy := []model.AppActionTarget{{AppName: "api"}}

	m, _ = updated(m, model.MultiSyncCompletedMsg{AppCount: 2, BusyApps: busy, SwitchEpoch: m.switchEpoch - 1})

	if m.state.Mode == model.ModeError || !maps.Equal(m.state.Selections.SelectedApps, charCheckSet("web")) {
		t.Errorf("a late answer changed mode to %q and the checks to %v", m.state.Mode, m.state.Selections.SelectedApps)
	}
}

func TestBusyAppsError_CountsBusyAndStartedApps(t *testing.T) {
	api, web := model.AppActionTarget{AppName: "api"}, model.AppActionTarget{AppName: "web", AppNamespace: charStr("team-b")}
	for name, c := range map[string]struct {
		busy                []model.AppActionTarget
		started             int
		wantMessage, advice string
	}{
		"1 busy, 2 started": {[]model.AppActionTarget{web}, 2,
			"team-b/web already has a running operation, so its sync did not start. The syncs of the other 2 apps started.",
			"Wait until the operation ends, then sync again. Or stop it: once its resource tree shows Phase Running, run :terminate on team-b/web."},
		"all busy, sorted by name": {[]model.AppActionTarget{web, api}, 0,
			"These apps already have a running operation, so their sync did not start: api, team-b/web.",
			"Wait until the operations end, then sync again. Or stop them: once their resource trees show Phase Running, run :terminate on the apps that are still checked."},
	} {
		t.Run(name, func(t *testing.T) {
			err := busyAppsError(c.busy, c.started)

			if err.Message != c.wantMessage || err.UserAction != c.advice {
				t.Errorf("got\n%s\n%s\nwant\n%s\n%s", err.Message, err.UserAction, c.wantMessage, c.advice)
			}
		})
	}
}

func putCursorOn(t *testing.T, m *Model, name string) {
	t.Helper()
	for i, item := range m.getVisibleItemsForCurrentView() {
		if app, ok := item.(model.App); ok && app.Name == name {
			m.state.Navigation.SelectedIdx = i
			return
		}
	}
	t.Fatalf("%s is not in the list", name)
}
