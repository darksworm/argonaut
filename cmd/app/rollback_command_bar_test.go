//go:build unix

package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func afterADismissedRollbackError(t *testing.T) *Model {
	t.Helper()
	m := renewableModel(t, newHistoryServer(t, http.StatusNotFound).URL)
	send := sentRollback(t, m)
	requireErrorScreen(t, m, send())
	m = afterEsc(m)
	if m.state.Mode != model.ModeNormal || m.state.CurrentError != nil {
		t.Fatalf("setup: mode %s with error %+v, want the error dismissed", m.state.Mode, m.state.CurrentError)
	}
	return m
}

func TestTheCommandBarOpensOverTheAppListAfterADismissedRollbackError(t *testing.T) {
	m := afterADismissedRollbackError(t)

	m, _ = updated(m, testKeyMsg(":"))

	if screen := stripANSI(m.viewScreen()); strings.Contains(screen, "Deployment history") {
		t.Errorf("the old rollback screen shows under the command bar:\n%s", screen)
	}
}

func TestTheCommandBarLeavesTheRollbackScreenClosedAfterADismissedError(t *testing.T) {
	m := afterADismissedRollbackError(t)
	screen := m.viewScreen()

	m, _ = updated(m, testKeyMsg(":"))
	m = afterEsc(m)

	if m.state.Mode != model.ModeNormal || m.viewScreen() != screen {
		t.Errorf("mode %s, want the screen from before the command bar, got:\n%s", m.state.Mode, stripANSI(m.viewScreen()))
	}
}

func TestTheCommandBarLeadsBackToTheOpenRollbackScreen(t *testing.T) {
	m := renewableModel(t, newHistoryServer(t, http.StatusOK).URL)
	loadedRollbackScreen(m)
	m, _ = updated(m, testKeyMsg("down"))
	screen := m.viewScreen()

	m, _ = updated(m, testKeyMsg(":"))
	m = afterEsc(m)

	if m.state.Mode != model.ModeRollback || m.viewScreen() != screen {
		t.Errorf("mode %s, want the same rollback screen back, got:\n%s", m.state.Mode, stripANSI(m.viewScreen()))
	}
}
