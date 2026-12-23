package main

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type tunnelMovedMsg struct{ url string }

func keepNewestPort(ports chan int, port int) {
	select {
	case <-ports:
	default:
	}
	ports <- port
}

func reportTunnelMoves(ports <-chan int, send func(tea.Msg)) {
	for port := range ports {
		send(tunnelMovedMsg{url: tunnelURLAt(port)})
	}
}

func tunnelURLAt(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

func (m *Model) onTunnelMoved(msg tunnelMovedMsg) (tea.Model, tea.Cmd) {
	if msg.url == m.login.tunnelURL {
		return m, nil
	}
	cblog.With("component", "app").Info("Port-forward moved", "from", m.login.tunnelURL, "to", msg.url)
	inUse := m.usesTunnel()
	api.MoveTunnel(m.login.tunnelURL, msg.url)
	m.login.tunnelURL = msg.url
	if !inUse {
		return m, nil
	}
	m.state.Server = serverAt(*m.state.Server, msg.url)
	m.login.forgetRunningRenewal()
	return m.handleContextSwitchResult(model.ContextSwitchResultMsg{
		Server:       m.state.Server,
		ContextName:  m.currentContextName,
		ContextNames: m.state.ContextNames,
	})
}

func serverAt(server model.Server, url string) *model.Server {
	server.BaseURL = url
	return &server
}

func (login *loginState) forgetRunningRenewal() {
	if login.renewal == renewalChecking || login.renewal == renewalRunning {
		login.renewal = renewalAllowed
	}
}
