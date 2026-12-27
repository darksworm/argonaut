package main

import (
	"encoding/json"
	"slices"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
)

func (m *Model) onWindowSize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.state.Terminal.Rows = msg.Height
	m.state.Terminal.Cols = msg.Width
	if m.treeView != nil {
		m.treeView.SetSize(m.contentInnerWidth(), msg.Height)
	}
	if !m.ready {
		m.ready = true
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Ready"}
		}
	}
	return m, nil
}

func (m *Model) onPaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	if m.state.Mode == model.ModeSearch {
		currentValue := m.inputComponents.GetSearchValue()
		newValue := currentValue + msg.Content
		m.inputComponents.SetSearchValue(newValue)
		m.state.UI.SearchQuery = newValue
		m.state.Navigation.SelectedIdx = m.navigationService.ValidateBounds(
			m.state.Navigation.SelectedIdx,
			len(m.getVisibleItems()),
		)
		return m, nil
	} else if m.state.Mode == model.ModeCommand {
		currentValue := m.inputComponents.GetCommandValue()
		newValue := currentValue + msg.Content
		m.inputComponents.SetCommandValue(newValue)
		m.state.UI.Command = newValue
		m.state.UI.CommandInvalid = false
		return m, nil
	}
	return m, nil
}

func (m *Model) onClearCopiedStatus(msg clearCopiedStatusMsg) (tea.Model, tea.Cmd) {
	m.state.UI.SelectionCopied = false
	return m, nil
}

func (m *Model) onClearFooterNotice(msg clearFooterNoticeMsg) (tea.Model, tea.Cmd) {
	if m.state.UI.FooterNotice == msg.notice {
		m.state.UI.FooterNotice = ""
	}
	return m, nil
}

func (m *Model) onClipboardCopy(msg clipboard.CopyMsg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (m *Model) onResourceTreeStream(msg model.ResourceTreeStreamMsg) (tea.Model, tea.Cmd) {
	cblog.With("component", "ui").Debug("Processing tree stream message", "app", msg.AppName, "hasData", len(msg.TreeJSON) > 0)
	if m.treeShowsNamesakeOf(msg.AppName, msg.AppNamespace) {
		return m, m.consumeTreeEvent()
	}
	var retarget tea.Cmd
	if len(msg.TreeJSON) > 0 && m.treeView != nil && m.state.Navigation.View == model.ViewTree {
		m.applyStreamedTree(msg)
		retarget = m.retargetPaneAfterTreeChange()
	}
	m.treeLoading = false
	return m, tea.Batch(m.consumeTreeEvent(), retarget)
}

func (m *Model) applyStreamedTree(msg model.ResourceTreeStreamMsg) {
	var tree api.ResourceTree
	if err := json.Unmarshal(msg.TreeJSON, &tree); err == nil {
		cblog.With("component", "ui").Debug("Updating tree view", "app", msg.AppName, "nodes", len(tree.Nodes))
		m.treeView.SetAppNamespace(msg.AppName, msg.AppNamespace)
		m.treeView.UpsertAppTree(msg.AppName, &tree)
		if app := m.findAppByNameAndNamespace(msg.AppName, msg.AppNamespace); app != nil {
			m.treeView.SetAppSyncSummary(msg.AppName, app.SyncOp)
		}
	} else {
		cblog.With("component", "ui").Error("Failed to unmarshal tree", "err", err, "app", msg.AppName)
	}
}

func (m *Model) onTreeWatchStarted(msg treeWatchStartedMsg) (tea.Model, tea.Cmd) {
	if msg.cleanup != nil {
		m.treeWatchCleanups = append(m.treeWatchCleanups, msg.cleanup)
		m.statusService.Set("Watching tree…")
	}
	return m, nil
}

func (m *Model) onSpinnerTick(msg spinner.TickMsg) (tea.Model, tea.Cmd) {
	if m.inPager {
		return m, nil
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return m, cmd
}

func (m *Model) onSetView(msg model.SetViewMsg) (tea.Model, tea.Cmd) {
	m.state.Navigation.View = msg.View
	return m, nil
}

func (m *Model) onSetSelectedIdx(msg model.SetSelectedIdxMsg) (tea.Model, tea.Cmd) {
	m.state.Navigation.SelectedIdx = m.navigationService.ValidateBounds(
		msg.SelectedIdx,
		len(m.getVisibleItems()),
	)
	return m, nil
}

func (m *Model) onResetNavigation(msg model.ResetNavigationMsg) (tea.Model, tea.Cmd) {
	m.state.Navigation.SelectedIdx = 0
	if msg.View != nil {
		m.state.Navigation.View = *msg.View
	}
	return m, nil
}

func (m *Model) onSetSelectedApps(msg model.SetSelectedAppsMsg) (tea.Model, tea.Cmd) {
	m.state.Selections.SelectedApps = msg.Apps
	return m, nil
}

func (m *Model) onClearAllSelections(msg model.ClearAllSelectionsMsg) (tea.Model, tea.Cmd) {
	m.state.Selections = *model.NewSelectionState()
	return m, m.maybeRestartWatchForScope()
}

func (m *Model) onSetSearchQuery(msg model.SetSearchQueryMsg) (tea.Model, tea.Cmd) {
	m.state.UI.SearchQuery = msg.Query
	return m, nil
}

func (m *Model) onSetActiveFilter(msg model.SetActiveFilterMsg) (tea.Model, tea.Cmd) {
	m.state.UI.ActiveFilter = msg.Filter
	return m, nil
}

func (m *Model) onSetCommand(msg model.SetCommandMsg) (tea.Model, tea.Cmd) {
	m.state.UI.Command = msg.Command
	return m, nil
}

func (m *Model) onClearFilters(msg model.ClearFiltersMsg) (tea.Model, tea.Cmd) {
	m.state.UI.SearchQuery = ""
	m.state.UI.ActiveFilter = ""
	return m, nil
}

func (m *Model) onSetAPIVersion(msg model.SetAPIVersionMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch || m.state.Server == nil || msg.Server != m.state.Server {
		cblog.With("component", "model").Debug("SetAPIVersionMsg: ignoring stale version",
			"msg_epoch", msg.SwitchEpoch, "current_epoch", m.switchEpoch)
		return m, nil
	}
	m.state.APIVersion = msg.Version
	return m, nil
}

func (m *Model) onSetMode(msg model.SetModeMsg) (tea.Model, tea.Cmd) {
	oldMode := m.state.Mode
	cblog.With("component", "model").Info("SetModeMsg received",
		"old_mode", oldMode,
		"new_mode", msg.Mode)

	if m.loadsBehindUnfinishedInput(msg.Mode) {
		return m, m.loadBehindUnfinishedInput(msg.Mode)
	}

	if m.state.Navigation.View == model.ViewContexts {
		if cmd, handled := m.setModeInContextsPicker(msg.Mode, oldMode); handled {
			return m, cmd
		}
	}

	if msg.Mode == model.ModeLoading && oldMode != model.ModeLoading {
		m.state.Mode = msg.Mode
		cblog.With("component", "model").Info("Triggering initial load for ModeLoading")
		return m, m.startLoadingApplications()
	}

	return m, tea.Batch(m.setModeAndOpenDiff(msg.Mode), m.offerLoginOnAuthScreen())
}

func (m *Model) loadsBehindUnfinishedInput(next model.Mode) bool {
	loadingStartsOrEnds := next == model.ModeLoading || next == model.ModeNormal
	return loadingStartsOrEnds && slices.Contains(modesWithUnfinishedInput, m.state.Mode)
}

func (m *Model) loadBehindUnfinishedInput(next model.Mode) tea.Cmd {
	if next == model.ModeLoading {
		return m.startLoadingApplications()
	}
	return nil
}

func (m *Model) setModeInContextsPicker(mode, oldMode model.Mode) (tea.Cmd, bool) {
	switch mode {
	case model.ModeLoading:
		if oldMode == model.ModeLoading {
			return nil, true
		}
		m.state.Mode = model.ModeLoading
		cblog.With("component", "model").Info("Triggering initial load (suppressed ModeLoading overlay for ViewContexts)")
		return m.startLoadingApplications(), true
	case model.ModeConnectionError, model.ModeAuthRequired, model.ModeError:
		cblog.With("component", "model").Info("Suppressed mode change for ViewContexts",
			"suppressed_mode", mode)
		return nil, true
	}
	return nil, false
}

func (m *Model) setModeAndOpenDiff(mode model.Mode) tea.Cmd {
	m.state.Mode = mode
	if m.state.Diff != nil {
		m.state.Diff.Loading = false
	}

	if mode == model.ModeDiff && m.state.Diff != nil && len(m.state.Diff.Content) > 0 && !m.state.Diff.Loading {
		title := m.state.Diff.Title
		body := strings.Join(m.state.Diff.Content, "\n")
		return m.openDiffPager(title, body)
	}

	return nil
}

func (m *Model) onSetApps(msg model.SetAppsMsg) (tea.Model, tea.Cmd) {
	m.setApps(msg.Apps)
	return m, nil
}

func (m *Model) onSetServer(msg model.SetServerMsg) (tea.Model, tea.Cmd) {
	m.cleanupAppWatcher()
	m.state.Server = msg.Server
	m.state.APIVersion = ""
	return m, tea.Batch(m.startWatchingApplications(), m.fetchAPIVersion())
}
