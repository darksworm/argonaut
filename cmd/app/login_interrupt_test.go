//go:build unix

package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

func loadedRollbackScreen(m *Model) {
	appName := "web"
	m.state.Mode = model.ModeRollback
	m.state.Modals.RollbackAppName = &appName
	m.state.Rollback = &model.RollbackState{AppName: appName, Rows: rollbackHistoryRows(2), Mode: "list"}
}

func sentRollback(t *testing.T, m *Model) tea.Cmd {
	t.Helper()
	loadedRollbackScreen(m)
	m.state.Rollback.Mode = "confirm"
	_, send := updated(m, testKeyMsg("y"))
	if send == nil || !m.state.Rollback.Loading {
		t.Fatal("the rollback is not being sent")
	}
	return send
}

func afterEsc(m *Model) *Model {
	m.state.Navigation.LastEscPressed = 0
	m, _ = updated(m, testKeyMsg("esc"))
	return m
}

func afterLeavingTheRollbackScreen(m *Model) *Model {
	for m.state.Mode == model.ModeRollback {
		m = afterEsc(m)
	}
	return m
}

func requireRollbackStillLocked(t *testing.T, m *Model) {
	t.Helper()
	rb := m.state.Rollback
	if rb == nil || !rb.Loading || rb.Error != "" || m.state.Mode != model.ModeRollback {
		t.Fatalf("rollback %+v in mode %s, want it still being sent without an error", rb, m.state.Mode)
	}
	m.state.Rollback.ConfirmSelected = 0
	for _, key := range []string{"y", "enter"} {
		if _, again := updated(m, testKeyMsg(key)); again != nil {
			t.Errorf("%s sends the rollback a second time", key)
		}
	}
}

func late401OfTheAppWatch(t *testing.T, m *Model) tea.Msg {
	t.Helper()
	connected := m.state.Server
	defer func() { m.state.Server = connected }()
	url, _ := newRejectingServer(t)
	m.state.Server = &model.Server{BaseURL: url}
	_, consume := updated(m, m.startWatchingApplications()())
	_, forward := updated(m, messageOfType[model.AppsBatchUpdateMsg](t, consume))
	return messageOfType[model.AuthErrorMsg](t, forward)
}

func TestALate401OfThePaneLeavesARollbackThatIsBeingSentLocked(t *testing.T) {
	for name := range paneRequests() {
		t.Run(name, func(t *testing.T) {
			m := renewableModel(t, prodURL)
			openedPane(m)
			late := paneRequests().answeredWith(t, m, http.StatusUnauthorized)[name]
			sentRollback(t, m)
			m, _ = updated(m, late)
			requireRollbackStillLocked(t, m)
		})
	}
}

func TestALate401OfTheAppWatchLeavesARollbackThatIsBeingSentLocked(t *testing.T) {
	m := renewableModel(t, prodURL)
	late := late401OfTheAppWatch(t, m)
	sentRollback(t, m)
	for range 2 {
		m, _ = updated(m, late)
		requireRollbackStillLocked(t, m)
	}
}

func TestALate401OfAnEarlierRollbackScreenLeavesARollbackThatIsBeingSentLocked(t *testing.T) {
	url, _ := newRejectingServer(t)
	m := renewableModel(t, url)
	_, loadHistory := m.openRollback("web", nil)
	m = afterEsc(m)
	sentRollback(t, m)
	m, _ = updated(m, loadHistory())
	requireRollbackStillLocked(t, m)
}

func TestA401OfTheRollbackItselfIsShownThere(t *testing.T) {
	for name, request := range map[string]func(*testing.T, *Model) tea.Cmd{
		"history": func(_ *testing.T, m *Model) tea.Cmd {
			_, loadHistory := m.openRollback("web", nil)
			return loadHistory
		},
		"rollback": sentRollback,
	} {
		t.Run(name, func(t *testing.T) {
			url, requests := newRejectingServer(t)
			m := renewableModel(t, url)
			openedPane(m)
			m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: "0"}}
			m, retry := updated(m, request(t, m)())
			rb := m.state.Rollback
			if rb == nil || rb.Loading || rb.Error == "" || m.state.Mode != model.ModeRollback || m.login.renewal != renewalAllowed {
				t.Fatalf("rollback %+v in mode %s, renewal stage %d, want the error on the screen", rb, m.state.Mode, m.login.renewal)
			}
			m = afterLeavingTheRollbackScreen(m)
			sentBefore := requests.Load()
			m, answers := updated(m, messageOfType[model.PaneFetchDueMsg](t, retry))
			m, _ = updated(m, messageOfType[model.AuthErrorMsg](t, answers))
			if requests.Load() == sentBefore || m.login.renewal != renewalChecking {
				t.Errorf("renewal stage %d, want the pane to ask again and a renewal", m.login.renewal)
			}
		})
	}
}

func keyPresses(keys ...string) []tea.Msg {
	var msgs []tea.Msg
	for _, key := range keys {
		msgs = append(msgs, testKeyMsg(key))
	}
	return msgs
}

func waysOutOfASentRollback(epoch int) map[string][]tea.Msg {
	return map[string][]tea.Msg{
		"esc":                 keyPresses("esc"),
		"a finished rollback": {model.RollbackExecutedMsg{AppName: "web", Success: true}},
		"a failed rollback": append([]tea.Msg{
			model.ApiErrorMsg{Message: "boom", SwitchEpoch: epoch}, model.SetModeMsg{Mode: model.ModeError},
		}, keyPresses("esc")...),
	}
}

func TestALate401BehindTheRollbackScreenRenewsTheLoginAfterIt(t *testing.T) {
	for exit := range waysOutOfASentRollback(0) {
		for view, open := range map[string]func(*Model){"open app": openedPane, "app list": func(*Model) {}} {
			t.Run(exit+", "+view, func(t *testing.T) {
				m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
				m.setApps([]model.App{{Name: "web"}})
				m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: "0"}}
				fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
				open(m)
				late := late401OfTheAppWatch(t, m)
				sentRollback(t, m)
				m, _ = updated(m, late)
				steps := waysOutOfASentRollback(m.switchEpoch)[exit]
				leave := steps[len(steps)-1]
				for _, step := range steps[:len(steps)-1] {
					m = settleLogin(t, m, step)
				}
				if got := fake.argsOfCalls(t); len(got) != 0 {
					t.Fatalf("argocd ran with %q before the rollback was left", got)
				}
				fake.requireOneRenewal(t, m, settleLogin(t, m, leave))
			})
		}
	}
}

func paneTimers(m *Model) map[string]tea.Msg {
	return map[string]tea.Msg{
		"refresh":       model.PaneRefreshDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: paneLoadUnderTest},
		"watch refresh": paneWatchRefreshDueMsg{switchEpoch: m.switchEpoch, loadSeq: paneLoadUnderTest},
		"first fetch":   model.PaneFetchDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: paneLoadUnderTest},
	}
}

func openPaneThatRefreshesFast(m *Model) {
	openedPane(m)
	m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: "1ms"}}
}

func TestTheCommandBarOverTheRollbackScreenHoldsThePaneBack(t *testing.T) {
	for name := range paneTimers(&Model{}) {
		t.Run(name, func(t *testing.T) {
			url, requests := newRejectingServer(t)
			m := renewableModel(t, url)
			openPaneThatRefreshesFast(m)
			m.state.Events.Loading = name == "first fetch"
			loadedRollbackScreen(m)
			m, _ = updated(m, testKeyMsg(":"))
			due := paneTimers(m)[name]
			m, cmd := updated(m, due)
			if next := messagesOf(cmd); m.state.Mode != model.ModeCommand || requests.Load() != 0 || len(next) != 1 || next[0] != due {
				t.Fatalf("mode %s, %d requests and messages %#v, want only the next try", m.state.Mode, requests.Load(), next)
			}
			m = afterLeavingTheRollbackScreen(afterEsc(m))
			_, cmd = updated(m, due)
			if messagesOf(cmd); requests.Load() == 0 {
				t.Error("the pane does not go on after the rollback screen")
			}
		})
	}
}

func TestALate401UnderTheCommandBarKeepsTheRollbackList(t *testing.T) {
	m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	openedPane(m)
	late := paneRequests().answeredWith(t, m, http.StatusUnauthorized)["events"]
	loadedRollbackScreen(m)
	m, _ = updated(m, testKeyMsg(":"))
	m = settleLogin(t, m, late)
	m = afterEsc(m)
	m.state.Navigation.LastEscPressed = 0
	if rb := m.state.Rollback; m.state.Mode != model.ModeRollback || rb == nil || len(rb.Rows) != 2 || rb.Error != "" {
		t.Fatalf("rollback %+v in mode %s, want the list as it was", rb, m.state.Mode)
	}
	fake.requireOneRenewal(t, m, settleLogin(t, m, testKeyMsg("esc")))
}

func TestThePaneGoesOnAfterADiffOpenedFromTheRollbackScreen(t *testing.T) {
	url, requests := newRejectingServer(t)
	m := renewableModel(t, url)
	openPaneThatRefreshesFast(m)
	loadedRollbackScreen(m)
	m, _ = updated(m, pagerDoneMsg{})
	_, cmd := updated(m, paneTimers(m)["refresh"])
	if messagesOf(cmd); requests.Load() == 0 {
		t.Errorf("the pane waits in mode %s, where no rollback screen is open", m.state.Mode)
	}
}

func newRecordingServer(t *testing.T) (url string, askedPaths func() []string) {
	t.Helper()
	paths := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		var asked []string
		for len(paths) > 0 {
			asked = append(asked, <-paths)
		}
		slices.Sort(asked)
		return asked
	}
}

func TestA401BehindTheRollbackScreenLoadsALoadedPaneAgainWithAllItsTimers(t *testing.T) {
	url, askedPaths := newRecordingServer(t)
	const eventsPath, detailsPath = "/api/v1/applications/web/events", "/api/v1/applications/web"
	for notice, want := range map[string][]string{"": {detailsPath, eventsPath}, "No events: gone": {detailsPath}} {
		m := renewableModel(t, url)
		openPaneThatRefreshesFast(m)
		m.state.Events.Notice = notice
		loadedRollbackScreen(m)
		m, cmd := updated(m, model.AuthErrorMsg{Error: rejectedWithStatus(401), SwitchEpoch: m.switchEpoch})
		loadSeq := m.state.Events.LoadSeq
		wantTimers := []tea.Msg{
			model.PaneFetchDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: loadSeq},
			model.PaneRefreshDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: loadSeq},
			paneAgeTickMsg{switchEpoch: m.switchEpoch, loadSeq: loadSeq},
		}
		if timers := messagesOf(cmd); loadSeq == paneLoadUnderTest || !slices.Equal(timers, wantTimers) {
			t.Errorf("notice %q: load %d and messages %#v, want a new load with %#v", notice, loadSeq, timers, wantTimers)
		}
		m = afterEsc(m)
		_, cmd = updated(m, model.PaneFetchDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: loadSeq})
		messagesOf(cmd)
		if got := askedPaths(); !slices.Equal(got, want) {
			t.Errorf("notice %q: the pane asked for %q, want %q", notice, got, want)
		}
	}
}

func TestA401WhileTypingWaitsForTheEndOfTheInput(t *testing.T) {
	typedCommand := func(m *Model) string { return m.inputComponents.GetCommandValue() }
	typedSearch := func(m *Model) string { return m.inputComponents.GetSearchValue() }
	for _, input := range []struct {
		open, end string
		typed     func(*Model) string
	}{{":", "esc", typedCommand}, {":", "enter", typedCommand}, {"/", "esc", typedSearch}, {"/", "enter", typedSearch}} {
		t.Run(input.open+" "+input.end, func(t *testing.T) {
			m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
			fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
			late := everyRequestOfAnOpenApp().answeredWith(t, m, http.StatusUnauthorized)["app watch"]
			for _, step := range append(keyPresses(input.open, "a", "l"), late, late, testKeyMsg("l")) {
				m = settleLogin(t, m, step)
			}
			if input.typed(m) != "all" || len(fake.argsOfCalls(t)) != 0 {
				t.Fatalf("typed %q in mode %s, want all and no renewal", input.typed(m), m.state.Mode)
			}
			fake.requireOneRenewal(t, m, settleLogin(t, m, testKeyMsg(input.end)))
		})
	}
}

func TestA401BehindADialogWaitsForItsAnswer(t *testing.T) {
	for _, dialog := range []model.Mode{
		model.ModeConfirmSync, model.ModeConfirmSyncPolicy, model.ModeConfirmTerminate, model.ModeConfirmAppDelete,
		model.ModeConfirmResourceDelete, model.ModeConfirmResourceSync, model.ModeConfirmPrune, model.ModeResourceAction,
	} {
		t.Run(string(dialog), func(t *testing.T) {
			m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
			fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
			openedPane(m)
			late := paneRequests().answeredWith(t, m, http.StatusUnauthorized)["events"]
			m.state.Mode = dialog
			m.state.Modals.ResourceAction = &model.ResourceActionState{}
			m = settleLogin(t, m, late)
			if m.state.Mode != dialog || len(fake.argsOfCalls(t)) != 0 {
				t.Fatalf("mode %s, want the dialog and no renewal", m.state.Mode)
			}
			fake.requireOneRenewal(t, m, settleLogin(t, m, testKeyMsg("esc")))
		})
	}
}

func TestThePaneAsksNoMoreWhileA401Waits(t *testing.T) {
	url, requests := newRejectingServer(t)
	m := renewableModel(t, url)
	openPaneThatRefreshesFast(m)
	m, _ = updated(m, testKeyMsg(":"))
	m, cmd := updated(m, paneTimers(m)["refresh"])
	m, _ = updated(m, messageOfType[model.AuthErrorMsg](t, cmd))
	if m.state.Events == nil {
		t.Fatalf("the pane was closed in mode %s", m.state.Mode)
	}
	sentBefore := requests.Load()
	for name, due := range paneTimers(m) {
		m.state.Events.Loading = name == "first fetch"
		_, cmd = updated(m, due)
		if next := messagesOf(cmd); requests.Load() != sentBefore || len(next) != 1 {
			t.Errorf("%s: %d more requests, want only the next try", name, requests.Load()-sentBefore)
		}
	}
}

func TestALoginIsRenewedWhenA401AndA403WaitTogether(t *testing.T) {
	rejected, forbidden := rejectedWithStatus(http.StatusUnauthorized), forbiddenWithAnAuthWordInItsBody()
	for name, arrivals := range map[string][]error{
		"403 after 401": {rejected, forbidden},
		"401 after 403": {forbidden, rejected},
	} {
		t.Run(name, func(t *testing.T) {
			m := renewableModel(t, prodURL)
			m, _ = updated(m, testKeyMsg(":"))
			for _, err := range arrivals {
				m, _ = updated(m, model.AuthErrorMsg{Error: err, SwitchEpoch: m.switchEpoch})
			}
			m, cmd := updated(m, testKeyMsg("esc"))
			m, _ = updated(m, messageOfType[model.AuthErrorMsg](t, cmd))
			if m.login.renewal != renewalChecking {
				t.Errorf("renewal stage %d, want a renewal", m.login.renewal)
			}
		})
	}
}

func TestACommandStillRunsWhenItsEndReleasesAWaiting401(t *testing.T) {
	m := renewableModel(t, prodURL)
	m, _ = updated(m, testKeyMsg(":"))
	m, _ = updated(m, model.AuthErrorMsg{Error: rejectedWithStatus(http.StatusUnauthorized), SwitchEpoch: m.switchEpoch})
	for _, key := range keyPresses(strings.Split("events off", "")...) {
		m, _ = updated(m, key)
	}
	_, cmd := updated(m, testKeyMsg("enter"))
	messageOfType[model.StatusChangeMsg](t, cmd)
	messageOfType[model.AuthErrorMsg](t, cmd)
}

func rollbackAnsweredWith401(t *testing.T, m *Model) tea.Msg {
	t.Helper()
	connected := m.state.Server
	defer func() { m.state.Server = connected }()
	url, _ := newRejectingServer(t)
	m.state.Server = &model.Server{BaseURL: url}
	return sentRollback(t, m)()
}

func TestA401OfARollbackUnderAnErrorScreenRenewsTheLoginAfterThatScreen(t *testing.T) {
	m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	answer := rollbackAnsweredWith401(t, m)
	for _, step := range []tea.Msg{
		model.ApiErrorMsg{Message: "boom", SwitchEpoch: m.switchEpoch}, model.SetModeMsg{Mode: model.ModeError}, answer,
	} {
		m = settleLogin(t, m, step)
	}
	if got := fake.argsOfCalls(t); m.state.Mode != model.ModeError || len(got) != 0 {
		t.Fatalf("mode %s and argocd calls %q, want the error screen and no renewal", m.state.Mode, got)
	}
	fake.requireOneRenewal(t, m, settleLogin(t, m, testKeyMsg("esc")))
}
