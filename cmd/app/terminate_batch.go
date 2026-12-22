package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

const terminateRequestTimeout = 30 * time.Second

type errNoServerConfigured struct{}

func (errNoServerConfigured) Error() string { return "No server configured" }

type terminateBatch struct {
	server  *model.Server
	targets []model.AppActionTarget
	epoch   int
}

func (m *Model) terminateOperations(targets []model.AppActionTarget) tea.Cmd {
	batch := terminateBatch{server: m.state.Server, targets: targets, epoch: m.switchEpoch}
	return batch.run
}

func (b terminateBatch) run() tea.Msg {
	msg := model.TerminateCompletedMsg{Targets: b.targets, SwitchEpoch: b.epoch}
	for _, target := range b.targets {
		if err := b.terminate(target); err != nil {
			msg.Failed = append(msg.Failed, model.TerminateFailure{Target: target, Reason: err.Error()})
		}
	}
	return msg
}

func (b terminateBatch) terminate(target model.AppActionTarget) error {
	if b.server == nil {
		return errNoServerConfigured{}
	}
	cblog.With("component", "terminate").Info("Terminating operation", "app", target.AppName)

	ctx, cancel := context.WithTimeout(context.Background(), terminateRequestTimeout)
	defer cancel()

	err := api.NewApplicationService(b.server).TerminateOperation(ctx, target.AppName, target.AppNamespace)
	if err != nil {
		cblog.With("component", "terminate").Error("Terminate failed", "app", target.AppName, "err", err)
	}
	return err
}

func (m *Model) terminateDialogAwaits(msg model.TerminateCompletedMsg) bool {
	st := m.state.Modals.Terminate
	return st != nil && msg.SwitchEpoch == m.switchEpoch && slices.EqualFunc(st.Targets, msg.Targets, sameActionTarget)
}

func sameActionTarget(a, b model.AppActionTarget) bool {
	return a.AppName == b.AppName && sameAppNamespace(a.AppNamespace, b.AppNamespace)
}

func terminateStatus(msg model.TerminateCompletedMsg) string {
	if len(msg.Failed) > 0 {
		return fmt.Sprintf("Failed to terminate %s: %s", msg.Failed[0].Target.AppName, msg.Failed[0].Reason)
	}
	return "Terminating operation for " + terminateSubject(msg.Targets)
}

func terminateSubject(targets []model.AppActionTarget) string {
	if len(targets) == 1 {
		return targets[0].AppName
	}
	return fmt.Sprintf("%d applications", len(targets))
}
