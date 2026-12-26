package main

import (
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) handleCommandPaste(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cblog.With("component", "command").Info("Paste event detected in command mode")
	cmd := m.inputComponents.UpdateCommandInput(msg)
	m.state.UI.Command = m.inputComponents.GetCommandValue()
	m.state.UI.CommandInvalid = false
	return m, cmd
}

func (m *Model) closeCommandInput() (tea.Model, tea.Cmd) {
	m.inputComponents.BlurInputs()
	m.inputComponents.ClearCommandInput()
	if m.state.Rollback != nil {
		m.state.Mode = model.ModeRollback
	} else {
		m.state.Mode = model.ModeNormal
	}
	m.state.UI.Command = ""
	m.state.UI.CommandInvalid = false
	return m, nil
}

func (m *Model) completeCommandInput() (tea.Model, tea.Cmd) {
	query := m.inputComponents.GetCommandValue()
	if !strings.HasPrefix(query, ":") {
		query = ":" + query
	}
	suggestions := m.autocompleteEngine.GetCommandAutocomplete(query, m.state)
	if len(suggestions) == 0 {
		return m, nil
	}
	applied := strings.TrimPrefix(suggestions[0], ":")
	m.inputComponents.SetCommandValue(applied)
	m.state.UI.Command = applied
	m.inputComponents.commandInput.CursorEnd()
	return m, nil
}

type commandCall struct {
	raw     string
	name    string
	arg     string
	allArgs string
}

func (m *Model) resolveCommandInput() (call commandCall, ok bool) {
	raw := m.completedCommandInput()
	if raw == "" {
		return call, false
	}
	if !m.validateCommand(raw) {
		m.state.UI.CommandInvalid = true
		return call, false
	}
	return m.parseCommandCall(raw), true
}

func (m *Model) completedCommandInput() string {
	return m.commandToRun(strings.TrimSpace(m.inputComponents.GetCommandValue()))
}

func (m *Model) parseCommandCall(raw string) commandCall {
	parts := strings.Fields(raw)
	call := commandCall{raw: raw, name: m.autocompleteEngine.ResolveAlias(strings.ToLower(parts[0]))}
	if len(parts) > 1 {
		call.arg = parts[1]
		call.allArgs = strings.Join(parts[1:], " ")
	}
	return call
}

func commandStatusCmd(status string) tea.Cmd {
	return func() tea.Msg { return model.StatusChangeMsg{Status: status} }
}

func (m *Model) closeCommandBarForRun() {
	m.inputComponents.BlurInputs()
	m.state.Mode = model.ModeNormal
	m.state.UI.Command = ""
	m.state.UI.CommandInvalid = false
	m.inputComponents.ClearCommandInput()

	m.state.Rollback = nil
	m.state.Modals.RollbackAppName = nil
	m.repointSelectionUnfiltered()
}

func (m *Model) repointSelectionUnfiltered() {
	var selectedItem interface{}
	if items := m.getVisibleItems(); m.state.Navigation.SelectedIdx < len(items) {
		selectedItem = items[m.state.Navigation.SelectedIdx]
	}
	m.state.UI.ActiveFilter = ""
	m.state.UI.SearchQuery = ""
	if selectedItem == nil {
		return
	}
	for i, item := range m.getVisibleItems() {
		if reflect.DeepEqual(item, selectedItem) {
			m.state.Navigation.SelectedIdx = i
			return
		}
	}
}

func (m *Model) runClusterCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Selections.SelectedApps = model.NewStringSet()
	m.state.Navigation.SelectedIdx = 0
	m = m.safeChangeView(model.ViewClusters)
	if arg == "" {
		m.state.Selections.ScopeClusters = model.NewStringSet()
		m.state.Selections.ScopeNamespaces = model.NewStringSet()
		m.state.Selections.ScopeProjects = model.NewStringSet()
		return m, nil
	}
	m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{m.scopeArgName("cluster", arg)})
	m.state.Selections.ScopeNamespaces = model.NewStringSet()
	m.state.Selections.ScopeProjects = model.NewStringSet()
	m = m.safeChangeView(model.ViewNamespaces)
	return m, nil
}

func (m *Model) scopeArgName(kind, arg string) string {
	for _, s := range m.autocompleteEngine.GetArgumentSuggestions(kind, "", m.state) {
		if name := strings.TrimPrefix(s, ":"+kind+" "); strings.EqualFold(name, arg) {
			return name
		}
	}
	return arg
}

func (m *Model) runNamespaceCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0
	m = m.safeChangeView(model.ViewNamespaces)
	m.state.Selections.SelectedApps = model.NewStringSet()
	if arg == "" {
		m.state.Selections.ScopeNamespaces = model.NewStringSet()
		m.state.Selections.ScopeProjects = model.NewStringSet()
		return m, nil
	}
	m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{m.scopeArgName("namespace", arg)})
	m.state.Selections.ScopeProjects = model.NewStringSet()
	m = m.safeChangeView(model.ViewProjects)
	return m, nil
}

func (m *Model) runProjectCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0
	m = m.safeChangeView(model.ViewProjects)
	m.state.Selections.SelectedApps = model.NewStringSet()
	if arg == "" {
		m.state.Selections.ScopeProjects = model.NewStringSet()
		return m, nil
	}
	m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{m.scopeArgName("project", arg)})
	m = m.safeChangeView(model.ViewApps)
	return m, nil
}

func (m *Model) runAppCommand(arg string) (tea.Model, tea.Cmd) {
	if arg != "" {
		return m.showNamedApp(arg)
	}
	m.state.Navigation.SelectedIdx = 0
	m = m.safeChangeView(model.ViewApps)
	m.state.Selections.SelectedApps = model.NewStringSet()
	return m, nil
}

func (m *Model) showNamedApp(arg string) (tea.Model, tea.Cmd) {
	app, refusal := m.appNamedInCommand(arg)
	if refusal != nil {
		return m, refusal
	}
	m = m.safeChangeView(model.ViewApps)
	var restartWatch tea.Cmd
	if m.visibleAppRow(app) < 0 {
		m.state.Selections = *model.NewSelectionState()
		restartWatch = m.maybeRestartWatchForScope()
	}
	m.state.Navigation.SelectedIdx = max(0, m.visibleAppRow(app))
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{app.CheckKey()})
	return m, restartWatch
}

func (m *Model) visibleAppRow(app model.App) int {
	for row, item := range m.getVisibleItemsForCurrentView() {
		if shown, ok := item.(model.App); ok && shown.CheckKey() == app.CheckKey() {
			return row
		}
	}
	return -1
}

func (m *Model) runAppSetCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.SelectedApps = model.NewStringSet()
	if arg == "" {
		m.state.Selections.ScopeApplicationSets = model.NewStringSet()
		m = m.safeChangeView(model.ViewApplicationSets)
		return m, nil
	}
	m.state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{m.scopeArgName("appset", arg)})
	m = m.safeChangeView(model.ViewApps)
	return m, nil
}

func (m *Model) runAllCommand() (tea.Model, tea.Cmd) {
	m.state.Selections = *model.NewSelectionState()
	m.state.UI.SearchQuery = ""
	m.state.UI.ActiveFilter = ""
	return m, commandStatusCmd("All filtering cleared.")
}
