package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

const (
	runningPhase            = "Running"
	terminateRequestTimeout = 30 * time.Second
	maxFailureReasons       = 3
)

func (m *Model) openTerminateForCheckedApps(checked []model.App) tea.Cmd {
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

func (m *Model) openTerminateConfirm(targets []model.AppActionTarget, checkedCount int) {
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: targets, CheckedCount: checkedCount}
	cblog.With("component", "terminate").Debug("Opening terminate confirmation", "app", terminateSubject(targets))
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
	server     *model.Server
	targets    []model.AppActionTarget
	fromChecks bool
	requestSeq int
	epoch      int
}

func (m *Model) terminateOperations(st model.TerminateState) tea.Cmd {
	batch := terminateBatch{
		server:     m.state.Server,
		targets:    st.Targets,
		fromChecks: openedFromChecks(st),
		requestSeq: st.RequestSeq,
		epoch:      m.switchEpoch,
	}
	return batch.run
}

func openedFromChecks(st model.TerminateState) bool {
	return st.CheckedCount > 0
}

func (b terminateBatch) run() tea.Msg {
	msg := model.TerminateCompletedMsg{Targets: b.targets, FromChecks: b.fromChecks, RequestSeq: b.requestSeq, SwitchEpoch: b.epoch}
	for _, target := range b.targets {
		err := b.terminate(target)
		switch {
		case err == nil:
		case api.IsNoOperationInProgress(err):
			msg.AlreadyFinished++
		default:
			msg.Failed = append(msg.Failed, model.TerminateFailure{Target: target, Reason: b.failureReason(err)})
		}
	}
	return msg
}

func (b terminateBatch) failureReason(err error) string {
	if b.fromChecks {
		return extractUserFriendlyError(err)
	}
	return err.Error()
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
	return st != nil && st.Loading && st.RequestSeq == msg.RequestSeq && slices.EqualFunc(st.Targets, msg.Targets, sameActionTarget)
}

func (m *Model) closeSucceededTerminateDialog() {
	if openedFromChecks(*m.state.Modals.Terminate) {
		m.state.Selections.SelectedApps = model.NewStringSet()
	}
	m.closeTerminateModal()
}

func (m *Model) offerRetryOfFailedTerminations(msg model.TerminateCompletedMsg) {
	st := m.state.Modals.Terminate
	st.Loading = false
	st.Error = terminateDialogError(msg)
	st.Targets = make([]model.AppActionTarget, len(msg.Failed))
	for i, failure := range msg.Failed {
		st.Targets[i] = failure.Target
	}
	if openedFromChecks(*st) {
		st.CheckedCount = len(st.Targets)
	}
}

func sameActionTarget(a, b model.AppActionTarget) bool {
	return a.AppName == b.AppName && sameAppNamespace(a.AppNamespace, b.AppNamespace)
}

func terminateStatus(msg model.TerminateCompletedMsg) string {
	switch {
	case len(msg.Failed) > 0 && len(msg.Targets) == 1:
		return fmt.Sprintf("Failed to terminate %s: %s", msg.Failed[0].Target.AppName, msg.Failed[0].Reason)
	case len(msg.Failed) > 0:
		return terminateFailureSummary(msg)
	case len(msg.Targets) == 1 && msg.AlreadyFinished == 1:
		return msg.Targets[0].AppName + " has no running sync any more"
	case len(msg.Targets) == 1:
		return "Terminating operation for " + msg.Targets[0].AppName
	default:
		return terminateCountStatus(len(msg.Targets), msg.AlreadyFinished)
	}
}

func terminateCountStatus(total, alreadyFinished int) string {
	if alreadyFinished == total {
		return fmt.Sprintf("All %d syncs had already finished", total)
	}
	status := fmt.Sprintf("Terminating %d syncs", total-alreadyFinished)
	if total-alreadyFinished == 1 {
		status = "Terminating 1 sync"
	}
	if alreadyFinished > 0 {
		status += fmt.Sprintf(", %d had already finished", alreadyFinished)
	}
	return status
}

func terminateDialogError(msg model.TerminateCompletedMsg) string {
	if len(msg.Targets) == 1 {
		return msg.Failed[0].Reason
	}
	return terminateFailureSummary(msg)
}

func terminateFailureSummary(msg model.TerminateCompletedMsg) string {
	var reasons []string
	for _, failure := range msg.Failed[:min(len(msg.Failed), maxFailureReasons)] {
		reasons = append(reasons, failure.Target.AppName+": "+failure.Reason)
	}
	if unnamed := len(msg.Failed) - len(reasons); unnamed > 0 {
		reasons = append(reasons, fmt.Sprintf("and %d more", unnamed))
	}
	return fmt.Sprintf("Failed to terminate %d/%d applications: %s", len(msg.Failed), len(msg.Targets), strings.Join(reasons, "; "))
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
