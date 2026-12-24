//go:build unix

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const (
	paneLoadUnderTest       = 1
	epochAfterEarlierLogins = 3
)

func openedPane(m *Model) {
	openedTree(m)
	m.treeLoading = false
	m.switchEpoch = epochAfterEarlierLogins
	m.paneLoadSeq = paneLoadUnderTest
	m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "web"}, LoadSeq: paneLoadUnderTest}
}

type appRequests map[string]func(*Model) tea.Cmd

func (requests appRequests) answeredWith(t *testing.T, m *Model, status int) map[string]tea.Msg {
	t.Helper()
	connected := m.state.Server
	defer func() { m.state.Server = connected }()
	m.state.Server = &model.Server{BaseURL: newStatusServer(t, status).URL}
	answers := map[string]tea.Msg{}
	for name, request := range requests {
		answers[name] = request(m)()
	}
	return answers
}

func newRejectingServer(t *testing.T) (url string, requests *atomic.Int32) {
	t.Helper()
	requests = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, requests
}

func paneRequests() appRequests {
	return appRequests{
		"events": func(m *Model) tea.Cmd {
			return m.loadEvents(model.EventsTarget{AppName: "web"}, paneLoadUnderTest)
		},
		"sync status": func(m *Model) tea.Cmd {
			return m.loadSyncStatus(model.SyncStatusTarget{AppName: "web"}, paneLoadUnderTest)
		},
	}
}

func (fake countingArgocd) requireOneRenewal(t *testing.T, before, after *Model) {
	t.Helper()
	if after == before || after.state.Server.Token != renewedToken(t) || after.state.Mode == model.ModeAuthRequired {
		t.Errorf("mode %s with a new model %t, want the apps with the new token", after.state.Mode, after != before)
	}
	if got := fake.argsOfCalls(t); len(got) != 1 {
		t.Errorf("argocd ran %d times, want 1", len(got))
	}
}

func TestA401InThePaneOfAnOpenAppRenewsTheLogin(t *testing.T) {
	for name := range paneRequests() {
		t.Run(name, func(t *testing.T) {
			m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
			fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
			openedPane(m)
			answer := paneRequests().answeredWith(t, m, http.StatusUnauthorized)[name]
			fake.requireOneRenewal(t, m, settleLogin(t, m, answer))
		})
	}
}

func sessionsThatCannotBeRenewed(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"password":         withToken(fakeJWT(t, passwordIssuer, "alice:login")),
		"shipped Dex":      withRefreshToken(fakeJWT(t, dexIssuer, "x")),
		"no refresh token": withToken(fakeJWT(t, oidcIssuer, "x")),
	}
}

func requireNoPaneRequests(t *testing.T, m *Model) {
	t.Helper()
	for name, due := range map[string]tea.Msg{
		"refresh":       model.PaneRefreshDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: paneLoadUnderTest},
		"watch refresh": paneWatchRefreshDueMsg{switchEpoch: m.switchEpoch, loadSeq: paneLoadUnderTest},
		"first fetch":   model.PaneFetchDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: paneLoadUnderTest},
		"age tick":      paneAgeTickMsg{switchEpoch: m.switchEpoch, loadSeq: paneLoadUnderTest},
	} {
		if _, cmd := updated(m, due); cmd != nil {
			t.Errorf("the pane goes on with its %s", name)
		}
	}
}

func TestA401InThePaneWithoutARenewalOpensTheLoginScreenAndStopsThePane(t *testing.T) {
	for session, user := range sessionsThatCannotBeRenewed(t) {
		for request := range paneRequests() {
			t.Run(session+", "+request, func(t *testing.T) {
				m := loginTestModel(t, loginConfigYAML(prodURL, user, user))
				fake := putCountingArgocdOnPath(t, "exit 0")
				openedPane(m)
				m = settleLogin(t, m, paneRequests().answeredWith(t, m, http.StatusUnauthorized)[request])
				if m.state.Mode != model.ModeAuthRequired || m.login.offer == nil {
					t.Errorf("mode %s, offer %+v, want the login screen with an offer", m.state.Mode, m.login.offer)
				}
				if got := fake.argsOfCalls(t); len(got) != 0 {
					t.Errorf("argocd ran with %q before a key press", got)
				}
				requireNoPaneRequests(t, m)
			})
		}
	}
}

func TestOtherErrorsInThePaneStayInThePane(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		m := renewableModel(t, prodURL)
		fake := putCountingArgocdOnPath(t, "exit 0")
		openedPane(m)
		for _, answer := range paneRequests().answeredWith(t, m, status) {
			m = settleLogin(t, m, answer)
		}
		pane := m.state.Events
		if pane == nil || pane.Error == "" || pane.DetailsError == "" || m.state.Mode != model.ModeNormal {
			t.Fatalf("status %d: pane %+v in mode %s, want both errors in the open pane", status, pane, m.state.Mode)
		}
		if _, cmd := updated(m, model.PaneRefreshDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: paneLoadUnderTest}); cmd == nil {
			t.Errorf("status %d: the pane does not ask again", status)
		}
		if got := fake.argsOfCalls(t); len(got) != 0 {
			t.Errorf("status %d: argocd ran with %q", status, got)
		}
	}
}

func everyRequestOfAnOpenApp() appRequests {
	requests := paneRequests()
	requests["resource tree"] = func(m *Model) tea.Cmd { return m.startLoadingResourceTree(model.App{Name: "web"}) }
	requests["app list"] = (*Model).startLoadingApplications
	requests["refresh"] = func(m *Model) tea.Cmd { return m.refreshSingleApplication("web", nil, false) }
	requests["app watch"] = func(m *Model) tea.Cmd {
		return func() tea.Msg { return appWatchErrorMsg(rejectedWithStatus(401), "", m.switchEpoch) }
	}
	return requests
}

func allOf(answers map[string]tea.Msg) []tea.Msg {
	var msgs []tea.Msg
	for _, msg := range answers {
		msgs = append(msgs, msg)
	}
	return msgs
}

func TestManyRequestsWithA401AtOnceRenewTheLoginOnce(t *testing.T) {
	m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	openedPane(m)
	rejected := allOf(everyRequestOfAnOpenApp().answeredWith(t, m, http.StatusUnauthorized))
	fake.requireOneRenewal(t, m, settleLogin(t, m, rejected...))
}

func TestManyRequestsWithA401AtOnceTryAFailingRenewalOnce(t *testing.T) {
	m := renewableModel(t, prodURL)
	fake := putCountingArgocdOnPath(t, "exit 20")
	openedPane(m)
	rejected := allOf(everyRequestOfAnOpenApp().answeredWith(t, m, http.StatusUnauthorized))
	last := settleLogin(t, settleLogin(t, m, rejected...), rejected...)
	if last.state.Mode != model.ModeAuthRequired || len(fake.argsOfCalls(t)) != 1 {
		t.Errorf("mode %s after %d renewals, want the login screen after 1", last.state.Mode, len(fake.argsOfCalls(t)))
	}
}

func TestALate401OfTheOldSessionStartsNothing(t *testing.T) {
	m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	openedPane(m)
	rejected := everyRequestOfAnOpenApp().answeredWith(t, m, http.StatusUnauthorized)
	renewed := settleLogin(t, m, rejected["events"])
	renewed, _ = updated(renewed, model.AppsLoadedMsg{SwitchEpoch: renewed.switchEpoch})
	mode := renewed.state.Mode
	for name, late := range rejected {
		next, cmd := updated(renewed, late)
		if next != renewed || cmd != nil || next.state.Mode != mode || next.login.renewal != renewalAllowed {
			t.Errorf("%s: mode %s, renewal stage %d, want no change", name, next.state.Mode, next.login.renewal)
		}
	}
	if got := fake.argsOfCalls(t); len(got) != 1 {
		t.Errorf("argocd ran %d times, want 1", len(got))
	}
}

func TestThePaneWaitsBehindTheRollbackScreenAndGoesOnAfterIt(t *testing.T) {
	url, requests := newRejectingServer(t)
	m := renewableModel(t, url)
	openedPane(m)
	m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: "1ms"}}
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{AppName: "web", Mode: "list"}
	due := model.PaneRefreshDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: paneLoadUnderTest}
	m, cmd := updated(m, due)
	if next := messagesOf(cmd); requests.Load() != 0 || len(next) != 1 || next[0] != tea.Msg(due) {
		t.Fatalf("%d requests and messages %#v, want only the next refresh", requests.Load(), next)
	}
	m, _ = updated(m, testKeyMsg("esc"))
	_, cmd = updated(m, due)
	if messagesOf(cmd); requests.Load() == 0 {
		t.Error("the pane does not ask again after the rollback screen")
	}
}

func TestAnEndedPagerOrK9sDoesNotDropARunningRenewal(t *testing.T) {
	for name, ended := range map[string]tea.Msg{"pager": pagerDoneMsg{}, "k9s": k9sDoneMsg{}} {
		m := renewableModel(t, prodURL)
		m.login.renewal = renewalRunning
		m.state.Mode = model.ModeLoading
		m, _ = updated(m, ended)
		reload := &model.ContextSwitchResultMsg{Server: &model.Server{BaseURL: prodURL, Token: "renewed"}, ContextName: "prod"}
		if m, _ = updated(m, loginRenewedMsg{reload: reload, switchEpoch: m.switchEpoch}); m.state.Server.Token != "renewed" {
			t.Errorf("%s: the renewed token was dropped", name)
		}
	}
}

func TestAWatchUpdateBehindTheRollbackScreenRefreshesThePaneAfterIt(t *testing.T) {
	url, requests := newRejectingServer(t)
	m := renewableModel(t, url)
	openedPane(m)
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{AppName: "web", Mode: "list"}
	due := paneWatchRefreshDueMsg{switchEpoch: m.switchEpoch, loadSeq: paneLoadUnderTest}
	m, cmd := updated(m, due)
	if next := messagesOf(cmd); requests.Load() != 0 || len(next) != 1 || next[0] != tea.Msg(due) {
		t.Fatalf("%d requests and messages %#v, want only the next try", requests.Load(), next)
	}
	m, _ = updated(m, testKeyMsg("esc"))
	_, cmd = updated(m, due)
	if messagesOf(cmd); requests.Load() == 0 {
		t.Error("the update never reaches the pane")
	}
}

func waysOutOfTheRollbackScreen() map[string]tea.Msg {
	return map[string]tea.Msg{
		"esc":                 testKeyMsg("esc"),
		"a finished rollback": model.RollbackExecutedMsg{AppName: "web", Success: true},
	}
}

func unansweredPaneBehindTheRollbackScreen(t *testing.T, serverURL, refreshInterval string) *Model {
	t.Helper()
	m := renewableModel(t, serverURL)
	openedPane(m)
	m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: refreshInterval}}
	m.state.Events.Loading, m.state.Events.DetailsLoading = true, true
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{AppName: "web", Mode: "list"}
	return m
}

func TestAPaneWithA401BehindTheRollbackScreenAsksAgainAfterIt(t *testing.T) {
	for _, interval := range []string{"50ms", "0"} {
		for exit, leave := range waysOutOfTheRollbackScreen() {
			t.Run(exit+", refresh interval "+interval, func(t *testing.T) {
				url, requests := newRejectingServer(t)
				m := unansweredPaneBehindTheRollbackScreen(t, url, interval)
				m, _ = updated(m, m.loadEvents(m.state.Events.Target, paneLoadUnderTest)())
				m, cmd := updated(m, m.loadSyncStatus(model.SyncStatusTarget{AppName: "web"}, m.state.Events.LoadSeq)())
				sentBefore := requests.Load()
				m, cmd = updated(m, messageOfType[model.PaneFetchDueMsg](t, cmd))
				due := messageOfType[model.PaneFetchDueMsg](t, cmd)
				if sent := requests.Load() - sentBefore; sent != 0 {
					t.Fatalf("the pane sent %d requests behind the rollback screen", sent)
				}
				m, _ = updated(m, leave)
				m, cmd = updated(m, due)
				m, _ = updated(m, messageOfType[model.AuthErrorMsg](t, cmd))
				if m.login.renewal != renewalChecking {
					t.Errorf("renewal stage %d, want a renewal", m.login.renewal)
				}
			})
		}
	}
}

func TestTwo401sBehindTheRollbackScreenLeaveOneTimerOfThePane(t *testing.T) {
	url, _ := newRejectingServer(t)
	m := unansweredPaneBehindTheRollbackScreen(t, url, "0")
	rejected := model.AuthErrorMsg{Error: rejectedWithStatus(401), SwitchEpoch: m.switchEpoch}
	m, first := updated(m, rejected)
	m, second := updated(m, rejected)
	if _, cmd := updated(m, messageOfType[model.PaneFetchDueMsg](t, first)); cmd != nil {
		t.Error("the first timer goes on")
	}
	if _, cmd := updated(m, messageOfType[model.PaneFetchDueMsg](t, second)); cmd == nil {
		t.Error("the second timer ended")
	}
}

func TestTheLoginScreenStaysWhenK9sEnds(t *testing.T) {
	for name, ended := range map[string]k9sDoneMsg{"without an error": {}, "with an error": {Err: errors.New("exit status 1")}} {
		logs := captureDebugLogs(t)
		m := loginTestModel(t, passwordConfig(t))
		m.state.Mode = model.ModeAuthRequired
		if m, _ = updated(m, ended); m.state.Mode != model.ModeAuthRequired {
			t.Errorf("%s: mode %s, want the login screen", name, m.state.Mode)
		}
		if reported := strings.Contains(logs.String(), "k9s ended with an error"); reported != (ended.Err != nil) {
			t.Errorf("%s: the status reports an error: %t", name, reported)
		}
	}
}
