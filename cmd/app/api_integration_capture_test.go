package main

import (
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

const (
	s2BuildEpoch  = 2
	s2SwitchEpoch = 3
)

type s2ContextSwitch struct {
	m        *Model
	built    *model.Server
	builtLog *charAPILog
	otherLog *charAPILog
}

func s2NewContextSwitch(t *testing.T) *s2ContextSwitch {
	t.Helper()
	srv, log := charAPI(t)
	m := NewModel(nil)
	m.switchEpoch = s2BuildEpoch
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "built-token"}
	return &s2ContextSwitch{m: m, built: m.state.Server, builtLog: log}
}

func (c *s2ContextSwitch) runAfterSwitch(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	srv, log := charAPI(t)
	c.otherLog = log
	c.m.switchEpoch = s2SwitchEpoch
	c.m.state.Server = &model.Server{BaseURL: srv.URL, Token: "other-token"}
	return charRunWithTimeout(t, cmd)
}

func (c *s2ContextSwitch) expectOnlyBuiltServerAsked(t *testing.T) {
	t.Helper()
	if len(c.builtLog.Requests()) == 0 {
		t.Fatal("the server of the build got no request")
	}
	if n := len(c.otherLog.Requests()); n != 0 {
		t.Errorf("the server of the new context got %d requests:\n%s", n, c.otherLog)
	}
}

func TestS2_FetchAPIVersionKeepsTheContextItWasBuiltIn(t *testing.T) {
	c := s2NewContextSwitch(t)
	c.builtLog.answer("GET /api/version", http.StatusOK, `{"Version":"v3.6.3"}`)

	msg := c.runAfterSwitch(t, c.m.fetchAPIVersion())

	want := model.SetAPIVersionMsg{Version: "v3.6.3", Server: c.built, SwitchEpoch: s2BuildEpoch}
	if msg != tea.Msg(want) {
		t.Errorf("got %+v, want %+v", msg, want)
	}
	c.expectOnlyBuiltServerAsked(t)
}

func TestS2_TerminateOperationKeepsTheContextItWasBuiltIn(t *testing.T) {
	for name, answer := range map[string]struct {
		status int
		fails  bool
	}{
		"terminated": {status: http.StatusOK},
		"refused":    {status: http.StatusForbidden, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			c := s2NewContextSwitch(t)
			c.builtLog.answer("DELETE /api/v1/applications/web/operation", answer.status, "{}")

			msg := c.runAfterSwitch(t, c.m.terminateOperations(model.TerminateState{Targets: []model.AppActionTarget{{AppName: "web"}}}))

			done, ok := msg.(model.TerminateCompletedMsg)
			if !ok {
				t.Fatalf("got %T, want model.TerminateCompletedMsg", msg)
			}
			if done.Targets[0].AppName != "web" || done.SwitchEpoch != s2BuildEpoch {
				t.Errorf("got app %q in epoch %d, want web in epoch %d", done.Targets[0].AppName, done.SwitchEpoch, s2BuildEpoch)
			}
			if failed := len(done.Failed) > 0; failed != answer.fails {
				t.Errorf("failures = %+v, want a failure: %t", done.Failed, answer.fails)
			}
			c.expectOnlyBuiltServerAsked(t)
		})
	}
}

func TestS2_AppWatchKeepsTheServerAndResourceVersionItWasBuiltWith(t *testing.T) {
	c := s2NewContextSwitch(t)
	c.builtLog.answer("GET /api/v1/stream/applications", http.StatusOK, "")
	c.m.lastResourceVersion = "7"
	watch := c.m.startWatchingApplications()
	c.m.lastResourceVersion = "9"

	started, ok := c.runAfterSwitch(t, watch).(watchStartedMsg)
	if !ok {
		t.Fatal("the watch did not start")
	}
	for range started.eventChan {
	}
	started.cleanup()

	c.expectOnlyBuiltServerAsked(t)
	if query := c.builtLog.Requests()[0].Query; !strings.Contains(query, "resourceVersion=7") {
		t.Errorf("the watch asked with %q, want resourceVersion=7", query)
	}
}
