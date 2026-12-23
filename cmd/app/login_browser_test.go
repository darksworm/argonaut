//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
)

const (
	browserLink     = "https://login.example.com/auth?response_type=code&state=abc"
	printsTheLink   = "echo 'Performing authorization_code flow login: " + browserLink + "'\n"
	waitingText     = "Waiting for your login in the browser…"
	copyKeyLine     = "[c]      copy the link, if no browser opened"
	moreThanAStopOK = 10 * time.Second
)

func ssoModel(t *testing.T, script string) *Model {
	t.Helper()
	putFakeArgocdOnPath(t, script)
	sso := withToken(fakeJWT(t, dexIssuer, "x"))
	return modelOnAuthScreen(t, loginConfigYAML(prodURL, sso, sso))
}

func finishedBrowserLogin(t *testing.T, script string) (*Model, tea.Cmd) {
	t.Helper()
	m, start := pressEnterToLogIn(t, ssoModel(t, script))
	return updated(m, messageOfType[loginFinishedMsg](t, start))
}

func modelWithBrowserLink(t *testing.T) *Model {
	t.Helper()
	m, start := pressEnterToLogIn(t, ssoModel(t, printsTheLink))
	m, _ = updated(m, messageOfType[loginLinkMsg](t, start))
	return m
}

func TestABrowserLoginWaitsInsideArgonaut(t *testing.T) {
	m, start := pressEnterToLogIn(t, ssoModel(t, printsTheLink))
	requireScreenLines(t, m, waitingText, "[Esc]    cancel")
	requireNoScreenLine(t, m, copyKeyLine)
	m, _ = updated(m, messageOfType[loginLinkMsg](t, start))
	requireScreenLines(t, m, waitingText, "[Esc]    cancel", copyKeyLine)
	requireNoScreenLine(t, m, "login.example.com/auth")
}

func TestEscOrCtrlCStopsABrowserLogin(t *testing.T) {
	for name, key := range map[string]tea.KeyPressMsg{"esc": {Code: tea.KeyEscape}, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl}} {
		t.Run(name, func(t *testing.T) { requireKeyStopsBrowserLogin(t, key) })
	}
}

func requireKeyStopsBrowserLogin(t *testing.T, key tea.KeyPressMsg) {
	t.Helper()
	m, start := pressEnterToLogIn(t, ssoModel(t, printsTheLink+"exec sleep 60"))
	finished := make(chan tea.Msg, 1)
	run := start().(tea.BatchMsg)[0]
	go func() { finished <- run() }()
	<-m.login.browser.output.link
	m, _ = updated(m, key)
	select {
	case msg := <-finished:
		m, _ = updated(m, msg)
	case <-time.After(moreThanAStopOK):
		t.Fatal("argocd still runs after Esc")
	}
	requireScreenLines(t, m, "[Enter]  log in")
	requireNoScreenLine(t, m, "Login did not finish")
	if m.login.running || m.state.Mode != model.ModeAuthRequired {
		t.Errorf("running %t, mode %s, want the login screen", m.login.running, m.state.Mode)
	}
}

func TestABrowserLoginThatIsStoppedBeforeItStartsRunsNoArgocd(t *testing.T) {
	m, start := pressEnterToLogIn(t, ssoModel(t, printsTheLink))
	m, _ = updated(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if msg := messageOfType[loginFinishedMsg](t, start); msg.err == nil {
		t.Error("the login succeeded after Esc")
	}
	if _, found := <-m.login.browser.output.link; found {
		t.Error("argocd ran after Esc")
	}
}

func TestAFailedBrowserLoginShowsTheReasonOfArgocd(t *testing.T) {
	for name, script := range map[string]string{
		"json":     `echo '{"level":"fatal","msg":"port 8085 is busy","time":"x"}'`,
		"text":     `echo 'time="x" level=fatal msg="port 8085 is busy"'`,
		"terminal": `echo 'FATA[0012] port 8085 is busy'`,
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := finishedBrowserLogin(t, script+"\nexit 20")
			requireScreenLines(t, m, "[Enter]  log in", "Login did not finish: port 8085 is busy")
		})
	}
}

func TestAFailedBrowserLoginWithoutAReasonSaysSo(t *testing.T) {
	m, _ := finishedBrowserLogin(t, "exit 3")
	requireScreenLines(t, m, "Login did not finish.")
	m, _ = updated(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireNoScreenLine(t, m, "Login did not finish")
}

func TestABrowserLoginShowsAndLogsNoToken(t *testing.T) {
	logs := captureDebugLogs(t)
	m, _ := finishedBrowserLogin(t, `echo '{"level":"debug","msg":"Token: `+loginMarker+`"}'; exit 20`)
	if screen := m.renderAuthRequiredView(); strings.Contains(screen+logs.String(), loginMarker) {
		t.Errorf("the token is on the screen or in the log:\n%s\n%s", screen, logs)
	}
}

func TestAQuestionOfArgocdMovesTheLoginToTheTerminal(t *testing.T) {
	m, terminal := finishedBrowserLogin(t, "printf 'WARNING: bad certificate. Proceed insecurely (y/n)? '; exit 20")
	if terminal == nil || !m.login.running || m.login.browser != nil {
		t.Errorf("login in the terminal %t, running %t, browser %+v", terminal != nil, m.login.running, m.login.browser)
	}
	requireNoScreenLine(t, m, "Login did not finish")
}

func TestTheLinkOfABrowserLoginCanBeCopied(t *testing.T) {
	old := clipboard.GetCopyCommand()
	t.Cleanup(func() { clipboard.SetCopyCommand(old) })
	pressCopy := func(copyCommand string) *Model {
		m := modelWithBrowserLink(t)
		clipboard.SetCopyCommand(copyCommand)
		m, copied := updated(m, tea.KeyPressMsg{Code: 'c', Text: "c"})
		m, _ = updated(m, copied())
		return m
	}
	copied := filepath.Join(t.TempDir(), "copied")
	copyScript := filepath.Join(t.TempDir(), "copy")
	if err := os.WriteFile(copyScript, []byte("#!/bin/sh\nPATH='"+toolsOfTheTestRun+"'\ncat > '"+copied+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	requireScreenLines(t, pressCopy(copyScript), "[c]      link copied")
	if got, err := os.ReadFile(copied); err != nil || string(got) != browserLink {
		t.Errorf("copied %q (%v), want %q", got, err, browserLink)
	}
	requireScreenLines(t, pressCopy("no-such-copy-command"), "Open this link in a browser:", "login.example.com/auth")
}

func TestALoginCanStillBeCancelledAfterALookAtTheLogs(t *testing.T) {
	for name, done := range map[string]pagerDoneMsg{"logs shown": {}, "no pager": {Err: errors.New("less: not found")}} {
		t.Run(name, func(t *testing.T) {
			m := modelWithBrowserLink(t)
			m, _ = updated(m, done)
			requireScreenLines(t, m, waitingText)
			m, _ = updated(m, tea.KeyPressMsg{Code: tea.KeyEscape})
			if m.state.Mode != model.ModeAuthRequired || !m.login.browser.stopped {
				t.Errorf("mode %s, login stopped %t, want the login screen and a stopped login", m.state.Mode, m.login.browser.stopped)
			}
		})
	}
}

func TestTheLoginScreenComesBackAfterALookAtTheLogs(t *testing.T) {
	m := ssoModel(t, "exit 0")
	m, _ = updated(m, pagerDoneMsg{})
	if m.state.Mode != model.ModeAuthRequired {
		t.Errorf("mode %s, want %s", m.state.Mode, model.ModeAuthRequired)
	}
}

func TestTheReasonOfArgocdReachesTheTerminalWithoutControlCharacters(t *testing.T) {
	const reversesTheText = "\xe2\x80\xae"
	message := "bad\x1b]8;;https://evil.example\x07 link\r\nnext" + reversesTheText + "line"
	line, err := json.Marshal(map[string]string{"level": "fatal", "msg": message})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := finishedBrowserLogin(t, "printf '%s\\n' '"+string(line)+"'; exit 20")
	want := "Login did not finish: bad ]8;;https://evil.example link next line"
	if m.login.problem != want {
		t.Errorf("got %q, want %q", m.login.problem, want)
	}
}

func TestALinkWithControlCharactersIsRefused(t *testing.T) {
	output := newArgocdOutput()
	_, _ = output.Write([]byte("Performing authorization_code flow login: https://login.example.com/\x1b]52;c;eA==\x07\n"))
	output.close()
	if link, found := <-output.link; found {
		t.Errorf("got the link %q", link)
	}
}

func TestLinksOfAnOldEpochAreDropped(t *testing.T) {
	m, _ := pressEnterToLogIn(t, ssoModel(t, printsTheLink))
	m, _ = updated(m, loginLinkMsg{link: browserLink, switchEpoch: m.switchEpoch - 1})
	requireNoScreenLine(t, m, copyKeyLine)
}
