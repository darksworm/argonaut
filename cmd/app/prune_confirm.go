package main

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

var pruneSyncChanged = model.PruneFailure{
	Reason: "The sync changed while this dialog was open.",
	Advice: "Nothing was confirmed. Check the app and press c again.",
}

var pruneWindowTooSmall = model.PruneFailure{
	Reason: "The window is too small to show what gets deleted.",
	Advice: "Make it larger, then confirm.",
}

func (m *Model) handlePruneConfirm() (tea.Model, tea.Cmd) {
	target, waits := m.pruneWaitTarget()
	if !waits {
		return m, nil
	}
	request := m.newPruneRequest(target)
	m.state.Mode = model.ModeConfirmPrune
	m.state.Modals.PruneConfirm = &model.PruneConfirmState{Target: target, RequestSeq: request.seq, Step: model.PruneDialogLoading}
	return m, request.review
}

func (m *Model) pruneWaitTarget() (target model.AppActionTarget, waits bool) {
	if m.state.Navigation.View == model.ViewTree && m.paneHasDetailsOfTheCursorApp() {
		name, appNamespace, _ := terminateTargetFromPane(m.state.Events)
		return model.AppActionTarget{AppName: name, AppNamespace: appNamespace}, m.state.Events.Details.AwaitingPruneConfirmation
	}
	name, appNamespace, ok := m.terminateTargetCandidate()
	if !ok {
		return model.AppActionTarget{}, false
	}
	target = model.AppActionTarget{AppName: name, AppNamespace: appNamespace}
	for i := range m.state.Apps {
		app := &m.state.Apps[i]
		if app.Name == name && sameAppNamespace(app.AppNamespace, appNamespace) {
			return target, app.SyncOp != nil && app.SyncOp.AwaitingPruneConfirmation
		}
	}
	return target, false
}

type pruneRequest struct {
	server *model.Server
	target model.AppActionTarget
	seq    int
	epoch  int
}

func (m *Model) newPruneRequest(target model.AppActionTarget) pruneRequest {
	m.pruneRequestSeq++
	return pruneRequest{server: m.state.Server, target: target, seq: m.pruneRequestSeq, epoch: m.switchEpoch}
}

func (r pruneRequest) review() tea.Msg {
	msg := model.PruneReviewedMsg{Target: r.target, RequestSeq: r.seq, SwitchEpoch: r.epoch}
	if r.server == nil {
		msg.Failure = pruneReviewFailure(errNoServerConfigured{})
		return msg
	}
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()
	review, err := api.NewApplicationService(r.server).ReviewPrune(ctx, r.target)
	if err != nil {
		msg.Failure = pruneReviewFailure(err)
		return msg
	}
	msg.Review = review
	return msg
}

func (r pruneRequest) confirm(review model.PruneReview) tea.Msg {
	msg := model.PruneConfirmCompletedMsg{Target: r.target, RequestSeq: r.seq, SwitchEpoch: r.epoch}
	if r.server == nil {
		msg.Failure = pruneConfirmFailure(errNoServerConfigured{})
		return msg
	}
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()
	outcome, err := api.NewApplicationService(r.server).ConfirmPrune(ctx, model.PruneApproval{Target: r.target, Review: review})
	msg.Outcome = outcome
	switch {
	case err != nil:
		cblog.With("component", "prune-confirm").Error("Prune not confirmed", "app", r.target.AppName, "err", err)
		msg.Failure = pruneConfirmFailure(err)
	case outcome == model.PruneSyncChanged:
		msg.Failure = pruneSyncChanged
	}
	return msg
}

func pruneReviewFailure(err error) model.PruneFailure {
	return model.PruneFailure{Reason: "Argonaut could not read the app: " + errorSentence(err), Advice: "Nothing was confirmed."}
}

func errorSentence(err error) string {
	return strings.TrimRight(extractUserFriendlyError(err), ".") + "."
}

func pruneConfirmFailure(err error) model.PruneFailure {
	reason := errorSentence(err)
	var write *api.PruneApprovalWriteError
	if !errors.As(err, &write) {
		return model.PruneFailure{Reason: "Not confirmed: " + reason}
	}
	var refusal *apperrors.ArgonautError
	switch {
	case !errors.As(err, &refusal) || pruneWriteMayHaveBeenSaved(refusal):
		return model.PruneFailure{Reason: reason, Advice: "The confirmation may have been saved. It is safe to try again."}
	case refusal.IsCategory(apperrors.ErrorPermission):
		return model.PruneFailure{Reason: "Not confirmed. Argo CD refused: " + reason, Advice: `You need the right "applications, update".`}
	default:
		return model.PruneFailure{Reason: "Not confirmed. Argo CD refused: " + reason}
	}
}

func pruneWriteMayHaveBeenSaved(err *apperrors.ArgonautError) bool {
	return err.IsCategory(apperrors.ErrorTimeout) || err.IsCategory(apperrors.ErrorNetwork) || err.IsCode("SERVER_ERROR")
}

func (m *Model) onPruneReviewed(msg model.PruneReviewedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch || !m.pruneDialogAwaits(msg.Target, msg.RequestSeq) {
		return m, nil
	}
	st := m.state.Modals.PruneConfirm
	if msg.Failure != (model.PruneFailure{}) {
		st.Step, st.Failure = model.PruneDialogStopped, msg.Failure
		return m, nil
	}
	switch msg.Review.Wait {
	case model.PruneWaitOpen:
		st.Step, st.Review = model.PruneDialogReady, msg.Review
		return m, nil
	case model.PruneWaitApproved:
		m.closePruneConfirm()
		return m, m.reportPrune("Prune already confirmed for " + qualifiedAppName(msg.Target))
	default:
		m.closePruneConfirm()
		return m, m.reportPrune(qualifiedAppName(msg.Target) + " no longer waits on prune confirmation")
	}
}

func (m *Model) pruneDialogAwaits(target model.AppActionTarget, requestSeq int) bool {
	st := m.state.Modals.PruneConfirm
	return st != nil && m.state.Mode == model.ModeConfirmPrune && st.RequestSeq == requestSeq && sameActionTarget(st.Target, target)
}

func (m *Model) closePruneConfirm() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.PruneConfirm = nil
}

func (m *Model) reportPrune(status string) tea.Cmd {
	m.statusService.Set(status)
	return m.showFooterNotice(status)
}

func qualifiedAppName(target model.AppActionTarget) string {
	if namespace := appNamespaceOrEmpty(target.AppNamespace); namespace != "" {
		return namespace + "/" + target.AppName
	}
	return target.AppName
}

func (m *Model) onPruneConfirmCompleted(msg model.PruneConfirmCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	awaited := m.pruneDialogAwaits(msg.Target, msg.RequestSeq)
	switch {
	case msg.Outcome != model.PruneConfirmed && awaited:
		m.showPruneFailure(msg)
		return m, nil
	case msg.Outcome != model.PruneConfirmed:
		return m, m.reportPrune(pruneFailureStatus(msg))
	case awaited:
		m.closePruneConfirm()
	}
	report := m.reportPrune("Prune confirmed for " + qualifiedAppName(msg.Target))
	if !m.paneShowsApp(model.App{Name: msg.Target.AppName, AppNamespace: msg.Target.AppNamespace}) {
		return m, report
	}
	return m, tea.Batch(report, m.paneRefreshCmds())
}

func pruneFailureStatus(msg model.PruneConfirmCompletedMsg) string {
	return strings.TrimSpace(qualifiedAppName(msg.Target) + ": " + msg.Failure.Reason + " " + msg.Failure.Advice)
}

func (m *Model) showPruneFailure(msg model.PruneConfirmCompletedMsg) {
	m.statusService.Set(pruneFailureStatus(msg))
	st := m.state.Modals.PruneConfirm
	st.Failure, st.DeleteFocused, st.Step = msg.Failure, false, model.PruneDialogReady
	if msg.Outcome == model.PruneSyncChanged {
		st.Step = model.PruneDialogStopped
	}
}

func (m *Model) handleConfirmPruneKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.state.Modals.PruneConfirm
	key := msg.String()
	switch {
	case st == nil || key == "esc" || key == "q":
		m.closePruneConfirm()
	case st.Step == model.PruneDialogStopped && key == "enter":
		m.closePruneConfirm()
	case st.Step == model.PruneDialogReady:
		return m.handlePruneReviewKey(st, key)
	}
	return m, nil
}

func (m *Model) handlePruneReviewKey(st *model.PruneConfirmState, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "left", "h":
		st.DeleteFocused = true
	case "right", "l":
		st.DeleteFocused = false
	case "tab":
		st.DeleteFocused = !st.DeleteFocused
	case "down", "j":
		st.Scroll = m.pruneDialogLayout(st).scrollDown(st.Scroll)
	case "up", "k":
		st.Scroll = m.pruneDialogLayout(st).scrollUp(st.Scroll)
	case "enter":
		return m, m.pressPruneButton(st)
	}
	return m, nil
}

func (m *Model) pressPruneButton(st *model.PruneConfirmState) tea.Cmd {
	switch {
	case !st.DeleteFocused:
		m.closePruneConfirm()
		return nil
	case !m.wholePruneDialogIsVisible(st):
		st.DeleteFocused, st.Failure = false, pruneWindowTooSmall
		return nil
	}
	return m.confirmReviewedPrune(st)
}

func (m *Model) confirmReviewedPrune(st *model.PruneConfirmState) tea.Cmd {
	request, review := m.newPruneRequest(st.Target), st.Review
	st.RequestSeq, st.Step, st.Failure = request.seq, model.PruneDialogConfirming, model.PruneFailure{}
	return func() tea.Msg { return request.confirm(review) }
}
