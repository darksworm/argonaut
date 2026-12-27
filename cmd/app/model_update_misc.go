package main

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) onRollbackHistoryLoaded(msg model.RollbackHistoryLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch || msg.AskedRollback != m.state.Rollback {
		return m, nil
	}
	m.state.Rollback = &model.RollbackState{
		AppName:         msg.AppName,
		AppNamespace:    msg.AppNamespace,
		Rows:            msg.Rows,
		CurrentRevision: msg.CurrentRevision,
		Mode:            "list",
		Watch:           true,
		AutoSyncEnabled: msg.AutoSyncEnabled,
	}

	return m, m.fetchVisibleRollbackMetadata()
}

func (m *Model) onRollbackMetadataLoaded(msg model.RollbackMetadataLoadedMsg) (tea.Model, tea.Cmd) {
	if row := m.rollbackRowForMetadataReply(msg.SwitchEpoch, msg.AppName, msg.Revision, msg.RowIndex); row != nil {
		row.Author = &msg.Metadata.Author
		row.Date = &msg.Metadata.Date
		row.Message = &msg.Metadata.Message
	}
	return m, nil
}

func (m *Model) onRollbackMetadataError(msg model.RollbackMetadataErrorMsg) (tea.Model, tea.Cmd) {
	if row := m.rollbackRowForMetadataReply(msg.SwitchEpoch, msg.AppName, msg.Revision, msg.RowIndex); row != nil {
		row.MetaError = &msg.Error
	}
	return m, nil
}

func (m *Model) onRollbackExecuted(msg model.RollbackExecutedMsg) (tea.Model, tea.Cmd) {
	if m.leftRollbackScreen(msg.SentRollback) {
		return m, m.reportRollbackOfALeftScreen("Rollback initiated for " + sentRollbackApp(msg.SentRollback))
	}
	if msg.Success {
		m.statusService.Set(fmt.Sprintf("Rollback initiated for %s", msg.AppName))
		m.rollbackResultCloseSession()
		if msg.Watch {
			return m, m.rollbackResultWatchTree(msg)
		}
	} else {
		m.statusService.Error(fmt.Sprintf("Rollback failed for %s", msg.AppName))
	}
	return m, nil
}

func (m *Model) leftRollbackScreen(sent *model.RollbackState) bool {
	return sent != nil && sent != m.state.Rollback
}

func (m *Model) reportRollbackOfALeftScreen(status string) tea.Cmd {
	m.statusService.Set(status)
	return m.showFooterNotice(status)
}

func sentRollbackApp(sent *model.RollbackState) string {
	return qualifiedAppName(model.AppActionTarget{AppName: sent.AppName, AppNamespace: sent.AppNamespace})
}

func (m *Model) rollbackResultCloseSession() {
	m.state.Rollback = nil
	m.state.Modals.RollbackAppName = nil
	m.state.Mode = model.ModeNormal
}

func (m *Model) rollbackResultWatchTree(msg model.RollbackExecutedMsg) tea.Cmd {
	cmd := m.switchToAppTreeWatch(msg.AppName, msg.AppNamespace)
	m.rollbackWatchApp = &model.TreeAppInfo{Name: msg.AppName, AppNamespace: msg.AppNamespace}
	return cmd
}

func (m *Model) onAuthValidationResult(msg model.AuthValidationResultMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		cblog.With("component", "model").Debug("AuthValidationResultMsg: ignoring stale epoch",
			"msg_epoch", msg.SwitchEpoch, "current_epoch", m.switchEpoch)
		return m, nil
	}
	if msg.Username != "" {
		m.currentUsername = msg.Username
	}
	if msg.Mode == model.ModeAuthRequired {
		return m, m.renewLoginOrAsk(msg.Rejected)
	}
	return m, func() tea.Msg { return model.SetModeMsg{Mode: msg.Mode} }
}

func (m *Model) onSetInitialLoading(msg model.SetInitialLoadingMsg) (tea.Model, tea.Cmd) {
	cblog.With("component", "model").Info("SetInitialLoadingMsg received", "loading", msg.Loading)
	m.state.Modals.InitialLoading = msg.Loading

	return m, nil
}

func (m *Model) onUpdateCheckCompleted(msg model.UpdateCheckCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.Error != nil {
		cblog.With("component", "update").Error("Update check failed", "err", msg.Error)
		return m, nil
	}
	if msg.UpdateInfo != nil {
		m.updateCheckStore(msg.UpdateInfo)
	}
	return m, nil
}

func (m *Model) updateCheckStore(info *model.UpdateInfo) {
	isNewNotification := m.updateCheckIsNewNotification(info)

	m.state.UI.UpdateInfo = info
	m.state.UI.IsVersionOutdated = info.Available

	if info.Available {
		if isNewNotification && info.NotificationShownAt == nil {
			m.updateCheckStampNotification(info)
		}

		m.state.UI.LatestVersion = &info.LatestVersion
		cblog.With("component", "update").Info("Update available",
			"current", info.CurrentVersion,
			"latest", info.LatestVersion,
			"install_method", info.InstallMethod)
	}
}

func (m *Model) updateCheckIsNewNotification(info *model.UpdateInfo) bool {
	return m.state.UI.UpdateInfo == nil ||
		!m.state.UI.UpdateInfo.Available ||
		m.state.UI.UpdateInfo.LatestVersion != info.LatestVersion
}

func (m *Model) updateCheckStampNotification(info *model.UpdateInfo) {
	now := time.Now()
	info.NotificationShownAt = &now
	m.state.UI.UpdateInfo = info
}

func (m *Model) onUpgradeProgress(msg model.UpgradeProgressMsg) (tea.Model, tea.Cmd) {
	m.statusService.Set(msg.Message)
	return m, nil
}

func (m *Model) onUpgradeCompleted(msg model.UpgradeCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.Success {
		m.upgradeResultShowSuccess()
	} else {
		m.upgradeResultShowError(msg.Error)
	}
	return m, nil
}

func (m *Model) upgradeResultShowSuccess() {
	m.state.Mode = model.ModeUpgradeSuccess
	m.state.Modals.UpgradeLoading = false
}

func (m *Model) upgradeResultShowError(err error) {
	errorMsg := err.Error()
	m.state.Modals.UpgradeError = &errorMsg
	m.state.Mode = model.ModeUpgradeError
	m.state.Modals.UpgradeLoading = false
}

func (m *Model) onChangelogLoaded(msg model.ChangelogLoadedMsg) (tea.Model, tea.Cmd) {
	m.state.Modals.ChangelogLoading = false
	if msg.Error != nil {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{
				Status: "Could not fetch changelog: " + msg.Error.Error(),
			}
		}
	}
	return m, m.changelogReplyOpenPager(msg.Content)
}

func (m *Model) changelogReplyOpenPager(content string) tea.Cmd {
	formatted := FormatChangelog(content)
	return m.openTextPager("Changelog", formatted)
}
