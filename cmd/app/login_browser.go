package main

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
)

var errLoginStopped = errors.New("login stopped")

type browserLogin struct {
	offer      *loginOffer
	command    *exec.Cmd
	output     *argocdOutput
	link       string
	linkCopied bool
	linkShown  bool

	mu      sync.Mutex
	stopped bool
}

type loginLinkMsg struct {
	link        string
	switchEpoch int
}

type loginLinkCopiedMsg struct {
	success     bool
	switchEpoch int
}

func (m *Model) runLoginInBrowser(offer *loginOffer) tea.Cmd {
	epoch := m.switchEpoch
	browser := newBrowserLogin(offer)
	m.login.browser = browser
	run := func() tea.Msg {
		return loginFinishedMsg{err: browser.run(), loggedInTo: offer.server, switchEpoch: epoch}
	}
	awaitLink := func() tea.Msg {
		if link, found := <-browser.output.link; found {
			return loginLinkMsg{link: link, switchEpoch: epoch}
		}
		return nil
	}
	return tea.Batch(run, awaitLink)
}

func newBrowserLogin(offer *loginOffer) *browserLogin {
	output := newArgocdOutput()
	command := newArgocdCommand(context.Background(), offer.args(loginMethodSSO))
	command.Stdout, command.Stderr = output, output
	command.WaitDelay = time.Second
	return &browserLogin{offer: offer, command: command, output: output}
}

func (browser *browserLogin) run() error {
	defer browser.output.close()
	if err := browser.start(); err != nil {
		return err
	}
	err := browser.command.Wait()
	logArgocdResult(browser.command, browser.command.Args[1])
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

func (browser *browserLogin) start() error {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	if browser.stopped {
		return errLoginStopped
	}
	return browser.command.Start()
}

func (browser *browserLogin) stop() {
	if browser == nil {
		return
	}
	browser.mu.Lock()
	defer browser.mu.Unlock()
	browser.stopped = true
	if browser.command.Process != nil {
		_ = browser.command.Process.Kill()
	}
}

func stopBrowserLoginOf(final tea.Model) {
	if m, isModel := final.(*Model); isModel {
		m.login.browser.stop()
	}
}

func (m *Model) onLoginLink(msg loginLinkMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch == m.switchEpoch && m.login.browser != nil {
		m.login.browser.link = msg.link
	}
	return m, nil
}

func (m *Model) onLoginLinkCopied(msg loginLinkCopiedMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch == m.switchEpoch && m.login.browser != nil {
		m.login.browser.linkCopied = msg.success
		m.login.browser.linkShown = !msg.success
	}
	return m, nil
}

func (m *Model) waitsForBrowserLogin() bool {
	return m.login.browser != nil && m.state.Mode == model.ModeAuthRequired
}

func (browser *browserLogin) takesKey(key string) bool {
	return browser != nil && (key == "esc" || key == "ctrl+c" || key == "c")
}

func (m *Model) handleBrowserLoginKey(key string) tea.Cmd {
	if key == "c" {
		return m.copyLoginLink()
	}
	m.login.browser.stop()
	return nil
}

func (m *Model) copyLoginLink() tea.Cmd {
	link := m.login.browser.link
	if link == "" {
		return nil
	}
	epoch := m.switchEpoch
	return func() tea.Msg {
		return loginLinkCopiedMsg{success: clipboard.Copy(link).Success, switchEpoch: epoch}
	}
}

func (m *Model) onBrowserLoginFailed() (tea.Model, tea.Cmd) {
	browser := m.login.browser
	m.login.browser = nil
	if browser.stopped {
		return m, m.offerLoginOnAuthScreen()
	}
	if browser.output.asksTheUser() {
		m.login.running = true
		return m, m.runLoginInTerminal(browser.offer, loginMethodSSO)
	}
	m.login.problem = "Login did not finish."
	if reason := browser.output.fatalReason(); reason != "" {
		m.login.problem = "Login did not finish: " + reason
	}
	m.statusService.Error("Login did not finish")
	return m, m.offerLoginOnAuthScreen()
}

func (browser *browserLogin) screenSections(width int) []string {
	title := lipgloss.NewStyle().Foreground(magentaBright).Bold(true).Render("Waiting for your login in the browser…")
	sections := []string{"", authRequiredBadge(), "", title, "", loginKeyLine("Esc", "cancel")}
	switch {
	case browser.linkShown:
		sections = append(sections, "", statusStyle.Render("Open this link in a browser:"), lipgloss.NewStyle().Width(width).Render(browser.link))
	case browser.linkCopied:
		sections = append(sections, loginKeyLine("c", "link copied"))
	case browser.link != "":
		sections = append(sections, loginKeyLine("c", "copy the link, if no browser opened"))
	}
	return append(sections, "", statusStyle.Render("Server: "+addressOf(browser.offer.server)))
}

func (login *loginState) problemSections(width int) []string {
	if login.problem == "" {
		return nil
	}
	problem := lipgloss.NewStyle().Foreground(outOfSyncColor).Width(width).Render(login.problem)
	return append([]string{""}, strings.Split(problem, "\n")...)
}
