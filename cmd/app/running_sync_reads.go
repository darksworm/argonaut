package main

import (
	"context"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
)

const maxRunningSyncReadsAtOnce = 4

type runningSyncReadMsg struct {
	listed      model.App
	syncOp      *model.SyncOpSummary
	switchEpoch int
}

func (m *Model) readRunningSyncs() []tea.Cmd {
	reader := runningSyncReader{
		server: m.state.Server,
		epoch:  m.switchEpoch,
		slots:  make(chan struct{}, maxRunningSyncReadsAtOnce),
	}
	if reader.server == nil {
		return nil
	}
	var reads []tea.Cmd
	for _, app := range m.state.Apps {
		if app.SyncOp != nil && app.SyncOp.Phase == "Running" {
			reads = append(reads, func() tea.Msg { return reader.read(app) })
		}
	}
	return reads
}

type runningSyncReader struct {
	server *model.Server
	epoch  int
	slots  chan struct{}
}

func (r runningSyncReader) read(listed model.App) tea.Msg {
	r.slots <- struct{}{}
	defer func() { <-r.slots }()
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	service := api.NewApplicationService(r.server)
	argoApp, err := service.GetApplication(ctx, listed.Name, listed.AppNamespace)
	if err != nil {
		cblog.With("component", "api_integration").Warn("Could not read a running sync", "app", listed.Name, "err", err)
		return nil
	}
	return runningSyncReadMsg{listed: listed, syncOp: service.ConvertToApp(*argoApp).SyncOp, switchEpoch: r.epoch}
}

func (m *Model) onRunningSyncRead(msg runningSyncReadMsg) (tea.Model, tea.Cmd) {
	if msg.switchEpoch != m.switchEpoch {
		return m, nil
	}
	i := m.watchAppIndex(msg.listed.Name, msg.listed.AppNamespace)
	if i < 0 || m.state.Apps[i].SyncOp != msg.listed.SyncOp {
		return m, nil
	}
	m.state.Apps[i].SyncOp = msg.syncOp
	m.applyBatchTreeStatus(model.AppUpdatedMsg{App: m.state.Apps[i]})
	return m, nil
}
