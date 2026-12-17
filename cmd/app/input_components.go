package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

// InputComponentState manages interactive input components
type InputComponentState struct {
	searchInput  textinput.Model
	commandInput textinput.Model
}

// NewInputComponents creates a new input component state
func NewInputComponents() *InputComponentState {
	// Create search input
	searchInput := textinput.New()
	searchInput.Placeholder = "Search..."
	searchInput.CharLimit = 200
	searchInput.SetWidth(50)

	// Create command input
	commandInput := textinput.New()
	commandInput.Placeholder = "Enter command..."
	commandInput.CharLimit = 200
	commandInput.SetWidth(50)

	return &InputComponentState{
		searchInput:  searchInput,
		commandInput: commandInput,
	}
}

// UpdateSearchInput updates the search textinput component
func (ic *InputComponentState) UpdateSearchInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	ic.searchInput, cmd = ic.searchInput.Update(msg)
	return cmd
}

// UpdateCommandInput updates the command textinput component
func (ic *InputComponentState) UpdateCommandInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	ic.commandInput, cmd = ic.commandInput.Update(msg)
	return cmd
}

// FocusSearchInput focuses the search input
func (ic *InputComponentState) FocusSearchInput() {
	ic.searchInput.Focus()
}

// FocusCommandInput focuses the command input
func (ic *InputComponentState) FocusCommandInput() {
	ic.commandInput.Focus()
}

// BlurInputs removes focus from all inputs
func (ic *InputComponentState) BlurInputs() {
	ic.searchInput.Blur()
	ic.commandInput.Blur()
}

// GetSearchValue returns current search input value
func (ic *InputComponentState) GetSearchValue() string {
	return ic.searchInput.Value()
}

// GetCommandValue returns current command input value
func (ic *InputComponentState) GetCommandValue() string {
	return ic.commandInput.Value()
}

// SetSearchValue sets the search input value
func (ic *InputComponentState) SetSearchValue(value string) {
	ic.searchInput.SetValue(value)
}

// SetCommandValue sets the command input value
func (ic *InputComponentState) SetCommandValue(value string) {
	ic.commandInput.SetValue(value)
}

// ClearSearchInput clears the search input
func (ic *InputComponentState) ClearSearchInput() {
	ic.searchInput.SetValue("")
}

// ClearCommandInput clears the command input
func (ic *InputComponentState) ClearCommandInput() {
	ic.commandInput.SetValue("")
}

// Enhanced view functions that use bubbles textinput

// renderEnhancedSearchBar renders an interactive search bar using bubbles textinput
func (m *Model) renderEnhancedSearchBar() string {
	if m.state.Mode != model.ModeSearch {
		return ""
	}

	// Search bar with border (matches SearchBar Box with borderStyle="round" borderColor="yellow")
	searchBarStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(yellowBright).
		PaddingLeft(1).
		PaddingRight(1)

	// Content matching SearchBar layout
	searchLabel := lipgloss.NewStyle().Bold(true).Foreground(cyanBright).Render("Search")

	// Make the OUTER width match the main bordered box outer width (cols-2)
	styleWidth := maxInt(0, m.state.Terminal.Cols-2)
	m.fitSearchInput(styleWidth, lipgloss.Width(searchLabel))

	searchInputView := m.inputComponents.searchInput.View()
	content := fmt.Sprintf("%s %s", searchLabel, searchInputView)

	return searchBarStyle.Width(styleWidth).Render(content)
}

// fitSearchInput makes the search input fill the row after the label, so the
// bar has no trailing help text.
func (m *Model) fitSearchInput(styleWidth, labelWidth int) {
	// Inner content width is then outer - borders(2) - padding(2) = cols-6
	innerWidth := maxInt(0, styleWidth-4)
	baseUsed := labelWidth + 1 /*space*/
	minInput := 5
	inputWidth := maxInt(minInput, innerWidth-baseUsed)
	if inputWidth != m.inputComponents.searchInput.Width() {
		m.inputComponents.searchInput.SetWidth(inputWidth)
	}
}

// renderEnhancedCommandBar renders an interactive command bar using bubbles textinput
func (m *Model) renderEnhancedCommandBar() string {
	if m.state.Mode != model.ModeCommand {
		return ""
	}

	// Command bar with border (matches CommandBar Box with borderStyle="round" borderColor="yellow")
	commandBarStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(yellowBright).
		PaddingLeft(1).
		PaddingRight(1)

	// Compute widths for full-row input (no label, fill full width)
	totalWidth := m.state.Terminal.Cols
	// Match OUTER width of main content border (cols-2); inner width = cols-6
	styleWidth := maxInt(0, totalWidth-2)
	innerWidth := maxInt(0, styleWidth-4)
	minInput := 5
	inputWidth := maxInt(minInput, innerWidth)
	if inputWidth != m.inputComponents.commandInput.Width() {
		m.inputComponents.commandInput.SetWidth(inputWidth)
	}

	// Render with autocomplete suggestions
	commandInputView := m.renderCommandInputWithAutocomplete(inputWidth)
	return commandBarStyle.Width(styleWidth).Render(commandInputView)
}

// validateCommand checks if a command is valid without executing it
func (m *Model) validateCommand(input string) bool {
	if input == "" {
		return true // Empty is neutral, not invalid
	}

	parts := strings.Fields(input)
	if len(parts) == 0 {
		return true
	}

	cmd := strings.ToLower(parts[0])
	canonical := m.autocompleteEngine.ResolveAlias(cmd)
	if m.autocompleteEngine.GetCommandInfo(canonical) == nil {
		return false
	}

	// :events and :delta-hint need their on|off flag
	if (canonical == "events" || canonical == "delta-hint") && len(parts) == 1 {
		return false
	}

	if len(parts) >= 2 {
		return m.validateCommandArgs(canonical, parts)
	}
	return true
}

// validateCommandArgs checks the arguments of a known command. parts holds
// the command word and at least 1 argument.
func (m *Model) validateCommandArgs(canonical string, parts []string) bool {
	arg := parts[1]
	switch canonical {
	case "cluster", "namespace", "project", "appset":
		return m.isSuggestedArgument(canonical, arg)
	case "syncpolicy":
		return len(m.syncPolicyCommandMatches(arg)) > 0
	case "app", "delete", "sync", "diff", "rollback", "resources":
		return m.isAppName(arg)
	case "theme":
		return isThemeName(arg)
	case "sort":
		return isValidSortArgs(parts)
	case "context":
		// Context names are validated at execution time (re-reads config from disk)
		// so any non-empty arg is syntactically valid here
		return true
	case "events":
		return isValidEventsArgs(parts)
	case "delta-hint":
		return len(parts) == 2 && (strings.EqualFold(arg, "on") || strings.EqualFold(arg, "off"))
	}
	return true
}

// isSuggestedArgument reports whether arg, ignoring case, is one of the
// autocomplete engine's argument suggestions for the command.
func (m *Model) isSuggestedArgument(canonical, arg string) bool {
	all := m.autocompleteEngine.GetArgumentSuggestions(canonical, "", m.state)
	for _, s := range all {
		cand := strings.TrimPrefix(s, ":"+canonical+" ")
		if strings.EqualFold(cand, arg) {
			return true
		}
	}
	return false
}

// isAppName reports whether any loaded app has this name, ignoring case.
func (m *Model) isAppName(arg string) bool {
	for _, a := range m.state.Apps {
		if strings.EqualFold(a.Name, arg) {
			return true
		}
	}
	return false
}

// isThemeName reports whether arg names a built-in theme, ignoring case.
func isThemeName(arg string) bool {
	themeNames := theme.GetAvailableThemes()
	for _, themeName := range themeNames {
		if strings.EqualFold(themeName, arg) {
			return true
		}
	}
	return false
}

// isValidSortArgs checks ":sort field direction": both are required and
// nothing may follow, e.g. "sort name asc".
func isValidSortArgs(parts []string) bool {
	if len(parts) != 3 {
		return false
	}
	field := strings.ToLower(parts[1])
	direction := strings.ToLower(parts[2])
	if !model.IsValidSortField(field) {
		return false
	}
	return model.IsValidSortDirection(direction)
}

// isValidEventsArgs checks ":events on|off [always]".
func isValidEventsArgs(parts []string) bool {
	if len(parts) > 3 {
		return false
	}
	if !strings.EqualFold(parts[1], "on") && !strings.EqualFold(parts[1], "off") {
		return false
	}
	if len(parts) == 3 && !strings.EqualFold(parts[2], "always") {
		return false
	}
	return true
}

// renderCommandInputWithAutocomplete renders the command input with dim autocomplete suggestions
func (m *Model) renderCommandInputWithAutocomplete(maxWidth int) string {
	line := commandLine{typed: m.inputComponents.GetCommandValue()}
	line.suggestion = m.firstCommandSuggestion(line.typed)
	line.styled = m.styleCommandInput(line.typed)
	line.hint = line.completionHint()
	line.prompt = m.commandPrompt()

	content := line.prompt + line.styled + line.hint + m.invalidCommandMessage(line, maxWidth)
	if w := lipgloss.Width(content); w < maxWidth {
		content += strings.Repeat(" ", maxWidth-w)
	}
	return content
}

// commandLine holds the typed command text and the parts of the command bar
// rendered from it: prompt, styled input (argument colored), dim hint.
type commandLine struct {
	typed      string // text input value, without the ':'
	suggestion string // first autocomplete suggestion, without the ':'
	prompt     string
	styled     string
	hint       string
}

// firstCommandSuggestion returns the first autocomplete suggestion for the
// typed text, without its ':', or "" when there is none.
func (m *Model) firstCommandSuggestion(typed string) string {
	// Build query for the autocomplete engine. The engine expects a leading ':',
	// but our command mode does not include ':' in the text input; ':' is only
	// used to enter the mode. So prepend it for querying suggestions.
	query := typed
	if !strings.HasPrefix(query, ":") {
		query = ":" + query
	}
	suggestions := m.autocompleteEngine.GetCommandAutocomplete(query, m.state)
	if len(suggestions) == 0 {
		return ""
	}
	return strings.TrimPrefix(suggestions[0], ":")
}

// styleCommandInput colors the first argument of a command that takes one:
// cyan when it is a suggested value, red otherwise.
func (m *Model) styleCommandInput(typed string) string {
	parts := strings.Fields(typed)
	if len(parts) < 2 {
		return typed
	}
	canonical := m.autocompleteEngine.ResolveAlias(strings.ToLower(parts[0]))
	if info := m.autocompleteEngine.GetCommandInfo(canonical); info == nil || !info.TakesArg {
		return typed
	}
	arg := parts[1]
	argStyle := lipgloss.NewStyle().Foreground(outOfSyncColor)
	if m.isSuggestedArgument(canonical, arg) {
		argStyle = lipgloss.NewStyle().Foreground(cyanBright)
	}
	if !strings.Contains(typed, " ") {
		return typed
	}
	rest := ""
	if len(parts) > 2 {
		rest = " " + strings.Join(parts[2:], " ")
	}
	inputText := parts[0] + " " + argStyle.Render(arg) + rest
	// Preserve trailing space if original input had one
	if strings.HasSuffix(typed, " ") && !strings.HasSuffix(inputText, " ") {
		inputText += " "
	}
	return inputText
}

// completionHint is the dim text after the input: the rest of the first
// suggestion, or the on|off flags of :events.
func (l commandLine) completionHint() string {
	hint := l.suggestionSuffix()

	// :events takes a fixed flag; hint both options instead of the first completion,
	// already while the command name itself is still being completed
	parts := strings.Fields(l.typed)
	if len(parts) != 1 {
		return hint
	}
	hasTrailingSpace := strings.HasSuffix(l.typed, " ")
	dimStyle := lipgloss.NewStyle().Foreground(dimColor)
	if hasTrailingSpace && strings.EqualFold(parts[0], "events") {
		return dimStyle.Render("on|off")
	}
	if !hasTrailingSpace && strings.EqualFold(l.suggestion, "events") {
		return dimStyle.Render(l.suggestion[len(l.typed):] + " on|off")
	}
	return hint
}

// suggestionSuffix is the dim rest of the first suggestion when the
// suggestion continues the typed text.
func (l commandLine) suggestionSuffix() string {
	if l.suggestion == "" || len(l.suggestion) <= len(l.typed) {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(l.suggestion), strings.ToLower(l.typed)) {
		return lipgloss.NewStyle().Foreground(dimColor).Render(l.suggestion[len(l.typed):])
	}
	if !strings.HasSuffix(l.typed, " ") {
		return ""
	}
	// If input ends with space, check if suggestion matches input without trailing space
	// This handles cases like input "sort name " matching suggestion "sort name asc"
	inputTrimmed := strings.TrimRight(l.typed, " ")
	if !strings.HasPrefix(strings.ToLower(l.suggestion), strings.ToLower(inputTrimmed)) {
		return ""
	}
	// Get the suffix after the trimmed input, but skip the leading space
	// since we already added a trailing space to inputText
	suffix := strings.TrimPrefix(l.suggestion[len(inputTrimmed):], " ")
	return lipgloss.NewStyle().Foreground(dimColor).Render(suffix)
}

// commandPrompt is a red warning triangle while the command is marked
// invalid, and a dim "> " otherwise.
func (m *Model) commandPrompt() string {
	if m.state.UI.CommandInvalid {
		return lipgloss.NewStyle().Foreground(outOfSyncColor).Render("⚠ ")
	}
	return lipgloss.NewStyle().Foreground(dimColor).Render("> ")
}

// invalidCommandMessage explains the warning prompt when the bar has room.
func (m *Model) invalidCommandMessage(line commandLine, maxWidth int) string {
	if !m.state.UI.CommandInvalid || line.typed == "" {
		return ""
	}
	availableWidth := maxWidth - lipgloss.Width(line.prompt) - lipgloss.Width(line.styled) - lipgloss.Width(line.hint)
	if availableWidth <= 20 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(dimColor).Render(" (unknown command, see :help)")
}

// Enhanced input handling for bubbles integration

// handleEnhancedSearchModeKeys handles input when in search mode with bubbles textinput
func (m *Model) handleEnhancedSearchModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {

	switch msg.String() {
	case "paste":
		// Handle paste event from terminal/OS
		cblog.With("component", "search").Info("Paste event detected in search mode")
		cmd := m.inputComponents.UpdateSearchInput(msg)
		// Sync the search query with the input value
		m.state.UI.SearchQuery = m.inputComponents.GetSearchValue()
		// Clamp selection within new filtered results
		m.state.Navigation.SelectedIdx = m.navigationService.ValidateBounds(
			m.state.Navigation.SelectedIdx,
			len(m.getVisibleItems()),
		)
		return m, cmd
	case "ctrl+c":
		// Treat Ctrl+C as closing the input (do not quit app)
		m.inputComponents.BlurInputs()
		m.inputComponents.ClearSearchInput()
		if m.state.Diff != nil {
			m.state.Mode = model.ModeDiff
		} else {
			m.state.Mode = model.ModeNormal
			m.state.UI.SearchQuery = ""
		}
		return m, nil
	case "up":
		// Navigate results while search is active
		return m.handleNavigationUp()
	case "down":
		// Navigate results while search is active
		return m.handleNavigationDown()
	case "esc":
		// Exit search; if coming from diff mode, return to diff; else normal
		m.inputComponents.BlurInputs()
		m.inputComponents.ClearSearchInput()
		if m.state.Diff != nil {
			m.state.Mode = model.ModeDiff
		} else {
			m.state.Mode = model.ModeNormal
			m.state.UI.SearchQuery = ""
			// Clear tree filter when exiting search mode via Esc
			if m.state.Navigation.View == model.ViewTree && m.treeView != nil {
				m.treeView.ClearFilter()
			}
		}
		return m, nil
	case "enter":
		// Apply search filter and exit search mode or drill down for non-app views
		searchValue := m.inputComponents.GetSearchValue()
		if m.state.Mode == model.ModeDiff {
			// Apply filter to diff view
			if m.state.Diff != nil {
				m.state.Diff.SearchQuery = searchValue
				m.state.Diff.Offset = 0
			}
			m.inputComponents.BlurInputs()
			m.state.Mode = model.ModeDiff
			return m, nil
		} else if m.state.Navigation.View == model.ViewTree {
			// Apply filter to tree view and jump to first match
			m.inputComponents.BlurInputs()
			m.state.Mode = model.ModeNormal
			if m.treeView != nil {
				m.treeView.SetFilter(searchValue)
				if m.treeView.MatchCount() > 0 {
					m.treeView.JumpToFirstMatch()
					m.treeNav.SetCursor(m.treeView.SelectedIndex())
				}
			}
			return m, nil
		} else if m.state.Navigation.View == model.ViewApps {
			// Keep filter applied in apps view
			m.inputComponents.BlurInputs()
			m.state.Mode = model.ModeNormal
			m.state.UI.SearchQuery = searchValue
			m.state.UI.ActiveFilter = searchValue
			m.state.Navigation.SelectedIdx = 0
			return m, nil
		}
		// For other views, drill down using current filtered results
		// Do NOT exit search mode until after drill-down so filtering remains active
		m.state.UI.SearchQuery = searchValue
		// Perform drill-down based on current selection under active search filter
		newModel, cmd := m.handleDrillDown()
		if modelPtr, ok := newModel.(*Model); ok {
			modelPtr.inputComponents.BlurInputs()
			modelPtr.state.Mode = model.ModeNormal
			return modelPtr, cmd
		}
		return newModel, cmd
	default:
		// Let bubbles textinput handle the key
		cmd := m.inputComponents.UpdateSearchInput(msg)
		// Sync the search query with the input value
		m.state.UI.SearchQuery = m.inputComponents.GetSearchValue()

		// Handle real-time filtering for tree view
		if m.state.Navigation.View == model.ViewTree && m.treeView != nil {
			m.treeView.SetFilter(m.state.UI.SearchQuery)
		} else {
			// Clamp selection within new filtered results for list views
			m.state.Navigation.SelectedIdx = m.navigationService.ValidateBounds(
				m.state.Navigation.SelectedIdx,
				len(m.getVisibleItems()),
			)
		}
		return m, cmd
	}
}

// handleEnhancedCommandModeKeys handles input when in command mode with bubbles textinput
func (m *Model) handleEnhancedCommandModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {

	switch msg.String() {
	case "paste":
		// Handle paste event from terminal/OS
		cblog.With("component", "command").Info("Paste event detected in command mode")
		cmd := m.inputComponents.UpdateCommandInput(msg)
		// Sync the command with the input value
		m.state.UI.Command = m.inputComponents.GetCommandValue()
		// Clear invalid flag when user pastes (any change resets the warning)
		m.state.UI.CommandInvalid = false
		return m, cmd
	case "ctrl+c", "esc":
		// Close the input (Ctrl+C does not quit the app); an open rollback
		// session gets the focus back, like search does for diff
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
	case "tab":
		// Tab completion - accept the first autocomplete suggestion
		currentInput := m.inputComponents.GetCommandValue()
		// Build query with ':' prefix for the engine
		query := currentInput
		if !strings.HasPrefix(query, ":") {
			query = ":" + query
		}
		suggestions := m.autocompleteEngine.GetCommandAutocomplete(query, m.state)
		if len(suggestions) > 0 {
			// Apply the suggestion text to the input without the leading ':'
			applied := strings.TrimPrefix(suggestions[0], ":")
			m.inputComponents.SetCommandValue(applied)
			m.state.UI.Command = applied
			// Move the cursor to the end of the newly-applied text so the
			// user can continue typing immediately (e.g., ":ns <completed>")
			m.inputComponents.commandInput.CursorEnd()
		}
		return m, nil
	case "enter":
		// Execute simple navigation commands (clusters/namespaces/projects/apps) with aliases
		// but first, if there's an autocomplete suggestion that extends the input,
		// accept it implicitly so Enter completes rather than errors.
		raw := m.commandToRun(strings.TrimSpace(m.inputComponents.GetCommandValue()))
		if raw == "" {
			return m, nil
		}

		// Validate command before proceeding
		if !m.validateCommand(raw) {
			// Mark as invalid and stay in command mode
			m.state.UI.CommandInvalid = true
			return m, nil
		}

		parts := strings.Fields(raw)
		cmd := strings.ToLower(parts[0])
		arg := ""
		if len(parts) > 1 {
			arg = parts[1]
		}
		// For commands that accept multiple arguments (like :sort field direction),
		// join all arguments after the command
		allArgs := ""
		if len(parts) > 1 {
			allArgs = strings.Join(parts[1:], " ")
		}

		// Pre-validate existence for arg-based commands before blurring input
		existsIn := func(list []string, name string) bool {
			for _, it := range list {
				if strings.EqualFold(it, name) {
					return true
				}
			}
			return false
		}
		canonical := m.autocompleteEngine.ResolveAlias(cmd)
		if arg != "" {
			switch canonical {
			case "cluster":
				all := m.autocompleteEngine.GetArgumentSuggestions("cluster", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":cluster "))
				}
				if !existsIn(names, arg) {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown cluster: " + arg} }
				}
			case "namespace":
				all := m.autocompleteEngine.GetArgumentSuggestions("namespace", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":namespace "))
				}
				if !existsIn(names, arg) {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown namespace: " + arg} }
				}
			case "project":
				all := m.autocompleteEngine.GetArgumentSuggestions("project", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":project "))
				}
				if !existsIn(names, arg) {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown project: " + arg} }
				}
			case "app", "delete":
				ok := false
				for _, a := range m.state.Apps {
					if strings.EqualFold(a.Name, arg) {
						ok = true
						break
					}
				}
				if !ok {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown app: " + arg} }
				}
			case "syncpolicy":
				if len(m.syncPolicyCommandMatches(arg)) == 0 {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown app: " + arg} }
				}
			}
		}

		m.inputComponents.BlurInputs()
		m.state.Mode = model.ModeNormal
		m.state.UI.Command = ""
		m.state.UI.CommandInvalid = false
		m.inputComponents.ClearCommandInput()

		// A command is a jump somewhere else — close any open rollback
		// session rather than leaving it dangling under the new view
		m.state.Rollback = nil
		m.state.Modals.RollbackAppName = nil

		// Clear UI state for all commands. SelectedIdx is relative to the
		// filtered list, so re-point it at the same item in the unfiltered
		// one — otherwise selection-based commands target the wrong app.
		var selectedItem interface{}
		if items := m.getVisibleItems(); m.state.Navigation.SelectedIdx < len(items) {
			selectedItem = items[m.state.Navigation.SelectedIdx]
		}
		m.state.UI.ActiveFilter = ""
		m.state.UI.SearchQuery = ""
		if selectedItem != nil {
			for i, item := range m.getVisibleItems() {
				if reflect.DeepEqual(item, selectedItem) {
					m.state.Navigation.SelectedIdx = i
					break
				}
			}
		}

		// IMPORTANT: When adding new commands here, also add them to pkg/autocomplete/autocomplete.go
		// to ensure they appear in autocomplete and validation works correctly.
		switch canonical {
		case "events":
			return m.handleEventsCommand(allArgs)
		case "delta-hint":
			return m.handleDeltaHintCommand(allArgs)
		case "logs":
			// Open logs using the configured log file (via ARGONAUT_LOG_FILE) with a sensible fallback.
			// Reuse the view helper so behavior matches the Logs view.
			body := m.readLogContent()
			return m, m.openTextPager("Logs", body)
		case "sync":
			// In tree view, sync the selected resource(s); in apps view, sync the app
			if m.state.Navigation.View == model.ViewTree {
				return m.handleResourceSync()
			}
			mdl, cmd := m.handleSyncModal()
			return mdl, cmd
		case "syncpolicy":
			return m.handleSyncPolicyCommand(arg)
		case "terminate":
			return m.handleTerminateOperation()
		case "refresh":
			return m.handleRefreshCommand(arg, false)
		case "refresh!":
			return m.handleRefreshCommand(arg, true)
		case "delete", "del":
			target := arg
			if target == "" {
				// Check if we're in apps view
				if m.state.Navigation.View != model.ViewApps {
					return m, func() tea.Msg {
						return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for deletion"}
					}
				}

				// Use the same logic as handleAppDelete() - check for multi-selection first
				if len(m.state.Selections.SelectedApps) == 0 {
					// No apps selected, use current cursor position
					items := m.getVisibleItemsForCurrentView()
					if len(items) > 0 && m.state.Navigation.SelectedIdx < len(items) {
						if app, ok := items[m.state.Navigation.SelectedIdx].(model.App); ok {
							target = app.Name
						}
					}
					if target == "" {
						return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for deletion"} }
					}

					// Find the app object to get namespace
					var targetApp *model.App
					for _, app := range m.state.Apps {
						if strings.EqualFold(app.Name, target) {
							targetApp = &app
							break
						}
					}
					if targetApp == nil {
						return m, func() tea.Msg { return model.StatusChangeMsg{Status: "App not found: " + target} }
					}

					// Single app deletion
					cblog.With("component", "app-delete").Debug(":delete command invoked", "app", target)
					m.state.Mode = model.ModeConfirmAppDelete
					m.state.Modals.DeleteAppName = &target
					m.state.Modals.DeleteAppNamespace = targetApp.Namespace
					m.state.Modals.DeleteConfirmationKey = ""
					m.state.Modals.DeleteError = nil
					m.state.Modals.DeleteLoading = false
					m.state.Modals.DeleteCascade = true // Default to cascade
					m.state.Modals.DeletePropagationPolicy = "foreground"
					return m, nil
				} else {
					// Multiple apps selected - use multi-delete logic
					cblog.With("component", "app-delete").Debug(":delete command invoked for multi-selection", "count", len(m.state.Selections.SelectedApps))
					multiTarget := "__MULTI__"
					m.state.Mode = model.ModeConfirmAppDelete
					m.state.Modals.DeleteAppName = &multiTarget
					m.state.Modals.DeleteAppNamespace = nil // Not applicable for multi-delete
					m.state.Modals.DeleteConfirmationKey = ""
					m.state.Modals.DeleteError = nil
					m.state.Modals.DeleteLoading = false
					m.state.Modals.DeleteCascade = true // Default to cascade
					m.state.Modals.DeletePropagationPolicy = "foreground"
					return m, nil
				}
			} else {
				// Specific app name provided as argument
				// Find the app object to get namespace
				var targetApp *model.App
				for _, app := range m.state.Apps {
					if strings.EqualFold(app.Name, target) {
						targetApp = &app
						break
					}
				}
				if targetApp == nil {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "App not found: " + target} }
				}

				// Single app deletion
				cblog.With("component", "app-delete").Debug(":delete command invoked", "app", target)
				m.state.Mode = model.ModeConfirmAppDelete
				m.state.Modals.DeleteAppName = &target
				m.state.Modals.DeleteAppNamespace = targetApp.Namespace
				m.state.Modals.DeleteConfirmationKey = ""
				m.state.Modals.DeleteError = nil
				m.state.Modals.DeleteLoading = false
				m.state.Modals.DeleteCascade = true // Default to cascade
				m.state.Modals.DeletePropagationPolicy = "foreground"
				return m, nil
			}
		case "rollback":
			target := arg
			var targetNamespace *string
			if target == "" {
				switch {
				case len(m.state.Selections.SelectedApps) > 1:
					// Rollback is single-app; several selected apps have
					// no unambiguous target
					return m, m.showFooterNotice("Rollback works on one app at a time — clear the selection first")
				case m.state.Navigation.View == model.ViewApps:
					items := m.getVisibleItemsForCurrentView()
					if len(items) > 0 && m.state.Navigation.SelectedIdx < len(items) {
						if app, ok := items[m.state.Navigation.SelectedIdx].(model.App); ok {
							target = app.Name
							targetNamespace = app.AppNamespace
						}
					}
				case m.state.Navigation.View == model.ViewTree && m.state.UI.TreeApp != nil:
					// The tree shows exactly one app — roll that one back
					target = m.state.UI.TreeApp.Name
					targetNamespace = m.state.UI.TreeApp.AppNamespace
				default:
					return m, func() tea.Msg {
						return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for rollback"}
					}
				}
			}
			if target == "" {
				return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for rollback"} }
			}

			// Use the same rollback logic as the R key
			cblog.With("component", "rollback").Debug(":rollback command invoked", "app", target)
			m.state.Modals.RollbackAppName = &target
			m.state.Mode = model.ModeRollback

			// Initialize rollback state with loading
			m.state.Rollback = &model.RollbackState{
				AppName:      target,
				AppNamespace: targetNamespace,
				Loading:      true,
				Mode:         "list",
			}

			// Start loading rollback history using the same function as R key
			return m, m.startRollbackSession(target, targetNamespace)
		case "resources", "res", "r":
			target := arg
			var selectedApp *model.App

			// If no explicit target provided, check for multiple selections first (like 'r' key does)
			if target == "" {
				sel := m.state.Selections.SelectedApps
				names := make([]string, 0, len(sel))
				for name, ok := range sel {
					if ok {
						names = append(names, name)
					}
				}

				if len(names) > 1 {
					// Clean up any existing tree watchers before starting new ones
					m.cleanupTreeWatchers()
					// Multiple apps selected - open multi tree view with live updates
					m.treeView = m.newTreeView()
					m.treeNav.Reset() // Reset scroll position
					m.state.SaveNavigationState()
					m.state.Navigation.View = model.ViewTree
					m.clearTreeApp()
					m.treeLoading = true
					var cmds []tea.Cmd
					for _, n := range names {
						var appObj *model.App
						for i := range m.state.Apps {
							if m.state.Apps[i].Name == n {
								appObj = &m.state.Apps[i]
								break
							}
						}
						if appObj == nil {
							tmp := model.App{Name: n}
							appObj = &tmp
						}
						cmds = append(cmds, m.startLoadingResourceTree(*appObj))
						cmds = append(cmds, m.startWatchingResourceTree(*appObj))
					}
					cmds = append(cmds, m.consumeTreeEvent())
					return m, tea.Batch(cmds...)
				} else if len(names) == 1 {
					// Single app selected via checkbox
					target = names[0]
				} else {
					// No apps selected via checkbox, try cursor position
					if m.state.Navigation.View == model.ViewApps {
						items := m.getVisibleItemsForCurrentView()
						if len(items) > 0 && m.state.Navigation.SelectedIdx < len(items) {
							if app, ok := items[m.state.Navigation.SelectedIdx].(model.App); ok {
								target = app.Name
								selectedApp = &app // preserve full app; avoids name-only re-lookup below
							}
						}
					} else {
						return m, func() tea.Msg {
							return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for resources"}
						}
					}
				}
			}

			if target == "" {
				return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for resources"} }
			}
			// Single app: open tree view with watch (reset tree view)
			m.treeView = m.newTreeView()
			m.treeNav.Reset() // Reset scroll position
			m.state.SaveNavigationState()
			// selectedApp may already be set by the cursor-position path above.
			// Fall back to name-only lookup when target came from a text argument or checkbox.
			if selectedApp == nil {
				for i := range m.state.Apps {
					if m.state.Apps[i].Name == target {
						selectedApp = &m.state.Apps[i]
						break
					}
				}
			}
			if selectedApp == nil {
				selectedApp = &model.App{Name: target}
			}
			// Clean up any existing tree watchers before starting new one
			m.cleanupTreeWatchers()
			m.state.Navigation.View = model.ViewTree
			m.setTreeApp(*selectedApp)
			m.treeLoading = true
			return m, tea.Batch(m.startLoadingResourceTree(*selectedApp), m.startWatchingResourceTree(*selectedApp), m.consumeTreeEvent())
		case "all":
			m.state.Selections = *model.NewSelectionState()
			m.state.UI.SearchQuery = ""
			m.state.UI.ActiveFilter = ""
			return m, func() tea.Msg { return model.StatusChangeMsg{Status: "All filtering cleared."} }
		case "up":
			return m.handleEscape()
		case "diff":
			// :diff [app]
			target := arg
			var targetNamespace *string
			if target == "" {
				// In tree/resources view, use handleResourceDiff for the selected resource
				if m.state.Navigation.View == model.ViewTree {
					return m.handleResourceDiff()
				}
				// In apps view, get current selection
				if m.state.Navigation.View == model.ViewApps {
					items := m.getVisibleItemsForCurrentView()
					if len(items) > 0 && m.state.Navigation.SelectedIdx < len(items) {
						if app, ok := items[m.state.Navigation.SelectedIdx].(model.App); ok {
							target = app.Name
							targetNamespace = app.AppNamespace
						}
					}
				} else {
					return m, func() tea.Msg {
						return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for diff"}
					}
				}
			} else {
				// User typed an app name — look up namespace best-effort
				if found := m.findAppByNameAndNamespace(target, ""); found != nil {
					targetNamespace = found.AppNamespace
				}
			}
			if target == "" {
				return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for diff"} }
			}
			// Initialize diff state with loading
			if m.state.Diff == nil {
				m.state.Diff = &model.DiffState{}
			}
			m.state.Diff.Loading = true
			return m, m.startDiffSession(target, targetNamespace)
		case "cluster", "clusters", "cls":
			// Exit deep views and clear lower-level scopes
			m.clearTreeApp()
			m.treeLoading = false
			m.state.Selections.SelectedApps = model.NewStringSet()
			m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
			m = m.safeChangeView(model.ViewClusters)
			if arg != "" {
				// Validate cluster exists
				all := m.autocompleteEngine.GetArgumentSuggestions("cluster", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":cluster "))
				}
				matched := false
				for _, n := range names {
					if strings.EqualFold(n, arg) {
						arg = n
						matched = true
						break
					}
				}
				if !matched {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown cluster: " + arg} }
				}
				m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{arg})
				m.state.Selections.ScopeNamespaces = model.NewStringSet()
				m.state.Selections.ScopeProjects = model.NewStringSet()
				m = m.safeChangeView(model.ViewNamespaces)
			} else {
				m.state.Selections.ScopeClusters = model.NewStringSet()
				m.state.Selections.ScopeNamespaces = model.NewStringSet()
				m.state.Selections.ScopeProjects = model.NewStringSet()
			}
			return m, nil
		case "namespace", "namespaces", "ns":
			m.clearTreeApp()
			m.treeLoading = false
			m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
			m = m.safeChangeView(model.ViewNamespaces)
			m.state.Selections.SelectedApps = model.NewStringSet()
			if arg != "" {
				all := m.autocompleteEngine.GetArgumentSuggestions("namespace", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":namespace "))
				}
				matched := false
				for _, n := range names {
					if strings.EqualFold(n, arg) {
						arg = n
						matched = true
						break
					}
				}
				if !matched {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown namespace: " + arg} }
				}
				m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{arg})
				m.state.Selections.ScopeProjects = model.NewStringSet()
				m = m.safeChangeView(model.ViewProjects)
			} else {
				m.state.Selections.ScopeNamespaces = model.NewStringSet()
				m.state.Selections.ScopeProjects = model.NewStringSet()
			}
			return m, nil
		case "project", "projects", "proj":
			m.clearTreeApp()
			m.treeLoading = false
			m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
			m = m.safeChangeView(model.ViewProjects)
			m.state.Selections.SelectedApps = model.NewStringSet()
			if arg != "" {
				all := m.autocompleteEngine.GetArgumentSuggestions("project", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":project "))
				}
				matched := false
				for _, n := range names {
					if strings.EqualFold(n, arg) {
						arg = n
						matched = true
						break
					}
				}
				if !matched {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown project: " + arg} }
				}
				m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{arg})
				m = m.safeChangeView(model.ViewApps)
			} else {
				m.state.Selections.ScopeProjects = model.NewStringSet()
			}
			return m, nil
		case "app", "apps":
			m.state.Navigation.SelectedIdx = 0 // Reset navigation for view change
			m = m.safeChangeView(model.ViewApps)
			if arg != "" {
				// Select the app and move cursor to it if found
				m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{arg})
				idx := -1
				for i, a := range m.state.Apps {
					if a.Name == arg {
						idx = i
						break
					}
				}
				if idx >= 0 {
					m.state.Navigation.SelectedIdx = idx
				}
			} else {
				m.state.Selections.SelectedApps = model.NewStringSet()
			}
			return m, nil
		case "appset", "appsets", "applicationset", "applicationsets", "as":
			m.clearTreeApp()
			m.treeLoading = false
			m.state.Navigation.SelectedIdx = 0
			m.state.Selections.SelectedApps = model.NewStringSet()
			if arg != "" {
				// Validate ApplicationSet exists
				all := m.autocompleteEngine.GetArgumentSuggestions("appset", "", m.state)
				names := make([]string, 0, len(all))
				for _, s := range all {
					names = append(names, strings.TrimPrefix(s, ":appset "))
				}
				matched := false
				for _, n := range names {
					if strings.EqualFold(n, arg) {
						arg = n
						matched = true
						break
					}
				}
				if !matched {
					return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown ApplicationSet: " + arg} }
				}
				// Filter apps by ApplicationSet
				m.state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{arg})
				m = m.safeChangeView(model.ViewApps)
			} else {
				// Show ApplicationSets list
				m.state.Selections.ScopeApplicationSets = model.NewStringSet()
				m = m.safeChangeView(model.ViewApplicationSets)
			}
			return m, nil
		case "help":
			return m.handleShowHelp()
		case "theme":
			return m.handleThemeCommand(arg)
		case "sort":
			return m.handleSortCommand(allArgs)
		case "quit", "q", "q!", "wq", "wq!", "exit":
			// Exit the application
			return m, func() tea.Msg { return model.QuitMsg{} }
		case "upgrade", "update":
			// Trigger upgrade process
			return m, func() tea.Msg { return model.UpgradeRequestedMsg{} }
		case "changelog", "whatsnew", "news":
			// Fetch and display changelog
			m.state.Modals.ChangelogLoading = true
			return m, m.fetchChangelog()
		case "context", "contexts", "argocd", "ctx":
			m.clearTreeApp()
			m.treeLoading = false
			m.state.Navigation.SelectedIdx = 0
			if arg != "" {
				return m, m.performContextSwitch(arg)
			}
			m = m.safeChangeView(model.ViewContexts)
			return m, nil
		default:
			// Unknown: set status for feedback
			return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Unknown command: " + raw} }
		}
	default:
		// Let bubbles textinput handle the key
		cmd := m.inputComponents.UpdateCommandInput(msg)
		// Sync the command with the input value
		m.state.UI.Command = m.inputComponents.GetCommandValue()
		// Clear invalid flag when user types (any change resets the warning)
		m.state.UI.CommandInvalid = false
		return m, cmd
	}
}

// Enhanced mode entry handlers that activate bubbles inputs

// handleEnhancedEnterSearchMode switches to search mode and activates textinput
func (m *Model) handleEnhancedEnterSearchMode() (tea.Model, tea.Cmd) {
	m.state.Mode = model.ModeSearch
	m.state.UI.SearchQuery = ""
	m.inputComponents.ClearSearchInput()
	m.inputComponents.FocusSearchInput()
	return m, nil
}

// commandToRun returns the command Enter runs for the typed input. It takes
// the first autocomplete suggestion when that continues the input, so Enter
// finishes a partly typed word. It never adds an argument to a command that
// is already valid: ":events off" must not run as ":events off always".
func (m *Model) commandToRun(typed string) string {
	query := typed
	if !strings.HasPrefix(query, ":") {
		query = ":" + query
	}
	sugg := m.autocompleteEngine.GetCommandAutocomplete(query, m.state)
	if len(sugg) == 0 {
		return typed
	}
	applied := strings.TrimPrefix(sugg[0], ":")
	if !strings.HasPrefix(strings.ToLower(applied), strings.ToLower(typed)) {
		return typed
	}
	addsArgument := typed != "" && len(strings.Fields(applied)) > len(strings.Fields(typed))
	if addsArgument && m.validateCommand(typed) {
		return typed
	}
	return applied
}

// handleEnhancedEnterCommandMode switches to command mode and activates textinput
func (m *Model) handleEnhancedEnterCommandMode() (tea.Model, tea.Cmd) {
	m.state.Mode = model.ModeCommand
	m.state.UI.Command = ""
	m.state.UI.CommandInvalid = false
	m.inputComponents.ClearCommandInput()
	m.inputComponents.FocusCommandInput()
	return m, nil
}

// handleEventsCommand applies ":events on|off [always]": whether the pane
// opens by itself in the tree view. The choice lives for this session;
// "always" also writes it to the config file.
func (m *Model) handleEventsCommand(args string) (tea.Model, tea.Cmd) {
	fields := strings.Fields(strings.ToLower(args))
	switch strings.Join(fields, " ") {
	case "on", "off", "on always", "off always":
	default:
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Usage: :events on|off [always]"}
		}
	}
	on := fields[0] == "on"
	m.eventsAutoOpenOverride = &on

	status := "Events pane " + fields[0]
	var statusCmd tea.Cmd
	if len(fields) == 2 {
		err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) { c.Events.AutoOpen = &on })
		switch {
		case errors.Is(err, config.ErrUnreadableConfig):
			cblog.Warn("Could not read config, not saving", "err", err)
			statusCmd = m.showFooterNotice(unreadableConfigNotice("events pane " + fields[0]))
		case err != nil:
			return m, func() tea.Msg {
				return model.StatusChangeMsg{Status: "Could not save config: " + err.Error()}
			}
		default:
			status += " (saved to config)"
		}
	}
	if statusCmd == nil {
		statusCmd = func() tea.Msg { return model.StatusChangeMsg{Status: status} }
	}
	if !on {
		m.closePane()
		return m, statusCmd
	}
	if m.canAutoOpenPane() {
		_, openCmd := m.handleShowEvents()
		return m, tea.Batch(openCmd, statusCmd)
	}
	return m, statusCmd
}

// handleThemeCommand handles the :theme command for switching UI themes
func (m *Model) handleThemeCommand(arg string) (*Model, tea.Cmd) {
	// Load current config for both selection and application paths
	argonautConfig, err := config.LoadArgonautConfig()
	if err != nil {
		cblog.Warn("Could not load config, using defaults", "err", err)
		argonautConfig = config.GetDefaultConfig()
	}

	// Build theme options
	m.themeOptions = buildThemeOptions()

	if arg == "" {
		// Clear command input state first
		m.inputComponents.BlurInputs()
		m.inputComponents.ClearCommandInput()
		m.state.UI.Command = ""

		// Switch to theme selection mode
		m.state.Mode = model.ModeTheme

		// Set initial selection to the theme this session uses: it can differ
		// from the file (--theme flag, or an unreadable file that was not saved)
		currentTheme := argonautConfig.Appearance.Theme
		if m.config != nil && m.config.Appearance.Theme != "" {
			currentTheme = m.config.Appearance.Theme
		}
		if currentTheme == "" {
			currentTheme = config.DefaultThemeName
		}

		// Store original theme so we can restore it if cancelled
		m.state.UI.ThemeOriginalName = currentTheme

		selectedIndex := 0
		for i, option := range m.themeOptions {
			if option.Name == currentTheme {
				selectedIndex = i
				break
			}
		}
		if len(m.themeOptions) > 0 && selectedIndex >= len(m.themeOptions) {
			selectedIndex = len(m.themeOptions) - 1
		}
		m.state.UI.ThemeSelectedIndex = selectedIndex

		// Initialize themeNav and scroll offset to show the selected theme
		m.themeNav.SetItemCount(len(m.themeOptions))
		m.themeNav.SetViewportHeight(m.themePageSize())
		m.themeNav.SetCursor(selectedIndex)
		m.state.UI.ThemeScrollOffset = m.themeNav.ScrollOffset()

		return m, nil
	}

	// Validate theme name
	if _, ok := theme.Get(arg); !ok {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Unknown theme: " + arg + ". Type ':theme' to see available themes."}
		}
	}

	// Update theme in config
	argonautConfig.Appearance.Theme = arg

	// Save the updated config
	var notice tea.Cmd
	err = config.UpdateArgonautConfig(func(c *config.ArgonautConfig) { c.Appearance.Theme = arg })
	if errors.Is(err, config.ErrUnreadableConfig) {
		cblog.Warn("Could not read config, not saving theme", "err", err)
		notice = m.showFooterNotice(unreadableConfigNotice("theme " + arg))
	} else if err != nil {
		cblog.Error("Failed to save config", "err", err)
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Failed to save theme configuration: " + err.Error()}
		}
	}

	// Apply the new theme immediately
	if m.config != nil {
		m.config.Appearance.Theme = arg
	}
	palette := theme.FromConfig(argonautConfig)
	applyTheme(palette)
	m.applyThemeToModel()

	return m, notice
}

// handleSortCommand handles the :sort command for sorting applications
func (m *Model) handleSortCommand(arg string) (*Model, tea.Cmd) {
	if arg == "" {
		// Show current sort configuration
		current := m.state.UI.Sort
		return m, func() tea.Msg {
			return model.StatusChangeMsg{
				Status: fmt.Sprintf("Current sort: %s %s. Usage: :sort field direction (e.g., :sort name asc)",
					current.Field, current.Direction),
			}
		}
	}

	// Parse "field direction" format - both are required
	parts := strings.Fields(arg)
	if len(parts) != 2 {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Invalid format. Use: :sort field direction (e.g., :sort name asc)"}
		}
	}

	field := strings.ToLower(parts[0])
	direction := strings.ToLower(parts[1])

	if !model.IsValidSortField(field) {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Invalid field. Use: name, sync, or health"}
		}
	}

	if !model.IsValidSortDirection(direction) {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Invalid direction. Use: asc or desc"}
		}
	}

	// Update state
	m.state.UI.Sort = model.SortConfig{
		Field:     model.SortField(field),
		Direction: model.SortDirection(direction),
	}

	// Propagate sort to tree view if active
	if m.treeView != nil {
		m.treeView.SetSort(m.state.UI.Sort)
	}

	// Persist to config
	err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) {
		c.Sort = config.SortConfig{Field: field, Direction: direction}
	})
	if errors.Is(err, config.ErrUnreadableConfig) {
		cblog.Warn("Could not read config, not saving sort preference", "err", err)
		return m, m.showFooterNotice(unreadableConfigNotice("sort " + field + " " + direction))
	}
	if err != nil {
		cblog.Warn("Failed to save sort preference", "err", err)
	}

	return m, func() tea.Msg {
		return model.StatusChangeMsg{Status: fmt.Sprintf("Sorting by %s (%s)", field, direction)}
	}
}

// local helpers
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// unreadableConfigNotice tells the user a setting applies to this session
// only, because the config file could not be read and was left untouched.
func unreadableConfigNotice(setting string) string {
	return "Could not read config; " + setting + " for this session only"
}
