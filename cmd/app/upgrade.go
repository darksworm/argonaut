package main

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

// handleUpgradeRequest handles the :upgrade command
func (m *Model) handleUpgradeRequest() tea.Cmd {
	cblog.With("component", "upgrade").Info("Upgrade request received")

	// Check if we have update info
	if m.state.UI.UpdateInfo == nil {
		cblog.With("component", "upgrade").Debug("No update info available, checking for updates first")
		return m.checkForUpdates()
	}

	// If no update is available, inform user
	if !m.state.UI.UpdateInfo.Available {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "Already running the latest version"}
		}
	}

	// Show upgrade confirmation modal
	m.state.Mode = model.ModeUpgrade
	m.state.Modals.UpgradeSelected = 0
	m.state.Modals.UpgradeLoading = false

	return func() tea.Msg {
		return model.StatusChangeMsg{Status: "Upgrade confirmation"}
	}
}

// checkForUpdates initiates a background update check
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

// executeUpgrade performs the actual upgrade process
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

// logUpgradeWarnings warns that a binary upgrade goes over a package manager
// install. It returns false for an install method it does not know.
func logUpgradeWarnings(logger *cblog.Logger, method model.InstallMethod) bool {
	switch method {
	case model.InstallMethodBrew:
		// User chose to proceed despite Homebrew warning - attempt binary upgrade
		logger.Warn("User proceeding with binary upgrade on Homebrew installation")
		fallthrough
	case model.InstallMethodAUR:
		// User chose to proceed despite AUR warning - attempt binary upgrade
		logger.Warn("User proceeding with binary upgrade on AUR installation")
		fallthrough
	case model.InstallMethodDocker:
		// User chose to proceed despite Docker warning - attempt binary upgrade
		logger.Warn("User proceeding with binary upgrade on Docker installation")
		fallthrough
	case model.InstallMethodManual:
		return true
	}
	return false
}

// runBinaryUpgrade replaces the binary through the update service the model
// holds when the upgrade runs.
func (m *Model) runBinaryUpgrade(logger *cblog.Logger, updateInfo *model.UpdateInfo) model.UpgradeCompletedMsg {
	logger.Info("Performing manual binary upgrade")

	if err := m.updateService.DownloadAndReplace(updateInfo); err != nil {
		logger.Error("Binary upgrade failed", "err", err)
		return model.UpgradeCompletedMsg{
			Success: false,
			Error:   upgradeFailureError(updateInfo.InstallMethod, err),
		}
	}

	// Show success message and exit cleanly
	logger.Info("Binary upgraded successfully")

	return model.UpgradeCompletedMsg{
		Success: true,
		Error:   nil,
	}
}

// upgradeFailureError builds a context-aware error message based on install method.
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

// handleUpgradeModeKeys handles input when in upgrade confirmation mode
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
		// Quick yes
		return m.startUpgrade()
	case "n":
		// Quick no
		m.state.Mode = model.ModeNormal
		return m, nil
	}
	return m, nil
}

// confirmUpgradeSelection presses the selected button: Continue starts the
// upgrade, Cancel closes the modal.
func (m *Model) confirmUpgradeSelection() (tea.Model, tea.Cmd) {
	if m.state.Modals.UpgradeSelected == 1 {
		// Cancel
		m.state.Mode = model.ModeNormal
		return m, nil
	}
	return m.startUpgrade()
}

// startUpgrade shows the loading state and starts the upgrade.
func (m *Model) startUpgrade() (tea.Model, tea.Cmd) {
	m.state.Modals.UpgradeLoading = true
	return m, m.executeUpgrade()
}

// handleUpgradeErrorModeKeys handles input when in upgrade error mode
func (m *Model) handleUpgradeErrorModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter":
		// Clear error state and return to normal mode
		m.state.Mode = model.ModeNormal
		m.state.Modals.UpgradeError = nil
		m.state.Modals.UpgradeLoading = false
		return m, nil
	}
	return m, nil
}

// handleUpgradeSuccessModeKeys handles input when in upgrade success mode
func (m *Model) handleUpgradeSuccessModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter":
		// Exit the application after successful upgrade
		return m, func() tea.Msg { return model.QuitMsg{} }
	}
	return m, nil
}

// initializeUpdateService initializes the update service in the model
func (m *Model) initializeUpdateService() {
	config := services.UpdateServiceConfig{
		HTTPClient:       nil, // Use default HTTP client
		GitHubRepo:       "darksworm/argonaut",
		CheckIntervalMin: 60, // Check every hour
	}
	m.updateService = services.NewUpdateService(config)
}

// scheduleInitialUpdateCheck performs an initial update check after app startup
func (m *Model) scheduleInitialUpdateCheck() tea.Cmd {
	if !m.config.IsUpdateCheckEnabled() {
		return nil
	}
	return func() tea.Msg {
		// Wait a bit after app startup to not interfere with initial loading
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
