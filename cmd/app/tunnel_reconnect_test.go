//go:build unix

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const movedTunnelURL = "http://127.0.0.1:31008"

type tokenLog struct {
	mu     sync.Mutex
	tokens []string
}

func (l *tokenLog) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.tokens)
}

func serverThatAccepts(t *testing.T, token string) (*httptest.Server, *tokenLog) {
	t.Helper()
	got := &tokenLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.mu.Lock()
		got.tokens = append(got.tokens, r.Header.Get("Authorization"))
		got.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func tunnelModelAt(t *testing.T, url string) *Model {
	t.Helper()
	m := portForwardModel(t, renewableConfig(t, prodURL))
	m.login.tunnelURL, m.state.Server.BaseURL = url, url
	t.Cleanup(func() { api.MoveTunnel("", url) })
	return m
}

func moved(t *testing.T, m *Model) *Model {
	t.Helper()
	next, _ := updated(m, tunnelMovedMsg{url: movedTunnelURL})
	if next.state.Server.BaseURL != movedTunnelURL {
		t.Fatalf("server at %s, want %s", next.state.Server.BaseURL, movedTunnelURL)
	}
	return next
}

func TestKubectlOnANewPortReportsThePort(t *testing.T) {
	bin := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
case "$1" in
config) echo kind-prod ;;
get) echo argocd-server-abc123 ;;
port-forward)
	if [ -e '%[1]s/moved' ]; then echo "Forwarding from 127.0.0.1:31008 -> 8080"; exec sleep 60; fi
	touch '%[1]s/moved'
	echo "Forwarding from 127.0.0.1:31007 -> 8080" ;;
esac
`, bin)
	if err := os.WriteFile(filepath.Join(bin, "kubectl"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	m := s0Model()
	manager := m.startStartupPortForward(&PortForwardModeError{Token: "tok-pf"}, &config.ArgonautConfig{})
	t.Cleanup(manager.Stop)
	select {
	case port := <-m.login.tunnelPorts:
		if port != 31008 {
			t.Errorf("port %d, want 31008", port)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no port after the reconnect")
	}
}

func TestOnlyTheNewestPortWaitsForTheApp(t *testing.T) {
	ports := make(chan int, 1)
	for port := 1; port <= 3; port++ {
		keepNewestPort(ports, port)
	}
	if len(ports) != 1 {
		t.Fatalf("%d ports wait, want 1", len(ports))
	}
	if port := <-ports; port != 3 {
		t.Errorf("port %d, want 3", port)
	}
}

func TestTheServerAndTheTunnelMoveTogether(t *testing.T) {
	m := tunnelModelAt(t, "http://127.0.0.1:31007")
	before := m.state.Server
	want := *before
	want.BaseURL = movedTunnelURL
	next := moved(t, m)
	if *next.state.Server != want {
		t.Errorf("server %+v, want %+v", *next.state.Server, want)
	}
	if next.login.tunnelURL != movedTunnelURL || !next.loginTarget().tunnelled {
		t.Errorf("tunnel at %s, want the session to stay on it at %s", next.login.tunnelURL, movedTunnelURL)
	}
	if before.BaseURL != "http://127.0.0.1:31007" {
		t.Errorf("the move changed the server that running commands read to %s", before.BaseURL)
	}
}

func TestAMovedTunnelReloadsAndRenewsOnlyAtItsNewAddress(t *testing.T) {
	stranger, toOldPort := serverThatAccepts(t, "")
	argo, toNewPort := serverThatAccepts(t, renewedToken(t))
	m := tunnelModelAt(t, stranger.URL)
	putCountingArgocdOnPath(t, saveNewSession(t, m))
	last := settleLogin(t, m, tunnelMovedMsg{url: argo.URL})
	if last.state.Server.BaseURL != argo.URL || last.state.Server.Token != renewedToken(t) {
		t.Errorf("server %+v, want the renewed token at %s", *last.state.Server, argo.URL)
	}
	if !slices.Contains(toNewPort.seen(), "Bearer "+renewedToken(t)) {
		t.Errorf("the new port got %q, want the renewed token", toNewPort.seen())
	}
	if got := toOldPort.seen(); len(got) > 0 {
		t.Errorf("the old port got %q, want nothing", got)
	}
}

func waitForTheWatchToEnd(msg tea.Msg) {
	if started, isWatch := msg.(watchStartedMsg); isWatch {
		for range started.eventChan {
		}
	}
}

func TestCommandsFromBeforeTheMoveSendNothingToTheOldPort(t *testing.T) {
	stranger, toOldPort := serverThatAccepts(t, "")
	m := tunnelModelAt(t, stranger.URL)
	commands := map[string]tea.Cmd{
		"app list":  m.startLoadingApplications(),
		"app watch": m.startWatchingApplications(),
		"userinfo":  m.validateAuthentication(),
	}
	moved(t, m)
	for name, cmd := range commands {
		waitForTheWatchToEnd(cmd())
		if got := toOldPort.seen(); len(got) > 0 {
			t.Errorf("%s: the old port got %q, want nothing", name, got)
		}
	}
}

func TestALoginThatEndsAfterTheMoveKeepsTheNewAddress(t *testing.T) {
	late := model.ContextSwitchResultMsg{Server: &model.Server{BaseURL: "http://127.0.0.1:31007", Token: "late"}, ContextName: "pf"}
	for name, msg := range map[string]any{
		"renewal": loginRenewedMsg{reload: &late},
		"login":   loginReloadMsg{result: late},
	} {
		t.Run(name, func(t *testing.T) {
			m := tunnelModelAt(t, "http://127.0.0.1:31007")
			m.login.renewal = renewalRunning
			next, _ := updated(moved(t, m), msg)
			if next.state.Server.BaseURL != movedTunnelURL {
				t.Errorf("server at %s, want %s", next.state.Server.BaseURL, movedTunnelURL)
			}
		})
	}
}

func TestARenewalCutOffByTheMoveMayStartAgain(t *testing.T) {
	for _, tc := range []struct{ before, after renewalStage }{
		{renewalAllowed, renewalAllowed},
		{renewalChecking, renewalAllowed},
		{renewalRunning, renewalAllowed},
		{renewalSpent, renewalSpent},
	} {
		m := tunnelModelAt(t, "http://127.0.0.1:31007")
		m.login.renewal = tc.before
		if got := moved(t, m).login.renewal; got != tc.after {
			t.Errorf("renewal stage %d became %d, want %d", tc.before, got, tc.after)
		}
	}
}

func TestASessionThatLeftItsTunnelKeepsItsServerWhenTheTunnelMoves(t *testing.T) {
	m := tunnelModelAt(t, "http://127.0.0.1:31007")
	m.state.Server = &model.Server{BaseURL: prodURL, Token: "direct"}
	next, cmd := updated(m, tunnelMovedMsg{url: movedTunnelURL})
	if next != m || cmd != nil || *m.state.Server != (model.Server{BaseURL: prodURL, Token: "direct"}) {
		t.Errorf("server %+v with a reload %t, want the direct server left alone", *next.state.Server, cmd != nil)
	}
	if m.login.tunnelURL != movedTunnelURL {
		t.Errorf("tunnel at %s, want %s", m.login.tunnelURL, movedTunnelURL)
	}
}

func TestAReconnectOnTheSamePortReloadsNothing(t *testing.T) {
	m := tunnelModelAt(t, "http://127.0.0.1:31007")
	if next, cmd := updated(m, tunnelMovedMsg{url: m.login.tunnelURL}); next != m || cmd != nil {
		t.Errorf("new model %t, command %t, want neither", next != m, cmd != nil)
	}
}
