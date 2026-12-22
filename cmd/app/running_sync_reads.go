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
	m.stopRunningSyncReads()
	running := appsWithRunningSync(m.state.Apps)
	if m.state.Server == nil || len(running) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRunningSyncReads = cancel
	reader := runningSyncReader{
		ctx:    ctx,
		server: m.state.Server,
		epoch:  m.switchEpoch,
		slots:  make(chan struct{}, maxRunningSyncReadsAtOnce),
	}
	reads := make([]tea.Cmd, 0, len(running))
	for _, app := range running {
		reads = append(reads, func() tea.Msg { return reader.read(app) })
	}
	return reads
}

func appsWithRunningSync(apps []model.App) []model.App {
	var running []model.App
	for _, app := range apps {
		if app.SyncOp != nil && app.SyncOp.Phase == "Running" {
			running = append(running, app)
		}
	}
	return running
}

func (m *Model) stopRunningSyncReads() {
	if m.cancelRunningSyncReads != nil {
		m.cancelRunningSyncReads()
		m.cancelRunningSyncReads = nil
	}
}

type runningSyncReader struct {
	ctx    context.Context
	server *model.Server
	epoch  int
	slots  chan struct{}
}

func (r runningSyncReader) read(listed model.App) tea.Msg {
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-r.ctx.Done():
		return nil
	}
	if r.ctx.Err() != nil {
		return nil
	}
	ctx, cancel := appcontext.WithAPITimeout(r.ctx)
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
