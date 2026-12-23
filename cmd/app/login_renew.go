package main

import (
	"context"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const pathOfShippedDex = "/api/dex"

type renewalStage int

const (
	renewalAllowed renewalStage = iota
	renewalChecking
	renewalRunning
	renewalSpent
)

var loginRenewalLimit = func() time.Duration {
	if v := os.Getenv("ARGONAUT_LOGIN_RENEWAL_LIMIT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 15 * time.Second
}()

type loginRenewalCheckedMsg struct {
	args        []string
	switchEpoch int
}

type loginRenewedMsg struct {
	reload      *model.ContextSwitchResultMsg
	switchEpoch int
}

func (m *Model) renewLoginOrAsk(tokenWasRejected bool) tea.Cmd {
	if cmd, renewing := m.renewLogin(tokenWasRejected); renewing {
		return cmd
	}
	return showAuthScreen
}

func showAuthScreen() tea.Msg { return model.SetModeMsg{Mode: model.ModeAuthRequired} }

func (m *Model) renewLogin(tokenWasRejected bool) (tea.Cmd, bool) {
	if m.login.renewal == renewalChecking || m.login.renewal == renewalRunning {
		return nil, true
	}
	if !tokenWasRejected || !m.canRenewLogin() {
		return nil, false
	}
	m.login.renewal = renewalChecking
	return m.checkLoginRenewal(), true
}

func (m *Model) canRenewLogin() bool {
	return m.login.renewal == renewalAllowed &&
		m.state.Server != nil &&
		m.state.Navigation.View != model.ViewContexts &&
		m.loginTarget().isSet()
}

func (m *Model) checkLoginRenewal() tea.Cmd {
	epoch := m.switchEpoch
	target := m.loginTarget()
	return func() tea.Msg {
		msg := loginRenewalCheckedMsg{switchEpoch: epoch}
		if cfg := readConfigForArgocd(target); cfg != nil {
			msg.args = renewalArgs(cfg, target)
		}
		return msg
	}
}

func renewalArgs(cfg *config.ArgoCLIConfig, target loginTarget) []string {
	entries, found := cfg.EntriesForContext(target.contextName)
	if !found || !argocdCanRenew(entries) || !target.stillPointsToRunningServer(cfg) {
		return nil
	}
	args := []string{"account", "get-user-info", "--argocd-context", target.contextName}
	args = append(args, target.destinationArgs(entries.Server)...)
	if !target.tunnelled {
		args = append(args, "--server", entries.Server.Server)
	}
	args = append(args, tlsArgs(entries.Server)...)
	return append(args, target.connectionArgs(entries.Server)...)
}

func argocdCanRenew(entries config.ContextEntries) bool {
	return !entries.Server.Core && entries.User.RefreshToken != "" &&
		argocdSavesTokenWhereContextReadsIt(entries) && refreshIsSafe(entries.User.AuthToken)
}

func refreshIsSafe(token string) bool {
	claims, ok := unverifiedClaims(token)
	comesFromShippedDex := strings.HasSuffix(strings.TrimRight(claims.Issuer, "/"), pathOfShippedDex)
	return ok && !comesFromShippedDex
}

func (target loginTarget) stillPointsToRunningServer(cfg *config.ArgoCLIConfig) bool {
	server, err := target.serverIn(cfg)
	return err == nil && sameConnection(server, target.running)
}

func (m *Model) onLoginRenewalChecked(msg loginRenewalCheckedMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch || m.login.renewal != renewalChecking {
		return m, nil
	}
	if msg.args == nil {
		m.login.renewal = renewalSpent
		return m, showAuthScreen
	}
	m.login.renewal = renewalRunning
	m.state.Mode = model.ModeLoading
	m.treeLoading = false
	return m, m.runLoginRenewal(msg.args)
}

func (m *Model) runLoginRenewal(args []string) tea.Cmd {
	epoch := m.switchEpoch
	target := m.loginTarget()
	return func() tea.Msg {
		runArgocdQuietly(args, loginRenewalLimit)
		result := serverAfterLogin(target)
		if !renewsRunningServer(result, target.running) {
			return loginRenewedMsg{switchEpoch: epoch}
		}
		return loginRenewedMsg{reload: &result, switchEpoch: epoch}
	}
}

func renewsRunningServer(result model.ContextSwitchResultMsg, running *model.Server) bool {
	return result.Error == nil && sameConnection(result.Server, running) &&
		result.Server.Token != running.Token && sameUser(result.Server.Token, running.Token)
}

func sameUser(renewed, expired string) bool {
	renewedClaims, _ := unverifiedClaims(renewed)
	expiredClaims, _ := unverifiedClaims(expired)
	return renewedClaims.Subject != "" && renewedClaims == expiredClaims
}

func runArgocdQuietly(args []string, limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := newArgocdCommand(ctx, args)
	_ = command.Run()
	logArgocdResult(command, "account get-user-info")
}

func (m *Model) onLoginRenewed(msg loginRenewedMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch || m.login.renewal != renewalRunning {
		return m, nil
	}
	m.login.renewal = renewalSpent
	if msg.reload == nil {
		return m, showAuthScreen
	}
	return m.handleContextSwitchResult(*msg.reload)
}

func (login *loginState) allowNextRenewal() {
	if login.renewal == renewalSpent {
		login.renewal = renewalAllowed
	}
}
