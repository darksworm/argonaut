package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/config"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

type loginState struct {
	clientCert clientCertFiles
	offer      *loginOffer
	running    bool
	browser    *browserLogin
	problem    string
	renewal    renewalStage
	tunnelURL  string

	heldAuthError *model.AuthErrorMsg

	tunnelKubeContext string
	tunnel            *localTunnel
}

type loginOfferMsg struct {
	offer       *loginOffer
	switchEpoch int
}

type loginRecheckedMsg struct {
	offer       *loginOffer
	method      loginMethod
	switchEpoch int
}

type loginFinishedMsg struct {
	err         error
	loggedInTo  model.Server
	switchEpoch int
}

type loginReloadMsg struct {
	result      model.ContextSwitchResultMsg
	switchEpoch int
}

func (m *Model) updateLogin(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case loginOfferMsg:
		return routed(m.onLoginOffer(msg))
	case loginRecheckedMsg:
		return routed(m.onLoginRechecked(msg))
	case loginFinishedMsg:
		return routed(m.onLoginFinished(msg))
	case loginLinkMsg:
		return routed(m.onLoginLink(msg))
	case loginLinkCopiedMsg:
		return routed(m.onLoginLinkCopied(msg))
	case loginReloadMsg:
		return routed(m.onLoginReload(msg))
	case loginRenewalCheckedMsg:
		return routed(m.onLoginRenewalChecked(msg))
	case loginRenewedMsg:
		return routed(m.onLoginRenewed(msg))
	case tunnelMovedMsg:
		return routed(m.onTunnelMoved(msg))
	}
	return m, nil, false
}

func (m *Model) offerLoginOnAuthScreen() tea.Cmd {
	target := m.loginTarget()
	if m.state.Mode != model.ModeAuthRequired || !target.isSet() {
		return nil
	}
	epoch := m.switchEpoch
	return func() tea.Msg {
		return loginOfferMsg{offer: readLoginOffer(target), switchEpoch: epoch}
	}
}

func (m *Model) loginTarget() loginTarget {
	return loginTarget{
		configPath:           m.argoConfigPath,
		contextName:          m.currentContextName,
		portForwardNamespace: m.config.GetPortForwardNamespace(),
		clientCert:           m.login.clientCert,
		running:              m.state.Server,
		tunnelled:            m.usesTunnel(),
		kubeContext:          m.login.tunnelKubeContext,
	}
}

func (m *Model) usesTunnel() bool {
	return m.login.tunnelURL != "" && m.state.Server != nil && m.state.Server.BaseURL == m.login.tunnelURL
}

func (target loginTarget) isSet() bool {
	return target.configPath != "" && target.contextName != ""
}

func readLoginOffer(target loginTarget) *loginOffer {
	cfg := readConfigForArgocd(target)
	if cfg == nil {
		return nil
	}
	return offerLogin(cfg, target)
}

func readConfigForArgocd(target loginTarget) *config.ArgoCLIConfig {
	if _, err := exec.LookPath(argocdBinary); err != nil {
		return nil
	}
	cfg, err := config.ReadCLIConfigFromPath(target.configPath)
	if err != nil {
		return nil
	}
	return cfg
}

func (m *Model) onLoginOffer(msg loginOfferMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch == m.switchEpoch {
		m.login.offer = msg.offer
	}
	return m, nil
}

func (m *Model) startLoginWithKey(key string) tea.Cmd {
	if m.login.offer == nil && key == "enter" {
		return m.offerLoginOnAuthScreen()
	}
	method := m.login.offer.methodForKey(key)
	if method == "" || m.login.running {
		return nil
	}
	m.login.running = true
	m.login.problem = ""
	epoch := m.switchEpoch
	target := m.loginTarget()
	return func() tea.Msg {
		return loginRecheckedMsg{offer: readLoginOffer(target), method: method, switchEpoch: epoch}
	}
}

func (offer *loginOffer) methodForKey(key string) loginMethod {
	if offer == nil {
		return ""
	}
	methodIsUnknown := offer.identity.method == loginMethodUnknown
	switch {
	case key == "enter" && methodIsUnknown:
		return loginMethodPassword
	case key == "enter":
		return offer.identity.method
	case key == "s" && methodIsUnknown:
		return loginMethodSSO
	}
	return ""
}

func (m *Model) onLoginRechecked(msg loginRecheckedMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch {
		return m, nil
	}
	shown := m.login.offer
	m.login.offer = msg.offer
	if !msg.offer.looksLike(shown) {
		m.login.running = false
		return m, nil
	}
	return m, m.runLogin(msg.offer, msg.method)
}

func (offer *loginOffer) looksLike(shown *loginOffer) bool {
	return offer != nil && shown != nil &&
		offer.identity.method == shown.identity.method &&
		addressOf(offer.server) == addressOf(shown.server) &&
		offer.becomesCurrent == shown.becomesCurrent
}

func (m *Model) runLogin(offer *loginOffer, method loginMethod) tea.Cmd {
	if method == loginMethodSSO {
		return m.runLoginInBrowser(offer)
	}
	return m.runLoginInTerminal(offer, method)
}

func (m *Model) runLoginInTerminal(offer *loginOffer, method loginMethod) tea.Cmd {
	epoch := m.switchEpoch
	process := &loginProcess{command: newArgocdCommand(context.Background(), offer.args(method))}
	return tea.Exec(process, func(err error) tea.Msg {
		return loginFinishedMsg{err: err, loggedInTo: offer.server, switchEpoch: epoch}
	})
}

func (m *Model) onLoginFinished(msg loginFinishedMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.err != nil {
		m.login.running = false
		if m.login.browser != nil {
			return m.onBrowserLoginFailed()
		}
		m.statusService.Error("Login did not finish")
		return m, m.offerLoginOnAuthScreen()
	}
	return m, m.readServerAfterLogin(msg.loggedInTo)
}

func (m *Model) readServerAfterLogin(loggedInTo model.Server) tea.Cmd {
	epoch := m.switchEpoch
	target := m.loginTarget()
	return func() tea.Msg {
		result := serverAfterLogin(target)
		if result.Error == nil && !sameArgoCD(*result.Server, loggedInTo) {
			result.Error = fmt.Errorf("context %q points to another server now", target.contextName)
		}
		return loginReloadMsg{result: result, switchEpoch: epoch}
	}
}

func serverAfterLogin(target loginTarget) model.ContextSwitchResultMsg {
	cfg, err := config.ReadCLIConfigFromPath(target.configPath)
	if err != nil {
		return model.ContextSwitchResultMsg{Error: err}
	}
	server, err := target.serverIn(cfg)
	if err != nil {
		return model.ContextSwitchResultMsg{Error: err}
	}
	return model.ContextSwitchResultMsg{Server: server, ContextName: target.contextName, ContextNames: cfg.GetContextNames()}
}

func (m *Model) onLoginReload(msg loginReloadMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.result.Error != nil {
		m.login.running = false
		m.login.browser = nil
		m.statusService.Error("Could not use the new login: " + msg.result.Error.Error())
		return m, m.offerLoginOnAuthScreen()
	}
	return m.handleContextSwitchResult(msg.result)
}

func (login loginState) carriedToNewModel(contextStays bool) loginState {
	carried := loginState{clientCert: login.clientCert, tunnelURL: login.tunnelURL, tunnelKubeContext: login.tunnelKubeContext}
	if contextStays {
		carried.renewal = login.renewal
	}
	return carried
}

func tokenRejected(err error) bool {
	for err != nil {
		var argErr *apperrors.ArgonautError
		if !errors.As(err, &argErr) {
			return false
		}
		if hasHTTPStatusCtx(argErr, http.StatusUnauthorized) {
			return true
		}
		err = argErr.Unwrap()
	}
	return false
}
