package main

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) performContextSwitch(contextName string) tea.Cmd {
	configPath := m.argoConfigPath
	currentCtx := m.currentContextName
	return func() tea.Msg {
		if contextName == currentCtx {
			return model.StatusChangeMsg{Status: "Already on context: " + contextName}
		}
		return resolveSwitchContext(configPath, contextName)
	}
}

func resolveSwitchContext(configPath, contextName string) tea.Msg {
	cfg, err := config.ReadCLIConfigFromPath(configPath)
	if err != nil {
		return model.ContextSwitchResultMsg{Error: err}
	}

	if err := liveSwitchUnsupported(cfg, contextName); err != nil {
		return model.ContextSwitchResultMsg{Error: err}
	}

	server, err := cfg.ToServerConfigForContext(contextName)
	if err != nil {
		return model.ContextSwitchResultMsg{Error: err}
	}

	return model.ContextSwitchResultMsg{
		Server:       server,
		ContextName:  contextName,
		ContextNames: cfg.GetContextNames(),
	}
}

func liveSwitchUnsupported(cfg *config.ArgoCLIConfig, contextName string) error {
	if isPF, pfErr := cfg.IsContextPortForward(contextName); pfErr == nil && isPF {
		return fmt.Errorf("context %q uses port-forward mode, which is not supported for live switching", contextName)
	}
	if isCore, coreErr := cfg.IsContextCore(contextName); coreErr == nil && isCore {
		return fmt.Errorf("context %q uses core mode, which is not supported for live switching", contextName)
	}
	return nil
}

func (m *Model) handleContextSwitchResult(msg model.ContextSwitchResultMsg) (tea.Model, tea.Cmd) {
	if msg.Error != nil {
		m.statusService.Error("Context switch failed: " + msg.Error.Error())
		return m, nil
	}

	cblog.With("component", "context-switch").Info("Switching context",
		"from", m.currentContextName,
		"to", msg.ContextName,
		"server", msg.Server.BaseURL)

	m.cleanupAppWatcher()
	_ = m.cleanupTreeWatchers()
	m.stopRunningSyncReads()

	newM := NewModel(m.config)

	newM.applyThemeToModel()

	m.carryAcrossContextSwitch(newM, msg)

	return newM, newM.contextSwitchLoadCmd()
}

func (m *Model) carryAcrossContextSwitch(newM *Model, msg model.ContextSwitchResultMsg) {
	newM.program = m.program
	newM.state.Terminal = m.state.Terminal
	newM.ready = true
	newM.argoConfigPath = m.argoConfigPath
	newM.currentContextName = msg.ContextName
	newM.state.Server = msg.Server
	newM.state.ContextNames = msg.ContextNames
	newM.switchEpoch = m.switchEpoch + 1
	newM.deltaHintOffered = m.deltaHintOffered
	newM.state.Modals.ConfigLoadWarning = m.state.Modals.ConfigLoadWarning
	m.login.browser.stop()
	newM.login = m.login.carriedToNewModel(msg.ContextName == m.currentContextName)
}

func (m *Model) contextSwitchLoadCmd() tea.Cmd {
	return tea.Batch(
		m.spinner.Tick,
		func() tea.Msg { return model.SetInitialLoadingMsg{Loading: true} },
		m.validateAuthentication(),
		m.fetchAPIVersion(),
	)
}
