package main

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

var modesWithUnfinishedInput = []model.Mode{
	model.ModeCommand,
	model.ModeSearch,
	model.ModeConfirmSync,
	model.ModeConfirmSyncPolicy,
	model.ModeConfirmTerminate,
	model.ModeConfirmAppDelete,
	model.ModeConfirmResourceDelete,
	model.ModeConfirmResourceSync,
	model.ModeConfirmPrune,
	model.ModeResourceAction,
}

func (m *Model) holdAuthError(msg model.AuthErrorMsg) tea.Cmd {
	if held := m.login.heldAuthError; held == nil || !tokenRejected(held.Error) {
		m.login.heldAuthError = &msg
	}
	if m.rollbackCoversPane() {
		return m.reloadPaneAfterRollback()
	}
	return nil
}

func (m *Model) releaseHeldAuthError() tea.Cmd {
	held := m.login.heldAuthError
	if held == nil || m.renewalWouldInterrupt() {
		return nil
	}
	m.login.heldAuthError = nil
	return func() tea.Msg { return *held }
}

func (m *Model) renewalWouldInterrupt() bool {
	return m.rollbackCoversPane() || slices.Contains(modesWithUnfinishedInput, m.state.Mode)
}
