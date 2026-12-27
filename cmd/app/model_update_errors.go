package main

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui"
)

func (m *Model) onStructuredError(msg model.StructuredErrorMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Error != nil {
		m.structuredErrorReport(msg.Error)
	}
	loadingApps := m.state.Mode == model.ModeLoading || m.state.Modals.InitialLoading
	m.structuredErrorClearLoading()
	if opensAuthScreen(msg.Error) {
		m.stopTreeWatch()
		if cmd, renewing := m.renewLogin(tokenRejected(msg.Error)); renewing {
			return m, cmd
		}
	}
	m.structuredErrorSwitchMode(msg.Error, loadingApps)
	return m, m.offerLoginOnAuthScreen()
}

func opensAuthScreen(err *apperrors.ArgonautError) bool {
	return err != nil && (err.Category == apperrors.ErrorAuth || tokenRejected(err))
}

func (m *Model) structuredErrorReport(err *apperrors.ArgonautError) {
	errorMsg := fmt.Sprintf("Error: %s", err.Message)
	if err.UserAction != "" {
		errorMsg += fmt.Sprintf(" - %s", err.UserAction)
	}
	m.statusService.Error(errorMsg)

	cblog.With("component", "tui").Debug("StructuredErrorMsg",
		"category", err.Category, "code", err.Code, "message", err.Message)

	tui.UpdateAppErrorState(m.state, err)
}

func (m *Model) structuredErrorClearLoading() {
	if m.state.Diff != nil {
		m.state.Diff.Loading = false
	}
	if m.state.Modals.ConfirmSyncLoading {
		m.state.Modals.ConfirmSyncLoading = false
		m.state.Modals.ConfirmTarget = nil
		m.state.Mode = model.ModeError
	}
	m.state.Modals.InitialLoading = false
}

func (m *Model) structuredErrorSwitchMode(err *apperrors.ArgonautError, loadingApps bool) {
	if err == nil || m.state.Navigation.View == model.ViewContexts {
		return
	}
	if opensAuthScreen(err) {
		m.state.Mode = model.ModeAuthRequired
	} else if loadingApps {
		m.state.Mode = model.ModeError
	}
	if err.Severity == apperrors.SeverityHigh {
		m.state.Mode = model.ModeError
	}
}

func (m *Model) onApiError(msg model.ApiErrorMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch || m.isHistoryErrorOfAnEarlierRollback(msg) {
		return m, nil
	}
	if m.leftRollbackScreen(msg.SentRollback) && m.rollbackCoversPane() {
		m.apiErrorReport(msg)
		return m, m.reportFailureOfALeftRollback(msg.SentRollback, msg.EffectOnAutoSync)
	}
	m.cleanupAppWatcher()
	if m.state.Mode == model.ModeAuthRequired {
		return m, nil
	}
	m.apiErrorReport(msg)
	m.apiErrorClearLoading()
	m = m.apiErrorLeaveTree()
	if m.apiErrorShownInRollback(msg) {
		return m, nil
	}
	m.apiErrorSetCurrent(msg)
	return m, func() tea.Msg {
		return model.SetModeMsg{Mode: model.ModeError}
	}
}

func (m *Model) isHistoryErrorOfAnEarlierRollback(msg model.ApiErrorMsg) bool {
	return msg.RollbackHistoryOf != nil && msg.RollbackHistoryOf != m.state.Rollback
}

func (m *Model) apiErrorReport(msg model.ApiErrorMsg) {
	fullErrorMsg := fmt.Sprintf("API Error: %s", msg.Message)
	if msg.StatusCode > 0 {
		fullErrorMsg = fmt.Sprintf("API Error (%d): %s", msg.StatusCode, msg.Message)
	}
	m.statusService.Error(fullErrorMsg)
}

func (m *Model) apiErrorClearLoading() {
	if m.state.Diff != nil {
		m.state.Diff.Loading = false
	}
	if m.state.Modals.ConfirmSyncLoading {
		m.state.Modals.ConfirmSyncLoading = false
		m.state.Modals.ConfirmTarget = nil
		if m.state.Mode == model.ModeConfirmSync {
			m.state.Mode = model.ModeNormal
		}
	}
	m.state.Modals.InitialLoading = false
}

func (m *Model) apiErrorLeaveTree() *Model {
	if m.state.Navigation.View == model.ViewTree {
		m = m.cleanupTreeWatchers()
		m.state.Navigation.View = model.ViewApps
	}
	return m
}

func (m *Model) apiErrorShownInRollback(msg model.ApiErrorMsg) bool {
	if m.state.Mode != model.ModeRollback {
		return false
	}
	if m.state.Rollback != nil && !m.state.Rollback.Loading {
		if m.state.Rollback == nil && m.state.Modals.RollbackAppName != nil {
			m.state.Rollback = &model.RollbackState{
				AppName: *m.state.Modals.RollbackAppName,
				Loading: false,
				Error:   msg.Message,
				Mode:    "list",
			}
		} else {
			m.state.Rollback.Loading = false
			m.state.Rollback.Error = msg.Message
		}
		return true
	}
	return false
}

func (m *Model) apiErrorSetCurrent(msg model.ApiErrorMsg) {
	m.state.CurrentError = &model.ApiError{
		Message:    msg.Message,
		StatusCode: msg.StatusCode,
		ErrorCode:  msg.ErrorCode,
		Details:    msg.Details,
		Timestamp:  time.Now().Unix(),
	}
}

func (m *Model) onPauseRendering(msg pauseRenderingMsg) (tea.Model, tea.Cmd) {
	m.inPager = true
	return m, nil
}

func (m *Model) onResumeRendering(msg resumeRenderingMsg) (tea.Model, tea.Cmd) {
	m.inPager = false
	return m, nil
}

func (m *Model) onPagerDone(msg pagerDoneMsg) (tea.Model, tea.Cmd) {
	m.inPager = false

	if m.state.Mode == model.ModeAuthRequired {
		m.reportPagerErrorOnAuthScreen(msg.Err)
		return m, nil
	}
	if msg.Err != nil {
		return m, m.pagerDoneShowError(msg.Err)
	}

	m.state.Mode = model.ModeNormal
	if m.state.Diff != nil {
		m.state.Diff.Loading = false
	}
	if msg.Diff {
		return m, m.maybeOfferDeltaHint()
	}
	return m, nil
}

func (m *Model) reportPagerErrorOnAuthScreen(err error) {
	if err != nil {
		cblog.With("component", "pager").Error("Pager error", "err", err)
		m.statusService.Error("Could not show the logs")
	}
}

func (m *Model) pagerDoneShowError(err error) tea.Cmd {
	cblog.With("component", "pager").Error("Pager error", "err", err)
	m.state.CurrentError = &model.ApiError{
		Message:    "Pager Error: " + err.Error(),
		StatusCode: 0,
		ErrorCode:  1001,
		Details:    "Failed to open text pager",
		Timestamp:  time.Now().Unix(),
	}
	return func() tea.Msg {
		return model.SetModeMsg{Mode: model.ModeError}
	}
}

func (m *Model) onDeltaHintExpired(msg deltaHintExpiredMsg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (m *Model) onK9sDone(msg k9sDoneMsg) (tea.Model, tea.Cmd) {
	m.inPager = false

	if m.state.Mode == model.ModeAuthRequired {
		m.reportK9sErrorOnAuthScreen(msg.Err)
		return m, nil
	}
	if msg.Err != nil {
		cblog.With("component", "k9s").Error("k9s error", "err", msg.Err)
		errStr := msg.Err.Error()
		m.state.Modals.K9sError = &errStr
		m.state.Mode = model.ModeK9sError
		return m, nil
	}
	m.state.Mode = model.ModeNormal
	return m, nil
}

func (m *Model) reportK9sErrorOnAuthScreen(err error) {
	if err != nil {
		cblog.With("component", "k9s").Error("k9s error", "err", err)
		m.statusService.Error("k9s ended with an error")
	}
}

func (m *Model) onAuthError(msg model.AuthErrorMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	m.cleanupAppWatcher()
	m.state.Modals.InitialLoading = false

	if m.answersOpenRollback(msg) {
		m.reportAuthError(msg.Error)
		m.authErrorShowInRollback(msg.Error)
		return m, m.reloadPaneAfterRollback()
	}
	notice := m.reportFailureOfALeftRollback(msg.SentRollback, msg.EffectOnAutoSync)
	if m.renewalWouldInterrupt() {
		msg.SentRollback = nil
		return m, tea.Batch(notice, m.holdAuthError(msg))
	}

	m.reportAuthError(msg.Error)
	m.stopTreeWatch()
	return m, tea.Batch(notice, m.renewLoginOrAsk(tokenRejected(msg.Error)))
}

func (m *Model) reportFailureOfALeftRollback(sent *model.RollbackState, effectOnAutoSync string) tea.Cmd {
	if !m.leftRollbackScreen(sent) {
		return nil
	}
	return m.reportRollbackOfALeftScreen("Rollback failed for " + sentRollbackApp(sent) + effectOnAutoSync)
}

func (m *Model) answersOpenRollback(msg model.AuthErrorMsg) bool {
	return m.state.Mode == model.ModeRollback && msg.AskedRollback != nil && msg.AskedRollback == m.state.Rollback
}

func (m *Model) reportAuthError(err error) {
	m.statusService.Error(err.Error())
	m.err = err
}

func (m *Model) stopTreeWatch() {
	if m.state.Navigation.View == model.ViewTree {
		m.cleanupTreeWatchers()
	}
}

func (m *Model) authErrorShowInRollback(err error) {
	m.state.Rollback.Loading = false
	m.state.Rollback.Error = "Authentication required: " + err.Error()
}

func (m *Model) onNavigationUpdate(msg model.NavigationUpdateMsg) (tea.Model, tea.Cmd) {
	if msg.NewView != nil {
		m.state.Navigation.View = *msg.NewView
	}
	if msg.ScopeClusters != nil {
		m.state.Selections.ScopeClusters = msg.ScopeClusters
	}
	if msg.ScopeNamespaces != nil {
		m.state.Selections.ScopeNamespaces = msg.ScopeNamespaces
	}
	if msg.ScopeProjects != nil {
		m.state.Selections.ScopeProjects = msg.ScopeProjects
	}
	if msg.SelectedApps != nil {
		m.state.Selections.SelectedApps = msg.SelectedApps
	}
	if msg.ShouldResetNavigation {
		m.state.Navigation.SelectedIdx = 0
		m.listNav.Reset()
	}
	return m, m.maybeRestartWatchForScope()
}

func (m *Model) onWatchScopeDebounce(msg watchScopeDebounceMsg) (tea.Model, tea.Cmd) {
	if msg.version != m.scopeVersion {
		return m, nil
	}
	return m, m.restartWatchWithScope()
}
