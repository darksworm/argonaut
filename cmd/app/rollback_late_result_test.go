//go:build unix

package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func modelWithALateRollbackResult(t *testing.T, status int) (*Model, tea.Msg) {
	t.Helper()
	m := renewableModel(t, newHistoryServer(t, status).URL)
	loadedRollbackScreen(m)
	m.state.Rollback.AppNamespace = charStr("team-a")
	m.state.Rollback.Mode = "confirm"
	m.state.Rollback.Watch = true
	m, send := updated(m, testKeyMsg("y"))
	if send == nil {
		t.Fatal("the rollback is not being sent")
	}
	m = afterEsc(m)
	if m.state.Rollback != nil {
		t.Fatal("the rollback screen is still open")
	}
	return m, send()
}

var screensOpenedAfterEsc = map[string]func(*testing.T, *Model){
	"loaded": func(_ *testing.T, m *Model) { loadedRollbackScreen(m) },
	"loaded, for the app of the same name in another namespace": func(_ *testing.T, m *Model) {
		loadedRollbackScreen(m)
		m.state.Rollback.AppNamespace = charStr("team-b")
	},
	"sending":       func(t *testing.T, m *Model) { sentRollback(t, m) },
	"still loading": func(_ *testing.T, m *Model) { m.openRollback("api", nil) },
	"under the command bar": func(_ *testing.T, m *Model) {
		loadedRollbackScreen(m)
		m.handleEnterCommandMode()
	},
	"behind an error": func(_ *testing.T, m *Model) {
		loadedRollbackScreen(m)
		m.state.Mode = model.ModeError
	},
	"opened from a tree": func(_ *testing.T, m *Model) {
		m.switchToAppTreeWatch("api", nil)
		loadedRollbackScreen(m)
	},
}

type lateResult struct {
	msg    tea.Msg
	notice string
}

func requireOnlyANotice(t *testing.T, m *Model, late lateResult) {
	t.Helper()
	open, before := m.state.Rollback, charDump(m)
	synctest.Test(t, func(t *testing.T) {
		var after tea.Cmd
		m, after = updated(m, late.msg)
		if got, want := messagesOf(after), []tea.Msg{clearFooterNoticeMsg{notice: late.notice}}; !reflect.DeepEqual(got, want) {
			t.Errorf("the late %T is followed by %#v, want only %#v", late.msg, got, want)
		}
	})
	if m.state.Rollback != open {
		t.Errorf("rollback screen %+v, want %+v", m.state.Rollback, open)
	}
	if got := m.state.UI.FooterNotice; got != late.notice {
		t.Errorf("status line %q, want %q", got, late.notice)
	}
	m.state.UI.FooterNotice = ""
	m.statusService.Clear()
	if diff := charDiff(before, charDump(m)); diff != "" {
		t.Errorf("the late %T changes:\n%s", late.msg, diff)
	}
}

func TestAFinishedRollbackLeavesANewerScreenAsItIs(t *testing.T) {
	for screen, open := range screensOpenedAfterEsc {
		t.Run(screen, func(t *testing.T) {
			m, late := modelWithALateRollbackResult(t, http.StatusOK)
			open(t, m)
			requireOnlyANotice(t, m, lateResult{late, "Rollback initiated for team-a/web"})
		})
	}
}

func TestAFinishedRollbackAfterEscOnlySetsTheStatusLine(t *testing.T) {
	for place, open := range map[string]func(*Model){
		"in the app list": func(*Model) {},
		"in a tree":       func(m *Model) { m.switchToAppTreeWatch("api", nil) },
		"in a dialog that waits for an answer": func(m *Model) {
			m.state.Mode = model.ModeConfirmAppDelete
			m.state.Modals.DeleteAppName = charStr("api")
		},
	} {
		t.Run(place, func(t *testing.T) {
			m, late := modelWithALateRollbackResult(t, http.StatusOK)
			open(m)
			requireOnlyANotice(t, m, lateResult{late, "Rollback initiated for team-a/web"})
		})
	}
}

func TestAFinishedRollbackWithoutEscEndsItsScreen(t *testing.T) {
	for watch, view := range map[bool]model.View{false: model.ViewApps, true: model.ViewTree} {
		t.Run("watch "+strconv.FormatBool(watch), func(t *testing.T) {
			m := renewableModel(t, newHistoryServer(t, http.StatusOK).URL)
			loadedRollbackScreen(m)
			m.state.Rollback.AppNamespace = charStr("team-a")
			m.state.Rollback.Mode = "confirm"
			m.state.Rollback.Watch = watch
			m, send := updated(m, testKeyMsg("y"))
			m, _ = updated(m, send())
			if m.state.Rollback != nil || m.state.Modals.RollbackAppName != nil || m.state.Mode != model.ModeNormal {
				t.Errorf("rollback %+v in mode %s, want the screen closed", m.state.Rollback, m.state.Mode)
			}
			if m.state.Navigation.View != view || (m.rollbackWatchApp != nil) != watch {
				t.Errorf("view %s watching %+v, want view %s", m.state.Navigation.View, m.rollbackWatchApp, view)
			}
			if watch && (m.state.UI.TreeApp.Name != "web" || *m.state.UI.TreeApp.AppNamespace != "team-a") {
				t.Errorf("the tree shows %+v, want web in team-a", m.state.UI.TreeApp)
			}
		})
	}
}

func TestAFailedRollbackLeavesANewerScreenAsItIs(t *testing.T) {
	for screen, open := range screensOpenedAfterEsc {
		t.Run(screen, func(t *testing.T) {
			m, late := modelWithALateRollbackResult(t, http.StatusNotFound)
			open(t, m)
			requireOnlyANotice(t, m, lateResult{late, "Rollback failed for team-a/web"})
		})
	}
}

func TestALoginErrorOfALeftRollbackIsNamedInTheStatusLine(t *testing.T) {
	for name, status := range map[string]int{"401": http.StatusUnauthorized, "403": http.StatusForbidden} {
		for screen, open := range screensOpenedAfterEsc {
			t.Run(name+", "+screen, func(t *testing.T) {
				m, late := modelWithALateRollbackResult(t, status)
				open(t, m)
				newer := *m.state.Rollback
				m, _ = updated(m, late)
				if got := m.state.UI.FooterNotice; got != "Rollback failed for team-a/web" {
					t.Errorf("status line %q, want the failed rollback", got)
				}
				if m.state.Rollback == nil || !reflect.DeepEqual(*m.state.Rollback, newer) {
					t.Errorf("rollback screen %+v, want %+v", m.state.Rollback, newer)
				}
				if m.login.heldAuthError == nil {
					t.Error("the login error is not held until the screen closes")
				}
			})
		}
		t.Run(name+", closed", func(t *testing.T) {
			m, late := modelWithALateRollbackResult(t, status)
			m, _ = updated(m, late)
			if got := m.state.UI.FooterNotice; got != "Rollback failed for team-a/web" {
				t.Errorf("status line %q, want the failed rollback", got)
			}
		})
	}
}

func TestAHeldLoginErrorNamesTheFailedRollbackOnlyOnce(t *testing.T) {
	m, late := modelWithALateRollbackResult(t, http.StatusForbidden)
	loadedRollbackScreen(m)
	m, _ = updated(m, late)
	m.state.UI.FooterNotice = ""
	m.state.Navigation.LastEscPressed = 0
	m, release := updated(m, testKeyMsg("esc"))
	m, _ = updated(m, messageOfType[model.AuthErrorMsg](t, release))
	if got := m.state.UI.FooterNotice; got != "" {
		t.Errorf("status line %q a second time", got)
	}
}

func newServerRejectingRollback(t *testing.T, status int, alsoAutoSync bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if alsoAutoSync || strings.HasSuffix(r.URL.Path, "/rollback") {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAFailedRollbackOfALeftScreenNamesWhatHappenedToAutoSync(t *testing.T) {
	for name, status := range map[string]int{"404": http.StatusNotFound, "403": http.StatusForbidden} {
		for notice, autoSyncRejected := range map[string]bool{
			"Rollback failed for team-a/web: auto-sync could not be turned off": true,
			"Rollback failed for team-a/web, auto-sync is now off":              false,
		} {
			t.Run(name+", "+notice, func(t *testing.T) {
				m := renewableModel(t, newServerRejectingRollback(t, status, autoSyncRejected).URL)
				loadedRollbackScreen(m)
				m.state.Rollback.AppNamespace = charStr("team-a")
				m.state.Rollback.AutoSyncEnabled = true
				m.state.Rollback.Mode = "confirm"
				m, send := updated(m, testKeyMsg("y"))
				m = afterEsc(m)
				loadedRollbackScreen(m)
				m, _ = updated(m, send())
				if got := m.state.UI.FooterNotice; got != notice {
					t.Errorf("status line %q, want %q", got, notice)
				}
			})
		}
	}
}
