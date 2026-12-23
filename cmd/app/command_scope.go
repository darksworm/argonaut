package main

import (
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

// handleCommandPaste handles a paste event from the terminal or OS.
func (m *Model) handleCommandPaste(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cblog.With("component", "command").Info("Paste event detected in command mode")
	cmd := m.inputComponents.UpdateCommandInput(msg)
	m.state.UI.Command = m.inputComponents.GetCommandValue()
	// Clear invalid flag when user pastes (any change resets the warning)
	m.state.UI.CommandInvalid = false
	return m, cmd
}

// closeCommandInput closes the input (Ctrl+C does not quit the app); an
// open rollback session gets the focus back, like search does for diff.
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

// completeCommandInput is tab completion: it accepts the first
// autocomplete suggestion.
func (m *Model) completeCommandInput() (tea.Model, tea.Cmd) {
	query := m.inputComponents.GetCommandValue()
	// The engine reads the query with its ':' prefix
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
	// Move the cursor to the end of the newly-applied text so the
	// user can continue typing immediately (e.g., ":ns <completed>")
	m.inputComponents.commandInput.CursorEnd()
	return m, nil
}

// commandCall is one command line from the command bar, split into parts.
type commandCall struct {
	raw  string
	name string // the command word, lower-cased, with its alias resolved
	arg  string
	// allArgs joins every argument, for commands that take several
	// (like :sort field direction)
	allArgs string
}

// resolveCommandInput reads the command bar on Enter and checks it before
// anything changes. When ok is false Enter stops there: the model stays in
// command mode and stop is the command to return.
func (m *Model) resolveCommandInput() (call commandCall, stop tea.Cmd, ok bool) {
	// If an autocomplete suggestion extends the input, accept it
	// implicitly so Enter completes rather than errors.
	raw := m.commandToRun(strings.TrimSpace(m.inputComponents.GetCommandValue()))
	if raw == "" {
		return call, nil, false
	}
	if !m.validateCommand(raw) {
		// Mark as invalid and stay in command mode
		m.state.UI.CommandInvalid = true
		return call, nil, false
	}
	call = m.parseCommandCall(raw)
	// Pre-validate existence for arg-based commands before blurring input
	if call.arg != "" && !m.commandArgExists(call) {
		return call, commandStatusCmd(unknownArgStatus[call.name] + call.arg), false
	}
	return call, nil, true
}

// parseCommandCall splits a validated, non-empty command line.
func (m *Model) parseCommandCall(raw string) commandCall {
	parts := strings.Fields(raw)
	call := commandCall{raw: raw, name: m.autocompleteEngine.ResolveAlias(strings.ToLower(parts[0]))}
	if len(parts) > 1 {
		call.arg = parts[1]
		call.allArgs = strings.Join(parts[1:], " ")
	}
	return call
}

// unknownArgStatus is the status text for each command whose argument
// commandArgExists checks; the argument follows it.
var unknownArgStatus = map[string]string{
	"cluster":    "Unknown cluster: ",
	"namespace":  "Unknown namespace: ",
	"project":    "Unknown project: ",
	"app":        "Unknown app: ",
	"delete":     "Unknown app: ",
	"syncpolicy": "Unknown app: ",
}

// commandArgExists reports whether the argument names something the
// command can act on. A command whose argument is not checked passes.
func (m *Model) commandArgExists(call commandCall) bool {
	switch call.name {
	case "cluster", "namespace", "project":
		return m.isSuggestedArgument(call.name, call.arg)
	case "app", "delete":
		return m.isAppName(call.arg)
	case "syncpolicy":
		return len(m.syncPolicyCommandMatches(call.arg)) > 0
	}
	return true
}

// commandStatusCmd returns a command that sets the status line.
func commandStatusCmd(status string) tea.Cmd {
	return func() tea.Msg { return model.StatusChangeMsg{Status: status} }
}

// closeCommandBarForRun closes the command bar before a checked command
// runs.
func (m *Model) closeCommandBarForRun() {
	m.inputComponents.BlurInputs()
	m.state.Mode = model.ModeNormal
	m.state.UI.Command = ""
	m.state.UI.CommandInvalid = false
	m.inputComponents.ClearCommandInput()

	// A command is a jump somewhere else — close any open rollback
	// session rather than leaving it dangling under the new view
	m.state.Rollback = nil
	m.state.Modals.RollbackAppName = nil
	m.repointSelectionUnfiltered()
}

// repointSelectionUnfiltered clears the filter and the search for every
// command. SelectedIdx is relative to the filtered list, so re-point it at
// the same item in the unfiltered one — otherwise selection-based commands
// target the wrong app.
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

// runClusterCommand handles ":cluster [name]".
func (m *Model) runClusterCommand(arg string) (tea.Model, tea.Cmd) {
	// Exit deep views and clear lower-level scopes
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Selections.SelectedApps = model.NewStringSet()
	m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
	m = m.safeChangeView(model.ViewClusters)
	if arg == "" {
		m.state.Selections.ScopeClusters = model.NewStringSet()
		m.state.Selections.ScopeNamespaces = model.NewStringSet()
		m.state.Selections.ScopeProjects = model.NewStringSet()
		return m, nil
	}
	name, ok := m.scopeArgName("cluster", arg)
	if !ok {
		return m, commandStatusCmd("Unknown cluster: " + arg)
	}
	m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{name})
	m.state.Selections.ScopeNamespaces = model.NewStringSet()
	m.state.Selections.ScopeProjects = model.NewStringSet()
	m = m.safeChangeView(model.ViewNamespaces)
	return m, nil
}

// scopeArgName returns the name, as the autocomplete engine spells it,
// that arg matches ignoring case among the argument suggestions of kind.
// It returns arg and false when nothing matches.
func (m *Model) scopeArgName(kind, arg string) (string, bool) {
	for _, s := range m.autocompleteEngine.GetArgumentSuggestions(kind, "", m.state) {
		if name := strings.TrimPrefix(s, ":"+kind+" "); strings.EqualFold(name, arg) {
			return name, true
		}
	}
	return arg, false
}

// runNamespaceCommand handles ":namespace [name]".
func (m *Model) runNamespaceCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
	m = m.safeChangeView(model.ViewNamespaces)
	m.state.Selections.SelectedApps = model.NewStringSet()
	if arg == "" {
		m.state.Selections.ScopeNamespaces = model.NewStringSet()
		m.state.Selections.ScopeProjects = model.NewStringSet()
		return m, nil
	}
	name, ok := m.scopeArgName("namespace", arg)
	if !ok {
		return m, commandStatusCmd("Unknown namespace: " + arg)
	}
	m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{name})
	m.state.Selections.ScopeProjects = model.NewStringSet()
	m = m.safeChangeView(model.ViewProjects)
	return m, nil
}

// runProjectCommand handles ":project [name]".
func (m *Model) runProjectCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
	m = m.safeChangeView(model.ViewProjects)
	m.state.Selections.SelectedApps = model.NewStringSet()
	if arg == "" {
		m.state.Selections.ScopeProjects = model.NewStringSet()
		return m, nil
	}
	name, ok := m.scopeArgName("project", arg)
	if !ok {
		return m, commandStatusCmd("Unknown project: " + arg)
	}
	m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{name})
	m = m.safeChangeView(model.ViewApps)
	return m, nil
}

// runAppCommand handles ":app [name]".
func (m *Model) runAppCommand(arg string) (tea.Model, tea.Cmd) {
	m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
	m = m.safeChangeView(model.ViewApps)
	if arg == "" {
		m.state.Selections.SelectedApps = model.NewStringSet()
		return m, nil
	}
	checkKey := arg
	if idx := m.appIndexByName(arg); idx >= 0 {
		m.state.Navigation.SelectedIdx = idx
		checkKey = m.state.Apps[idx].CheckKey()
	}
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{checkKey})
	return m, nil
}

// appIndexByName returns the index in m.state.Apps of the first app with
// exactly this name, or -1.
func (m *Model) appIndexByName(name string) int {
	for i, a := range m.state.Apps {
		if a.Name == name {
			return i
		}
	}
	return -1
}

// runAppSetCommand handles ":appset [name]".
func (m *Model) runAppSetCommand(arg string) (tea.Model, tea.Cmd) {
	m.clearTreeApp()
	m.treeLoading = false
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.SelectedApps = model.NewStringSet()
	if arg == "" {
		// Show ApplicationSets list
		m.state.Selections.ScopeApplicationSets = model.NewStringSet()
		m = m.safeChangeView(model.ViewApplicationSets)
		return m, nil
	}
	name, ok := m.scopeArgName("appset", arg)
	if !ok {
		return m, commandStatusCmd("Unknown ApplicationSet: " + arg)
	}
	// Filter apps by ApplicationSet
	m.state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{name})
	m = m.safeChangeView(model.ViewApps)
	return m, nil
}

// runAllCommand handles ":all": it clears every scope, selection and
// filter.
func (m *Model) runAllCommand() (tea.Model, tea.Cmd) {
	m.state.Selections = *model.NewSelectionState()
	m.state.UI.SearchQuery = ""
	m.state.UI.ActiveFilter = ""
	return m, commandStatusCmd("All filtering cleared.")
}
