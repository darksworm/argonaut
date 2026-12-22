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

const (
	runningPhase            = "Running"
	terminateRequestTimeout = 30 * time.Second
)

func (m *Model) openTerminateConfirm(targets []model.AppActionTarget, checkedCount int) {
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: targets, CheckedCount: checkedCount}
	cblog.With("component", "terminate").Debug("Opening terminate confirmation", "app", terminateSubject(targets))
}

func (m *Model) openTerminateForCheckedApps() tea.Cmd {
	checked := m.selectedSyncPolicyApps()
	if name := duplicateAppName(checked); name != "" {
		return m.showFooterNotice("Multiple apps named " + name + " — clear the selection and use that row")
	}
	running := m.appsWithRunningSync(checked)
	if len(running) == 0 {
		return m.showFooterNotice("No running sync in the checked apps")
	}
	m.openTerminateConfirm(running, len(checked))
	return nil
}

func (m *Model) appsWithRunningSync(apps []model.App) []model.AppActionTarget {
	var targets []model.AppActionTarget
	for _, app := range apps {
		if m.newestKnownPhase(app) == runningPhase {
			targets = append(targets, model.AppActionTarget{AppName: app.Name, AppNamespace: app.AppNamespace})
		}
	}
	return targets
}

func (m *Model) newestKnownPhase(app model.App) string {
	if pane := m.state.Events; pane != nil && pane.Details != nil &&
		pane.Target.AppName == app.Name && sameAppNamespace(&pane.Target.AppNamespace, app.AppNamespace) {
		return pane.Details.Phase
	}
	if app.SyncOp == nil {
		return ""
	}
	return app.SyncOp.Phase
}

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
		err := b.terminate(target)
		switch {
		case err == nil:
		case api.IsNoOperationInProgress(err):
			msg.AlreadyFinished++
		default:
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

func terminateQuestion(st *model.TerminateState) (question, subject string) {
	switch count := len(st.Targets); {
	case count == 1:
		return "Terminate the running sync of ", st.Targets[0].AppName
	case count < st.CheckedCount:
		return "Terminate the running syncs of ", fmt.Sprintf("%d of %d applications", count, st.CheckedCount)
	default:
		return "Terminate the running syncs of ", fmt.Sprintf("%d applications", count)
	}
}
