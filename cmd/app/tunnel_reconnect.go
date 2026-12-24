package main

import (
	"fmt"
	"sync"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type tunnelMovedMsg struct{ url string }

type localTunnel struct {
	mu    sync.Mutex
	url   string
	moves chan string
}

func newLocalTunnel() *localTunnel { return &localTunnel{moves: make(chan string, 1)} }

func (tunnel *localTunnel) open(startOnPort func() int) string {
	tunnel.mu.Lock()
	defer tunnel.mu.Unlock()
	tunnel.url = tunnelURLAt(startOnPort())
	return tunnel.url
}

func (tunnel *localTunnel) moveTo(port int) {
	tunnel.mu.Lock()
	defer tunnel.mu.Unlock()
	left := tunnel.url
	tunnel.url = tunnelURLAt(port)
	api.MoveTunnel(left, tunnel.url)
	keepNewest(tunnel.moves, tunnel.url)
}

func keepNewest(moves chan string, url string) {
	select {
	case <-moves:
	default:
	}
	moves <- url
}

func reportTunnelMoves(moves <-chan string, send func(tea.Msg)) {
	for url := range moves {
		send(tunnelMovedMsg{url: url})
	}
}

func tunnelURLAt(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

func (m *Model) onTunnelMoved(msg tunnelMovedMsg) (tea.Model, tea.Cmd) {
	if msg.url == m.login.tunnelURL {
		return m, nil
	}
	cblog.With("component", "app").Info("Port-forward moved", "from", m.login.tunnelURL, "to", msg.url)
	inUse := m.usesTunnel()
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
