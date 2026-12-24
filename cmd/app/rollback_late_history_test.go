//go:build unix

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

const historyOfTwoDeployments = `{"status":{"sync":{"revision":"bbb222"},"history":[{"id":1,"revision":"aaa111"},{"id":2,"revision":"bbb222"}]}}`

func newHistoryServer(t *testing.T, statusOfHistory int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(statusOfHistory)
		_, _ = w.Write([]byte(historyOfTwoDeployments))
	}))
	t.Cleanup(srv.Close)
	return srv
}

var lateHistoryAnswers = map[string]int{"history": http.StatusOK, "error": http.StatusNotFound}

func modelWithALateHistoryAnswer(t *testing.T, status int) (*Model, tea.Msg) {
	t.Helper()
	m := renewableModel(t, newHistoryServer(t, status).URL)
	_, loadHistory := m.openRollback("web", nil)
	m = afterEsc(m)
	if m.state.Rollback != nil {
		t.Fatal("the rollback screen is still open")
	}
	return m, loadHistory()
}

func requireDropped(t *testing.T, m *Model, late tea.Msg) *Model {
	t.Helper()
	before := charDump(m)
	m, cmd := updated(m, late)
	if diff := charDiff(before, charDump(m)); diff != "" || cmd != nil {
		t.Errorf("the late %T starts a command: %t, and changes:\n%s", late, cmd != nil, diff)
	}
	return m
}

func TestALateHistoryAnswerLeavesARollbackThatIsBeingSentLocked(t *testing.T) {
	for name, status := range lateHistoryAnswers {
		t.Run(name, func(t *testing.T) {
			m, late := modelWithALateHistoryAnswer(t, status)
			sentRollback(t, m)
			m = requireDropped(t, m, late)
			requireRollbackStillLocked(t, m)
		})
	}
}

func TestALateHistoryAnswerLeavesANewerScreenAsItIs(t *testing.T) {
	newerScreens := map[string]func(*Model){
		"loaded": loadedRollbackScreen,
		"loaded, for another app": func(m *Model) {
			loadedRollbackScreen(m)
			m.state.Rollback.AppName = "api"
		},
		"asking for confirmation": func(m *Model) {
			loadedRollbackScreen(m)
			m.state.Rollback.Mode = "confirm"
		},
		"under the command bar": func(m *Model) {
			loadedRollbackScreen(m)
			m.handleEnterCommandMode()
		},
		"still loading":                  func(m *Model) { m.openRollback("web", nil) },
		"still loading, for another app": func(m *Model) { m.openRollback("api", nil) },
		"closed":                         func(*Model) {},
	}
	for answer, status := range lateHistoryAnswers {
		for screen, open := range newerScreens {
			t.Run(answer+", "+screen, func(t *testing.T) {
				m, late := modelWithALateHistoryAnswer(t, status)
				open(m)
				requireDropped(t, m, late)
			})
		}
	}
}

func requireHistoryListed(t *testing.T, m *Model) {
	t.Helper()
	rb := m.state.Rollback
	if rb == nil || rb.Loading || rb.Mode != "list" || rb.AppName != "web" || len(rb.Rows) != 2 || rb.Rows[0].ID != 2 {
		t.Fatalf("rollback %+v, want the list of web with the newest deployment first", rb)
	}
}

func TestTheHistoryOfTheOpenScreenLoadsAfterALateAnswer(t *testing.T) {
	openers := map[string]func(*Model) tea.Cmd{
		"key": func(m *Model) tea.Cmd {
			_, loadHistory := m.openRollback("web", nil)
			return loadHistory
		},
		":rollback": func(m *Model) tea.Cmd {
			_, loadHistory := m.startRollbackCommandSession("web", nil)
			return loadHistory
		},
	}
	for name, open := range openers {
		t.Run(name, func(t *testing.T) {
			m, late := modelWithALateHistoryAnswer(t, http.StatusOK)
			loadHistory := open(m)
			m, _ = updated(m, late)
			m, _ = updated(m, loadHistory())
			requireHistoryListed(t, m)
		})
	}
}

func TestTheHistoryLoadsBehindAnErrorScreen(t *testing.T) {
	m := renewableModel(t, newHistoryServer(t, http.StatusOK).URL)
	_, loadHistory := m.openRollback("web", nil)
	m, _ = updated(m, model.SetModeMsg{Mode: model.ModeError})
	m, _ = updated(m, loadHistory())
	requireHistoryListed(t, m)
}

func TestAScreenThatTheCommandBarBringsBackDoesNotLoadForever(t *testing.T) {
	m := renewableModel(t, newHistoryServer(t, http.StatusOK).URL)
	_, loadHistory := m.openRollback("web", nil)
	m, _ = updated(m, pagerDoneMsg{})
	if m.rollbackCoversPane() {
		t.Fatalf("setup: the rollback screen is still open in mode %s", m.state.Mode)
	}
	m, _ = updated(m, loadHistory())
	m, _ = updated(m, testKeyMsg(":"))
	m = afterEsc(m)
	if m.state.Mode != model.ModeRollback {
		t.Fatalf("mode %s, want the rollback screen back", m.state.Mode)
	}
	requireHistoryListed(t, m)
}

func requireErrorScreen(t *testing.T, m *Model, failed tea.Msg) {
	t.Helper()
	m, showError := updated(m, failed)
	m, _ = updated(m, messageOfType[model.SetModeMsg](t, showError))
	if m.state.Mode != model.ModeError || m.state.CurrentError == nil {
		t.Errorf("mode %s with error %+v, want the error screen", m.state.Mode, m.state.CurrentError)
	}
}

func TestAHistoryErrorOfTheOpenScreenIsShown(t *testing.T) {
	m := renewableModel(t, newHistoryServer(t, http.StatusNotFound).URL)
	_, loadHistory := m.openRollback("web", nil)
	requireErrorScreen(t, m, loadHistory())
}

func TestAFailedRollbackIsReported(t *testing.T) {
	for name, leave := range map[string]func(*Model) *Model{
		"on its screen":           func(m *Model) *Model { return m },
		"after its screen closed": afterEsc,
	} {
		t.Run(name, func(t *testing.T) {
			m := renewableModel(t, newHistoryServer(t, http.StatusNotFound).URL)
			send := sentRollback(t, m)
			requireErrorScreen(t, leave(m), send())
		})
	}
}
