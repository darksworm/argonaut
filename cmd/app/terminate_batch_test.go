package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func terminateTestApp(name, namespace, phase string) model.App {
	app := model.App{Name: name, Sync: "OutOfSync", Health: "Healthy", AppNamespace: charStr(namespace)}
	if phase != "" {
		app.SyncOp = &model.SyncOpSummary{Phase: phase}
	}
	return app
}

func checkApps(m *Model, names ...string) {
	for _, app := range m.state.Apps {
		if slices.Contains(names, app.Name) {
			m.toggleSelectionOfApp(app.CheckKey())
		}
	}
}

func modelWithFiveCheckedAppsAndThreeRunningSyncs() *Model {
	m := buildDeleteTestModel(80, 24)
	m.state.Apps = []model.App{
		terminateTestApp("api", "argocd", "Running"),
		terminateTestApp("billing", "team-a", "Running"),
		terminateTestApp("cart", "argocd", "Succeeded"),
		terminateTestApp("docs", "argocd", ""),
		terminateTestApp("web", "team-b", "Running"),
		terminateTestApp("zebra", "argocd", "Running"),
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	checkApps(m, "api", "billing", "cart", "docs", "web")
	m.state.Navigation.SelectedIdx = 5
	return m
}

func targetNames(targets []model.AppActionTarget) string {
	names := make([]string, len(targets))
	for i, target := range targets {
		names[i] = appNamespaceOrEmpty(target.AppNamespace) + "/" + target.AppName
	}
	return strings.Join(names, " ")
}

func TestTerminate_CheckedAppsOpenOneDialogForTheRunningOnes(t *testing.T) {
	for name, open := range map[string]func(m *Model){
		"t key": func(m *Model) { m.handleKeyMsg(testKeyMsg("t")) },
		":terminate": func(m *Model) {
			m.state.Mode = model.ModeCommand
			m.inputComponents.SetCommandValue("terminate")
			m.handleEnhancedCommandModeKeys(testKeyMsg("enter"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := modelWithFiveCheckedAppsAndThreeRunningSyncs()

			open(m)

			st := m.state.Modals.Terminate
			if m.state.Mode != model.ModeConfirmTerminate || st == nil {
				t.Fatalf("got mode %q and state %+v, want the terminate dialog", m.state.Mode, st)
			}
			if got, want := targetNames(st.Targets), "argocd/api team-a/billing team-b/web"; got != want {
				t.Errorf("targets %q, want %q", got, want)
			}
			if st.CheckedCount != 5 {
				t.Errorf("checked count %d, want 5", st.CheckedCount)
			}
		})
	}
}

func modelWithApps(apps ...model.App) *Model {
	m := buildDeleteTestModel(80, 24)
	m.state.Apps = apps
	return m
}

func expectTerminateRefused(t *testing.T, m *Model, notice string) {
	t.Helper()

	m.handleTerminateOperation()

	if m.state.Mode != model.ModeNormal || m.state.Modals.Terminate != nil {
		t.Errorf("got mode %q and state %+v, want no dialog", m.state.Mode, m.state.Modals.Terminate)
	}
	expectFooterNotice(t, m, notice)
}

func TestTerminate_CheckedAppsWithoutARunningSyncShowANotice(t *testing.T) {
	m := modelWithApps(terminateTestApp("cart", "argocd", "Succeeded"), terminateTestApp("zebra", "argocd", "Running"))
	checkApps(m, "cart")
	expectTerminateRefused(t, m, "No running sync in the checked apps")
}

func TestTerminate_SameNameAppsStopOnlyWhereTheyAreChecked(t *testing.T) {
	teamA, teamB := terminateTestApp("web", "team-a", "Running"), terminateTestApp("web", "team-b", "Running")
	for _, c := range []struct {
		name    string
		checked []model.App
		want    string
	}{
		{"team-a", []model.App{teamA}, "?appNamespace=team-a\n"},
		{"team-b", []model.App{teamB}, "?appNamespace=team-b\n"},
		{"both", []model.App{teamA, teamB}, "?appNamespace=team-a\n" + terminateRoute("web") + "?appNamespace=team-b\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := modelWithApps(teamA, teamB)
			log := serveTerminations(t, m)
			for _, app := range c.checked {
				m.toggleSelectionOfApp(app.CheckKey())
			}
			m.handleTerminateOperation()

			confirmAndApply(t, m, "y")

			if got, want := log.String(), terminateRoute("web")+c.want; got != want {
				t.Errorf("requests:\n%swant:\n%s", got, want)
			}
			expectChecks(t, m, "")
		})
	}
}

func TestTerminate_CheckedAppUsesTheNewerPhaseOfTheOpenPane(t *testing.T) {
	m := buildDeleteTestModel(80, 24)
	m.state.Apps = []model.App{
		terminateTestApp("cart", "argocd", "Succeeded"),
		terminateTestApp("docs", "argocd", "Succeeded"),
	}
	checkApps(m, "cart", "docs")
	m.state.Events = h1Pane("cart", "argocd", "Running")

	m.handleTerminateOperation()

	st := m.state.Modals.Terminate
	if st == nil {
		t.Fatal("got no dialog, want one for the app the pane shows as Running")
	}
	if got, want := targetNames(st.Targets), "argocd/cart"; got != want {
		t.Errorf("targets %q, want %q", got, want)
	}
}

func terminateDialogText(m *Model) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(stripANSI(m.renderTerminateConfirmModal()), "│", " ")), " ")
}

func TestTerminateModal_TitleSaysHowManySyncsStop(t *testing.T) {
	for _, c := range []struct {
		targets, checked int
		want             string
	}{
		{1, 0, "Terminate the running sync of app-0?"},
		{1, 5, "Terminate the running sync of app-0?"},
		{3, 3, "Terminate the running syncs of 3 applications?"},
		{3, 5, "Terminate the running syncs of 3 of 5 applications?"},
	} {
		m := buildBaseModel(100, 30)
		st := &model.TerminateState{CheckedCount: c.checked}
		for i := range c.targets {
			st.Targets = append(st.Targets, model.AppActionTarget{AppName: fmt.Sprintf("app-%d", i)})
		}
		m.state.Modals.Terminate = st

		if got := terminateDialogText(m); !strings.Contains(got, c.want) {
			t.Errorf("%d targets of %d checked: got %q, want %q", c.targets, c.checked, got, c.want)
		}
	}
}

const noOperationInProgress = `{"error":"Unable to terminate operation. No operation is in progress"}`

func terminateRoute(app string) string {
	return "DELETE /api/v1/applications/" + app + "/operation"
}

func serveTerminations(t *testing.T, m *Model) *charAPILog {
	t.Helper()
	srv, log := charAPI(t)
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "token"}
	for _, app := range m.state.Apps {
		log.answer(terminateRoute(app.Name), http.StatusOK, "{}")
	}
	return log
}

func confirmTerminate(t *testing.T, m *Model, key string) model.TerminateCompletedMsg {
	t.Helper()
	_, cmd := m.handleKeyMsg(testKeyMsg(key))
	if cmd == nil {
		t.Fatalf("%s sent nothing", key)
	}
	msg, ok := charRunWithTimeout(t, cmd).(model.TerminateCompletedMsg)
	if !ok {
		t.Fatalf("got %T, want model.TerminateCompletedMsg", msg)
	}
	return msg
}

func TestTerminate_FinishedSyncIsNotAFailure(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	log.answer(terminateRoute("billing"), http.StatusBadRequest, noOperationInProgress)
	m.handleTerminateOperation()

	msg := confirmTerminate(t, m, "y")

	if len(msg.Failed) != 0 || msg.AlreadyFinished != 1 {
		t.Errorf("got failures %+v and %d already finished, want none and 1", msg.Failed, msg.AlreadyFinished)
	}
}

func TestTerminate_SendsEachAppItsOwnNamespace(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	m.handleTerminateOperation()

	confirmTerminate(t, m, "y")

	want := terminateRoute("api") + "?appNamespace=argocd\n" +
		terminateRoute("billing") + "?appNamespace=team-a\n" +
		terminateRoute("web") + "?appNamespace=team-b\n"
	if got := log.String(); got != want {
		t.Errorf("requests:\n%swant:\n%s", got, want)
	}
}

func TestTerminate_OneFailureDoesNotStopTheRest(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	log.answer(terminateRoute("api"), http.StatusForbidden, `{"error":"permission denied"}`)
	m.handleTerminateOperation()

	msg := confirmTerminate(t, m, "y")

	if got := len(log.Requests()); got != 3 {
		t.Errorf("sent %d requests, want 3:\n%s", got, log)
	}
	if len(msg.Failed) != 1 || msg.Failed[0].Target.AppName != "api" {
		t.Errorf("failures %+v, want only api", msg.Failed)
	}
}

func confirmAndApply(t *testing.T, m *Model, key string) {
	t.Helper()
	m.Update(confirmTerminate(t, m, key))
}

func checkedNames(m *Model) string {
	var names []string
	for _, app := range m.state.Apps {
		if model.HasInStringSet(m.state.Selections.SelectedApps, app.CheckKey()) {
			names = append(names, app.Name)
		}
	}
	return strings.Join(names, " ")
}

const fiveCheckedNames = "api billing cart docs web"

func expectChecks(t *testing.T, m *Model, want string) {
	t.Helper()
	if got := checkedNames(m); got != want {
		t.Errorf("checked apps %q, want %q", got, want)
	}
}

func expectFooterNotice(t *testing.T, m *Model, want string) {
	t.Helper()
	if got := m.state.UI.FooterNotice; got != want {
		t.Errorf("footer notice %q, want %q", got, want)
	}
}

func modelWithOneRefusedTermination(t *testing.T) (*Model, *charAPILog) {
	t.Helper()
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	log.answer(terminateRoute("billing"), http.StatusForbidden, `{"error":"permission denied"}`)
	m.handleTerminateOperation()
	return m, log
}

func TestTerminate_SuccessClosesTheDialogAndClearsTheChecks(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	serveTerminations(t, m)
	m.handleTerminateOperation()

	confirmAndApply(t, m, "enter")

	if m.state.Mode != model.ModeNormal || m.state.Modals.Terminate != nil {
		t.Errorf("got mode %q and state %+v, want the dialog closed", m.state.Mode, m.state.Modals.Terminate)
	}
	expectChecks(t, m, "")
	expectFooterNotice(t, m, "Terminating 3 syncs")
}

func TestTerminate_PartialFailureNamesTheFailedAppAndKeepsTheChecks(t *testing.T) {
	m, _ := modelWithOneRefusedTermination(t)

	confirmAndApply(t, m, "y")

	st := m.state.Modals.Terminate
	if m.state.Mode != model.ModeConfirmTerminate || st == nil || st.Loading {
		t.Fatalf("got mode %q and state %+v, want the dialog open for a retry", m.state.Mode, st)
	}
	if want := "Failed to terminate 1/3 applications: billing: permission denied"; st.Error != want {
		t.Errorf("error %q, want %q", st.Error, want)
	}
	if got, want := terminateDialogText(m), "Terminate the running sync of billing?"; !strings.Contains(got, want) {
		t.Errorf("dialog %q, want the title %q", got, want)
	}
	expectChecks(t, m, fiveCheckedNames)
	expectFooterNotice(t, m, "")
}

func TestTerminate_RetrySendsOnlyTheFailedApps(t *testing.T) {
	m, log := modelWithOneRefusedTermination(t)
	confirmAndApply(t, m, "y")
	sentBefore := len(log.Requests())

	confirmAndApply(t, m, "enter")

	retried := log.Requests()[sentBefore:]
	if len(retried) != 1 || retried[0].Path != "/api/v1/applications/billing/operation" || retried[0].Query != "appNamespace=team-a" {
		t.Errorf("retry sent %+v, want one DELETE for team-a/billing", retried)
	}
	if got, want := m.state.Modals.Terminate.Error, "permission denied"; got != want {
		t.Errorf("error after the retry %q, want %q", got, want)
	}
}

func TestTerminate_ClearsTheChecksAfterARetrySucceeds(t *testing.T) {
	m, log := modelWithOneRefusedTermination(t)
	confirmAndApply(t, m, "y")
	log.answer(terminateRoute("billing"), http.StatusOK, "{}")

	confirmAndApply(t, m, "enter")

	if m.state.Modals.Terminate != nil {
		t.Errorf("got state %+v, want the dialog closed", m.state.Modals.Terminate)
	}
	expectChecks(t, m, "")
	expectFooterNotice(t, m, "Terminating operation for billing")
}

func TestTerminate_RetryTitleCountsOnlyTheFailedApps(t *testing.T) {
	m, log := modelWithOneRefusedTermination(t)
	log.answer(terminateRoute("web"), http.StatusForbidden, `{"error":"permission denied"}`)

	confirmAndApply(t, m, "y")

	if got, want := terminateDialogText(m), "Terminate the running syncs of 2 applications?"; !strings.Contains(got, want) {
		t.Errorf("dialog %q, want the title %q", got, want)
	}
}

func TestTerminate_TreeAppLeavesTheChecksOfTheAppsViewAlone(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	log.answer(terminateRoute("zebra"), http.StatusForbidden, `{"error":"permission denied"}`)
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "zebra", AppNamespace: charStr("argocd")}
	m.handleTerminateOperation()
	confirmAndApply(t, m, "y")
	log.answer(terminateRoute("zebra"), http.StatusOK, "{}")

	confirmAndApply(t, m, "enter")

	if m.state.Modals.Terminate != nil {
		t.Errorf("got state %+v, want the dialog closed", m.state.Modals.Terminate)
	}
	expectChecks(t, m, fiveCheckedNames)
}

func TestTerminate_ResultFromAPreviousContextKeepsTheChecks(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	serveTerminations(t, m)
	m.handleTerminateOperation()
	msg := confirmTerminate(t, m, "y")
	m.switchEpoch++

	m.Update(msg)

	if m.state.Modals.Terminate == nil {
		t.Error("the result of the previous context closed the dialog")
	}
	expectChecks(t, m, fiveCheckedNames)
	expectFooterNotice(t, m, "")
}

func TestTerminate_ResultAfterEscKeepsTheChecksAndShowsInTheFooter(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		want   string
	}{
		"success": {http.StatusOK, "Terminating 3 syncs"},
		"failure": {http.StatusForbidden, "Failed to terminate 1/3 applications: billing: permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			m, log := modelWithOneRefusedTermination(t)
			log.answer(terminateRoute("billing"), c.status, `{"error":"permission denied"}`)
			msg := confirmTerminate(t, m, "y")
			m.handleKeyMsg(testKeyMsg("esc"))

			m.Update(msg)

			if m.state.Mode != model.ModeNormal || m.state.Modals.Terminate != nil {
				t.Errorf("got mode %q and state %+v, want the dialog to stay closed", m.state.Mode, m.state.Modals.Terminate)
			}
			expectChecks(t, m, fiveCheckedNames)
			expectFooterNotice(t, m, c.want)
		})
	}
}

func TestTerminate_ResultAfterEscLeavesANewerDialogAlone(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	serveTerminations(t, m)
	m.handleTerminateOperation()
	msg := confirmTerminate(t, m, "y")
	m.handleKeyMsg(testKeyMsg("esc"))
	m.handleTerminateOperation()

	m.Update(msg)

	if m.state.Mode != model.ModeConfirmTerminate || m.state.Modals.Terminate == nil {
		t.Errorf("got mode %q and state %+v, want the newer dialog open", m.state.Mode, m.state.Modals.Terminate)
	}
	expectChecks(t, m, fiveCheckedNames)
}

func TestTerminate_OneAppWhoseSyncFinishedClosesTheDialogWithANotice(t *testing.T) {
	m := buildTerminateTestModel("Running")
	log := serveTerminations(t, m)
	log.answer(terminateRoute("test-app"), http.StatusBadRequest, noOperationInProgress)
	m.handleTerminateOperation()

	confirmAndApply(t, m, "y")

	if m.state.Mode != model.ModeNormal || m.state.Modals.Terminate != nil {
		t.Errorf("got mode %q and state %+v, want the dialog closed", m.state.Mode, m.state.Modals.Terminate)
	}
	expectFooterNotice(t, m, "test-app has no running sync any more")
}

func terminateTargets(count int) []model.AppActionTarget {
	targets := make([]model.AppActionTarget, count)
	for i := range targets {
		targets[i].AppName = fmt.Sprintf("app-%d", i)
	}
	return targets
}

func terminateFailures(count int) []model.TerminateFailure {
	var failures []model.TerminateFailure
	for _, target := range terminateTargets(count) {
		failures = append(failures, model.TerminateFailure{Target: target, Reason: "denied"})
	}
	return failures
}

func TestTerminate_ManyFailuresNameThreeAndCountTheRest(t *testing.T) {
	msg := model.TerminateCompletedMsg{Targets: terminateTargets(6), Failed: terminateFailures(5)}

	want := "Failed to terminate 5/6 applications: app-0: denied; app-1: denied; app-2: denied; and 2 more"
	if got := terminateStatus(msg); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTerminate_StatusCountsTerminatedAndFinishedSyncs(t *testing.T) {
	for _, c := range []struct {
		targets, finished int
		want              string
	}{
		{1, 0, "Terminating operation for app-0"},
		{1, 1, "app-0 has no running sync any more"},
		{3, 0, "Terminating 3 syncs"},
		{3, 1, "Terminating 2 syncs, 1 had already finished"},
		{3, 2, "Terminating 1 sync, 2 had already finished"},
		{3, 3, "All 3 syncs had already finished"},
	} {
		msg := model.TerminateCompletedMsg{Targets: terminateTargets(c.targets), AlreadyFinished: c.finished}
		if got := terminateStatus(msg); got != c.want {
			t.Errorf("%d targets, %d finished: got %q, want %q", c.targets, c.finished, got, c.want)
		}
	}
}

func TestTerminate_AppUnderTheCursorKeepsTheFullErrorText(t *testing.T) {
	m := buildTerminateTestModel("Running")
	log := serveTerminations(t, m)
	log.answer(terminateRoute("test-app"), http.StatusForbidden, `{"error":"permission denied"}`)
	m.handleTerminateOperation()

	confirmAndApply(t, m, "y")

	want := `failed to terminate operation for test-app: [permission:FORBIDDEN] permission denied: {"error":"permission denied"}`
	if got := m.state.Modals.Terminate.Error; got != want {
		t.Errorf("error %q, want %q", got, want)
	}
	expectFooterNotice(t, m, "")
}

func requestDismissedThenConfirmedAgain(t *testing.T, m *Model, answerSecond func()) (first, second model.TerminateCompletedMsg) {
	t.Helper()
	m.handleTerminateOperation()
	first = confirmTerminate(t, m, "y")
	m.handleKeyMsg(testKeyMsg("esc"))
	answerSecond()
	m.handleTerminateOperation()
	return first, confirmTerminate(t, m, "y")
}

func expectTerminateInFlight(t *testing.T, m *Model) {
	t.Helper()
	if st := m.state.Modals.Terminate; st == nil || !st.Loading || st.Error != "" {
		t.Fatalf("got state %+v, want the newer request still in flight", st)
	}
}

func TestTerminate_FailureOfADismissedRequestLeavesTheNewerOneInFlight(t *testing.T) {
	m := buildTerminateTestModel("Running")
	log := serveTerminations(t, m)
	log.answer(terminateRoute("test-app"), http.StatusForbidden, `{"error":"permission denied"}`)
	first, second := requestDismissedThenConfirmedAgain(t, m, func() {
		log.answer(terminateRoute("test-app"), http.StatusOK, "{}")
	})

	m.Update(first)
	expectTerminateInFlight(t, m)
	m.Update(second)

	if m.state.Mode != model.ModeNormal || m.state.Modals.Terminate != nil {
		t.Errorf("got mode %q and state %+v, want the newer success to close the dialog", m.state.Mode, m.state.Modals.Terminate)
	}
}

func TestTerminate_SuccessOfADismissedRequestLeavesTheRetryOfTheNewerOne(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	first, second := requestDismissedThenConfirmedAgain(t, m, func() {
		log.answer(terminateRoute("billing"), http.StatusForbidden, `{"error":"permission denied"}`)
	})

	m.Update(first)
	expectTerminateInFlight(t, m)
	expectChecks(t, m, fiveCheckedNames)
	m.Update(second)

	st := m.state.Modals.Terminate
	if st == nil || st.Loading || targetNames(st.Targets) != "team-a/billing" {
		t.Errorf("got state %+v, want a retry for team-a/billing", st)
	}
	expectChecks(t, m, fiveCheckedNames)
}

func TestTerminate_LateSuccessOfADismissedRequestKeepsTheRetryOpen(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	log := serveTerminations(t, m)
	first, second := requestDismissedThenConfirmedAgain(t, m, func() {
		log.answer(terminateRoute("billing"), http.StatusForbidden, `{"error":"permission denied"}`)
	})

	m.Update(second)
	m.Update(first)

	if st := m.state.Modals.Terminate; st == nil || targetNames(st.Targets) != "team-a/billing" {
		t.Errorf("got state %+v, want the retry for team-a/billing still open", st)
	}
	expectChecks(t, m, fiveCheckedNames)
}

func TestTerminate_ResultForTheSameNameInAnotherNamespaceLeavesTheDialogAlone(t *testing.T) {
	m := buildDeleteTestModel(80, 24)
	m.openTerminateConfirm([]model.AppActionTarget{{AppName: "web", AppNamespace: charStr("team-b")}}, 0)
	m.state.Modals.Terminate.Loading = true

	m.Update(model.TerminateCompletedMsg{Targets: []model.AppActionTarget{{AppName: "web", AppNamespace: charStr("team-a")}}})

	expectTerminateInFlight(t, m)
}

func TestTerminate_PaneOfTheSameNameInAnotherNamespaceSuppliesNoPhase(t *testing.T) {
	m := modelWithApps(terminateTestApp("web", "team-b", "Succeeded"))
	checkApps(m, "web")
	m.state.Events = h1Pane("web", "team-a", "Running")

	expectTerminateRefused(t, m, "No running sync in the checked apps")
}

func TestTerminate_WithoutAServerEveryCheckedAppFailsWithThatReason(t *testing.T) {
	m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
	m.state.Server = nil
	m.handleTerminateOperation()

	msg := confirmTerminate(t, m, "y")

	if len(msg.Failed) != 3 || msg.Failed[0].Reason != "No server configured" {
		t.Errorf("failures %+v, want 3 with the reason No server configured", msg.Failed)
	}
}

func TestTerminate_CheckOfADeletedAppLeavesTheAppUnderTheCursorAsTheTarget(t *testing.T) {
	m := modelWithApps(terminateTestApp("api", "argocd", "Running"))
	m.toggleSelectionOfApp(terminateTestApp("docs", "argocd", "").CheckKey())

	m.handleTerminateOperation()

	st := m.state.Modals.Terminate
	if st == nil || targetNames(st.Targets) != "argocd/api" {
		t.Errorf("got state %+v, want the dialog for argocd/api", st)
	}
}
