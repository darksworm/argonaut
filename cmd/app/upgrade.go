package main

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

func (m *Model) handleUpgradeRequest() tea.Cmd {
	cblog.With("component", "upgrade").Info("Upgrade request received")

	if m.state.UI.UpdateInfo == nil {
		cblog.With("component", "upgrade").Debug("No update info available, checking for updates first")
		return m.checkForUpdates()
	}

	if !m.state.UI.UpdateInfo.Available {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "Already running the latest version"}
		}
	}

	m.state.Mode = model.ModeUpgrade
	m.state.Modals.UpgradeSelected = 0
	m.state.Modals.UpgradeLoading = false

	return func() tea.Msg {
		return model.StatusChangeMsg{Status: "Upgrade confirmation"}
	}
}

func (m *Model) checkForUpdates() tea.Cmd {
	return func() tea.Msg {
		logger := cblog.With("component", "update")
		logger.Info("Checking for updates")

		updateInfo, err := m.updateService.CheckForUpdates(appVersion)
		if err != nil {
			logger.Error("Update check failed", "err", err)
			return model.UpdateCheckCompletedMsg{
				UpdateInfo: nil,
				Error:      err,
			}
		}

		logger.Info("Update check completed",
			"available", updateInfo.Available,
			"current", updateInfo.CurrentVersion,
			"latest", updateInfo.LatestVersion,
			"install_method", updateInfo.InstallMethod)

		return model.UpdateCheckCompletedMsg{
			UpdateInfo: updateInfo,
			Error:      nil,
		}
	}
}

func (m *Model) executeUpgrade() tea.Cmd {
	if m.state.UI.UpdateInfo == nil {
		return func() tea.Msg {
			return model.UpgradeCompletedMsg{
				Success: false,
				Error:   fmt.Errorf("no update information available"),
			}
		}
	}

	updateInfo := m.state.UI.UpdateInfo

	return func() tea.Msg {
		logger := cblog.With("component", "upgrade")
		logger.Info("Starting upgrade process",
			"from", updateInfo.CurrentVersion,
			"to", updateInfo.LatestVersion,
			"install_method", updateInfo.InstallMethod)

		if !logUpgradeWarnings(logger, updateInfo.InstallMethod) {
			return model.UpgradeCompletedMsg{
				Success: false,
				Error:   fmt.Errorf("unknown install method: %s", updateInfo.InstallMethod),
			}
		}
		return m.runBinaryUpgrade(logger, updateInfo)
	}
}

func logUpgradeWarnings(logger *cblog.Logger, method model.InstallMethod) bool {
	switch method {
	case model.InstallMethodBrew:
		logger.Warn("User proceeding with binary upgrade on Homebrew installation")
		fallthrough
	case model.InstallMethodAUR:
		logger.Warn("User proceeding with binary upgrade on AUR installation")
		fallthrough
	case model.InstallMethodDocker:
		logger.Warn("User proceeding with binary upgrade on Docker installation")
		fallthrough
	case model.InstallMethodManual:
		return true
	}
	return false
}

func (m *Model) runBinaryUpgrade(logger *cblog.Logger, updateInfo *model.UpdateInfo) model.UpgradeCompletedMsg {
	logger.Info("Performing manual binary upgrade")

	if err := m.updateService.DownloadAndReplace(updateInfo); err != nil {
		logger.Error("Binary upgrade failed", "err", err)
		return model.UpgradeCompletedMsg{
			Success: false,
			Error:   upgradeFailureError(updateInfo.InstallMethod, err),
		}
	}

	logger.Info("Binary upgraded successfully")

	return model.UpgradeCompletedMsg{
		Success: true,
		Error:   nil,
	}
}

func upgradeFailureError(method model.InstallMethod, err error) error {
	switch method {
	case model.InstallMethodBrew:
		return fmt.Errorf("binary upgrade failed: %v\n\nThis may be due to Homebrew file protection.\nRecommended solution: brew upgrade argonaut\n\nOr download manually from:\nhttps://github.com/darksworm/argonaut/releases/latest", err)
	case model.InstallMethodAUR:
		return fmt.Errorf("binary upgrade failed: %v\n\nThis may be due to pacman file protection.\nRecommended solution: yay -Syu argonaut\n\nOr download manually from:\nhttps://github.com/darksworm/argonaut/releases/latest", err)
	case model.InstallMethodDocker:
		return fmt.Errorf("binary upgrade failed: %v\n\nContainer filesystem may be read-only or temporary.\nRecommended solution: docker pull ghcr.io/darksworm/argonaut:latest\n\nOr use a persistent volume mount", err)
	default:
		return fmt.Errorf("automatic upgrade failed: %v\n\nPlease upgrade manually by downloading the latest release from:\nhttps://github.com/darksworm/argonaut/releases/latest\n\nRefer to the installation instructions in the README for your platform", err)
	}
}

func (m *Model) handleUpgradeModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.state.Mode = model.ModeNormal
		return m, nil
	case "left", "h":
		if m.state.Modals.UpgradeSelected > 0 {
			m.state.Modals.UpgradeSelected = 0
		}
		return m, nil
	case "right", "l":
		if m.state.Modals.UpgradeSelected < 1 {
			m.state.Modals.UpgradeSelected = 1
		}
		return m, nil
	case "enter":
		return m.confirmUpgradeSelection()
	case "y":
		return m.startUpgrade()
	case "n":
		m.state.Mode = model.ModeNormal
		return m, nil
	}
	return m, nil
}

func (m *Model) confirmUpgradeSelection() (tea.Model, tea.Cmd) {
	if m.state.Modals.UpgradeSelected == 1 {
		m.state.Mode = model.ModeNormal
		return m, nil
	}
	return m.startUpgrade()
}

func (m *Model) startUpgrade() (tea.Model, tea.Cmd) {
	m.state.Modals.UpgradeLoading = true
	return m, m.executeUpgrade()
}

func (m *Model) handleUpgradeErrorModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter":
		m.state.Mode = model.ModeNormal
		m.state.Modals.UpgradeError = nil
		m.state.Modals.UpgradeLoading = false
		return m, nil
	}
	return m, nil
}

func (m *Model) handleUpgradeSuccessModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter":
		return m, func() tea.Msg { return model.QuitMsg{} }
	}
	return m, nil
}

func (m *Model) initializeUpdateService() {
	config := services.UpdateServiceConfig{
		HTTPClient:       nil,
		GitHubRepo:       "darksworm/argonaut",
		CheckIntervalMin: 60,
	}
	m.updateService = services.NewUpdateService(config)
}

func (m *Model) scheduleInitialUpdateCheck() tea.Cmd {
	if !m.config.IsUpdateCheckEnabled() {
		return nil
	}
	return func() tea.Msg {
		time.Sleep(5 * time.Second)

		logger := cblog.With("component", "update")
		logger.Debug("Performing initial update check")

		updateInfo, err := m.updateService.CheckForUpdates(appVersion)
		if err != nil {
			logger.Debug("Initial update check failed", "err", err)
			return nil
		}

		if updateInfo.Available {
			logger.Info("Update available during initial check",
				"current", updateInfo.CurrentVersion,
				"latest", updateInfo.LatestVersion)
		}

		return model.UpdateCheckCompletedMsg{
			UpdateInfo: updateInfo,
			Error:      nil,
		}
	}
}
