//go:build unix

package main

import (
	"fmt"
	"net/http"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func refreshRequests() appRequests {
	return appRequests{
		"refresh":                      func(m *Model) tea.Cmd { return m.refreshSingleApplication("web", nil, false) },
		"hard refresh":                 func(m *Model) tea.Cmd { return m.refreshSingleApplication("web", nil, true) },
		"refresh of checked apps":      func(m *Model) tea.Cmd { return m.refreshMultipleApplications(false) },
		"hard refresh of checked apps": func(m *Model) tea.Cmd { return m.refreshMultipleApplications(true) },
	}
}

func withCheckedApps(m *Model) *Model {
	m.switchEpoch = epochAfterEarlierLogins
	m.state.Selections.SelectedApps = map[string]bool{"web": true, "api": true}
	return m
}

func TestA401OnARefreshRenewsTheLoginAndReloads(t *testing.T) {
	for name := range refreshRequests() {
		t.Run(name, func(t *testing.T) {
			m := withCheckedApps(renewableModel(t, newStatusServer(t, http.StatusOK).URL))
			fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
			answer := refreshRequests().answeredWith(t, m, http.StatusUnauthorized)[name]
			fake.requireOneRenewal(t, m, settleLogin(t, m, answer))
		})
	}
}

func TestA401OnARefreshWithoutARenewalOpensTheLoginScreen(t *testing.T) {
	for session, user := range sessionsThatCannotBeRenewed(t) {
		for request := range refreshRequests() {
			t.Run(session+", "+request, func(t *testing.T) {
				m := withCheckedApps(loginTestModel(t, loginConfigYAML(prodURL, user, user)))
				fake := putCountingArgocdOnPath(t, "exit 0")
				m = settleLogin(t, m, refreshRequests().answeredWith(t, m, http.StatusUnauthorized)[request])
				if m.state.Mode != model.ModeAuthRequired || m.login.offer == nil {
					t.Errorf("mode %s, offer %+v, want the login screen with an offer", m.state.Mode, m.login.offer)
				}
				if got := fake.argsOfCalls(t); len(got) != 0 {
					t.Errorf("argocd ran with %q before a key press", got)
				}
			})
		}
	}
}

func TestARefreshOfCheckedAppsStopsAtTheFirst401(t *testing.T) {
	url, requests := newRejectingServer(t)
	m := withCheckedApps(renewableModel(t, url))
	m.refreshMultipleApplications(false)()
	if got := requests.Load(); got != 1 {
		t.Errorf("%d requests with the rejected token, want 1", got)
	}
}

func reportsARefreshAsBefore(answer tea.Msg) bool {
	if failed, isError := answer.(model.StructuredErrorMsg); isError {
		return failed.Error.Code == "REFRESH_FAILED"
	}
	_, completed := answer.(model.MultiRefreshCompletedMsg)
	return completed
}

func TestOtherErrorsOnARefreshStartNoLogin(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		m := withCheckedApps(renewableModel(t, prodURL))
		for name, answer := range refreshRequests().answeredWith(t, m, status) {
			t.Run(fmt.Sprintf("%s, status %d", name, status), func(t *testing.T) { requireNoLoginAfter(t, m, answer) })
		}
	}
}

func requireNoLoginAfter(t *testing.T, m *Model, answer tea.Msg) {
	t.Helper()
	if !reportsARefreshAsBefore(answer) {
		t.Errorf("got %#v", answer)
	}
	next, _ := updated(m, answer)
	if next != m || next.state.Mode != model.ModeNormal || next.login.renewal != renewalAllowed {
		t.Errorf("mode %s in renewal stage %d, want no change", next.state.Mode, next.login.renewal)
	}
}
