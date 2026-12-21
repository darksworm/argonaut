package main

import (
	"errors"
	"fmt"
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
		return m.pasteSearchKey(msg)
	case "ctrl+c":
		// Treat Ctrl+C as closing the input (do not quit app)
		m.closeSearchKeyInput()
		return m, nil
	case "up":
		return m.handleNavigationUp()
	case "down":
		return m.handleNavigationDown()
	case "esc":
		return m.escapeSearchKey()
	case "enter":
		return m.enterSearchKey()
	default:
		return m.typeIntoSearchKey(msg)
	}
}

func (m *Model) pasteSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cblog.With("component", "search").Info("Paste event detected in search mode")
	cmd := m.updateSearchKeyInput(msg)
	m.clampSearchKeySelection()
	return m, cmd
}

func (m *Model) updateSearchKeyInput(msg tea.KeyMsg) tea.Cmd {
	cmd := m.inputComponents.UpdateSearchInput(msg)
	m.state.UI.SearchQuery = m.inputComponents.GetSearchValue()
	return cmd
}

func (m *Model) clampSearchKeySelection() {
	m.state.Navigation.SelectedIdx = m.navigationService.ValidateBounds(
		m.state.Navigation.SelectedIdx,
		len(m.getVisibleItems()),
	)
}

func (m *Model) closeSearchKeyInput() bool {
	m.inputComponents.BlurInputs()
	m.inputComponents.ClearSearchInput()
	if m.state.Diff != nil {
		m.state.Mode = model.ModeDiff
		return false
	}
	m.state.Mode = model.ModeNormal
	m.state.UI.SearchQuery = ""
	return true
}

func (m *Model) escapeSearchKey() (tea.Model, tea.Cmd) {
	backToNormal := m.closeSearchKeyInput()
	if backToNormal && m.state.Navigation.View == model.ViewTree && m.treeView != nil {
		m.treeView.ClearFilter()
	}
	return m, nil
}

func (m *Model) enterSearchKey() (tea.Model, tea.Cmd) {
	searchValue := m.inputComponents.GetSearchValue()
	switch {
	case m.state.Mode == model.ModeDiff:
		return m.applySearchKeyToDiff(searchValue)
	case m.state.Navigation.View == model.ViewTree:
		return m.applySearchKeyToTree(searchValue)
	case m.state.Navigation.View == model.ViewApps:
		return m.applySearchKeyFilterToApps(searchValue)
	}
	return m.drillDownSearchKey(searchValue)
}

func (m *Model) applySearchKeyToDiff(searchValue string) (tea.Model, tea.Cmd) {
	if m.state.Diff != nil {
		m.state.Diff.SearchQuery = searchValue
		m.state.Diff.Offset = 0
	}
	m.inputComponents.BlurInputs()
	m.state.Mode = model.ModeDiff
	return m, nil
}

func (m *Model) applySearchKeyToTree(searchValue string) (tea.Model, tea.Cmd) {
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
}

func (m *Model) applySearchKeyFilterToApps(searchValue string) (tea.Model, tea.Cmd) {
	m.inputComponents.BlurInputs()
	m.state.Mode = model.ModeNormal
	m.state.UI.SearchQuery = searchValue
	m.state.UI.ActiveFilter = searchValue
	m.state.Navigation.SelectedIdx = 0
	return m, nil
}

func (m *Model) drillDownSearchKey(searchValue string) (tea.Model, tea.Cmd) {
	// Do NOT exit search mode until after drill-down so filtering remains active
	m.state.UI.SearchQuery = searchValue
	newModel, cmd := m.handleDrillDown()
	if modelPtr, ok := newModel.(*Model); ok {
		modelPtr.inputComponents.BlurInputs()
		modelPtr.state.Mode = model.ModeNormal
		return modelPtr, cmd
	}
	return newModel, cmd
}

func (m *Model) typeIntoSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cmd := m.updateSearchKeyInput(msg)
	if m.state.Navigation.View == model.ViewTree && m.treeView != nil {
		m.treeView.SetFilter(m.state.UI.SearchQuery)
	} else {
		m.clampSearchKeySelection()
	}
	return m, cmd
}

// handleEnhancedCommandModeKeys handles input when in command mode with bubbles textinput
func (m *Model) handleEnhancedCommandModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {

	switch msg.String() {
	case "paste":
		return m.handleCommandPaste(msg)
	case "ctrl+c", "esc":
		return m.closeCommandInput()
	case "tab":
		return m.completeCommandInput()
	case "enter":
		call, stop, ok := m.resolveCommandInput()
		if !ok {
			return m, stop
		}
		m.closeCommandBarForRun()
		return m.dispatchCommandCall(call)
	default:
		return m.typeIntoCommandInput(msg)
	}
}

func (m *Model) dispatchCommandCall(call commandCall) (tea.Model, tea.Cmd) {
	// IMPORTANT: When adding new commands here, also add them to pkg/autocomplete/autocomplete.go
	// to ensure they appear in autocomplete and validation works correctly.
	families := []func(commandCall) (tea.Model, tea.Cmd, bool){
		m.runSessionCommandFamily,
		m.runAppActionCommandFamily,
		m.runNavigationCommandFamily,
	}
	for _, family := range families {
		if next, cmd, ok := family(call); ok {
			return next, cmd
		}
	}
	return m.runUnknownCommand(call)
}

func (m *Model) runSessionCommandFamily(call commandCall) (tea.Model, tea.Cmd, bool) {
	canonical := call.name
	switch canonical {
	case "events":
		return commandHandled(m.handleEventsCommand(call.allArgs))
	case "delta-hint":
		return commandHandled(m.handleDeltaHintCommand(call.allArgs))
	case "logs":
		return commandHandled(m.runLogsCommand())
	case "help":
		return commandHandled(m.handleShowHelp())
	case "theme":
		return commandHandled(m.handleThemeCommand(call.arg))
	case "sort":
		return commandHandled(m.handleSortCommand(call.allArgs))
	case "quit", "q", "q!", "wq", "wq!", "exit":
		return commandHandled(m.runQuitCommand())
	case "upgrade", "update":
		return commandHandled(m.runUpgradeCommand())
	case "changelog", "whatsnew", "news":
		return commandHandled(m.runChangelogCommand())
	}
	return m, nil, false
}

func (m *Model) runAppActionCommandFamily(call commandCall) (tea.Model, tea.Cmd, bool) {
	canonical := call.name
	switch canonical {
	case "sync":
		return commandHandled(m.runSyncCommand())
	case "syncpolicy":
		return commandHandled(m.handleSyncPolicyCommand(call.arg))
	case "terminate":
		return commandHandled(m.handleTerminateOperation())
	case "refresh":
		return commandHandled(m.handleRefreshCommand(call.arg, false))
	case "refresh!":
		return commandHandled(m.handleRefreshCommand(call.arg, true))
	case "delete", "del":
		return commandHandled(m.runDeleteCommand(call))
	case "rollback":
		return commandHandled(m.runRollbackCommand(call))
	case "resources", "res", "r":
		return commandHandled(m.runResourcesCommand(call))
	case "diff":
		return commandHandled(m.runDiffCommand(call))
	}
	return m, nil, false
}

func (m *Model) runNavigationCommandFamily(call commandCall) (tea.Model, tea.Cmd, bool) {
	canonical := call.name
	switch canonical {
	case "all":
		return commandHandled(m.runAllCommand())
	case "up":
		return commandHandled(m.handleEscape())
	case "cluster", "clusters", "cls":
		return commandHandled(m.runClusterCommand(call.arg))
	case "namespace", "namespaces", "ns":
		return commandHandled(m.runNamespaceCommand(call.arg))
	case "project", "projects", "proj":
		return commandHandled(m.runProjectCommand(call.arg))
	case "app", "apps":
		return commandHandled(m.runAppCommand(call.arg))
	case "appset", "appsets", "applicationset", "applicationsets", "as":
		return commandHandled(m.runAppSetCommand(call.arg))
	case "context", "contexts", "argocd", "ctx":
		return commandHandled(m.runContextCommand(call))
	}
	return m, nil, false
}

func commandHandled(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd, bool) {
	return next, cmd, true
}

func (m *Model) typeIntoCommandInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cmd := m.inputComponents.UpdateCommandInput(msg)
	m.state.UI.Command = m.inputComponents.GetCommandValue()
	// Clear invalid flag when user types (any change resets the warning)
	m.state.UI.CommandInvalid = false
	return m, cmd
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
	choice, ok := parseEventsCommand(args)
	if !ok {
		return m, eventsCommandStatus("Usage: :events on|off [always]")
	}
	m.eventsAutoOpenOverride = &choice.on

	statusCmd, ok := m.saveEventsCommand(choice)
	if !ok {
		return m, statusCmd
	}
	if !choice.on {
		m.closePane()
		return m, statusCmd
	}
	if m.canAutoOpenPane() {
		_, openCmd := m.handleShowEvents()
		return m, tea.Batch(openCmd, statusCmd)
	}
	return m, statusCmd
}

type eventsCommandChoice struct {
	word   string
	on     bool
	always bool
}

func parseEventsCommand(args string) (eventsCommandChoice, bool) {
	fields := strings.Fields(strings.ToLower(args))
	switch strings.Join(fields, " ") {
	case "on", "off", "on always", "off always":
		return eventsCommandChoice{word: fields[0], on: fields[0] == "on", always: len(fields) == 2}, true
	}
	return eventsCommandChoice{}, false
}

func eventsCommandStatus(status string) tea.Cmd {
	return func() tea.Msg { return model.StatusChangeMsg{Status: status} }
}

func (m *Model) saveEventsCommand(choice eventsCommandChoice) (tea.Cmd, bool) {
	status := "Events pane " + choice.word
	if !choice.always {
		return eventsCommandStatus(status), true
	}
	err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) { c.Events.AutoOpen = &choice.on })
	switch {
	case errors.Is(err, config.ErrUnreadableConfig):
		cblog.Warn("Could not read config, not saving", "err", err)
		return m.showFooterNotice(unreadableConfigNotice("events pane " + choice.word)), true
	case err != nil:
		return eventsCommandStatus("Could not save config: " + err.Error()), false
	}
	return eventsCommandStatus(status + " (saved to config)"), true
}

// handleThemeCommand handles the :theme command for switching UI themes
func (m *Model) handleThemeCommand(arg string) (*Model, tea.Cmd) {
	// Load current config for both selection and application paths
	argonautConfig := loadThemeCommandConfig()
	m.themeOptions = buildThemeOptions()

	if arg == "" {
		return m.openThemeCommandPicker(argonautConfig)
	}
	if _, ok := theme.Get(arg); !ok {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Unknown theme: " + arg + ". Type ':theme' to see available themes."}
		}
	}

	argonautConfig.Appearance.Theme = arg
	notice, ok := m.saveThemeCommand(arg)
	if !ok {
		return m, notice
	}
	m.applyThemeCommand(argonautConfig, arg)
	return m, notice
}

func loadThemeCommandConfig() *config.ArgonautConfig {
	argonautConfig, err := config.LoadArgonautConfig()
	if err != nil {
		cblog.Warn("Could not load config, using defaults", "err", err)
		argonautConfig = config.GetDefaultConfig()
	}
	return argonautConfig
}

func (m *Model) openThemeCommandPicker(argonautConfig *config.ArgonautConfig) (*Model, tea.Cmd) {
	m.inputComponents.BlurInputs()
	m.inputComponents.ClearCommandInput()
	m.state.UI.Command = ""
	m.state.Mode = model.ModeTheme

	currentTheme := m.themeCommandSessionTheme(argonautConfig)
	// Store original theme so we can restore it if cancelled
	m.state.UI.ThemeOriginalName = currentTheme

	selectedIndex := m.themeCommandOptionIndex(currentTheme)
	m.state.UI.ThemeSelectedIndex = selectedIndex
	m.themeNav.SetItemCount(len(m.themeOptions))
	m.themeNav.SetViewportHeight(m.themePageSize())
	m.themeNav.SetCursor(selectedIndex)
	m.state.UI.ThemeScrollOffset = m.themeNav.ScrollOffset()
	return m, nil
}

func (m *Model) themeCommandSessionTheme(argonautConfig *config.ArgonautConfig) string {
	// Set initial selection to the theme this session uses: it can differ
	// from the file (--theme flag, or an unreadable file that was not saved)
	currentTheme := argonautConfig.Appearance.Theme
	if m.config != nil && m.config.Appearance.Theme != "" {
		currentTheme = m.config.Appearance.Theme
	}
	if currentTheme == "" {
		currentTheme = config.DefaultThemeName
	}
	return currentTheme
}

func (m *Model) themeCommandOptionIndex(currentTheme string) int {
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
	return selectedIndex
}

func (m *Model) saveThemeCommand(arg string) (tea.Cmd, bool) {
	err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) { c.Appearance.Theme = arg })
	if errors.Is(err, config.ErrUnreadableConfig) {
		cblog.Warn("Could not read config, not saving theme", "err", err)
		return m.showFooterNotice(unreadableConfigNotice("theme " + arg)), true
	} else if err != nil {
		cblog.Error("Failed to save config", "err", err)
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "Failed to save theme configuration: " + err.Error()}
		}, false
	}
	return nil, true
}

func (m *Model) applyThemeCommand(argonautConfig *config.ArgonautConfig, arg string) {
	if m.config != nil {
		m.config.Appearance.Theme = arg
	}
	palette := theme.FromConfig(argonautConfig)
	applyTheme(palette)
	m.applyThemeToModel()
}

// handleSortCommand handles the :sort command for sorting applications
func (m *Model) handleSortCommand(arg string) (*Model, tea.Cmd) {
	if arg == "" {
		return m, m.currentSortCommandStatus()
	}
	field, direction, problem := parseSortCommand(arg)
	if problem != "" {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: problem}
		}
	}
	m.applySortCommand(field, direction)
	return m, m.saveSortCommand(field, direction)
}

func (m *Model) currentSortCommandStatus() tea.Cmd {
	current := m.state.UI.Sort
	return func() tea.Msg {
		return model.StatusChangeMsg{
			Status: fmt.Sprintf("Current sort: %s %s. Usage: :sort field direction (e.g., :sort name asc)",
				current.Field, current.Direction),
		}
	}
}

func parseSortCommand(arg string) (field, direction, problem string) {
	parts := strings.Fields(arg)
	if len(parts) != 2 {
		return "", "", "Invalid format. Use: :sort field direction (e.g., :sort name asc)"
	}
	field = strings.ToLower(parts[0])
	direction = strings.ToLower(parts[1])
	if !model.IsValidSortField(field) {
		return "", "", "Invalid field. Use: name, sync, or health"
	}
	if !model.IsValidSortDirection(direction) {
		return "", "", "Invalid direction. Use: asc or desc"
	}
	return field, direction, ""
}

func (m *Model) applySortCommand(field, direction string) {
	m.state.UI.Sort = model.SortConfig{
		Field:     model.SortField(field),
		Direction: model.SortDirection(direction),
	}
	if m.treeView != nil {
		m.treeView.SetSort(m.state.UI.Sort)
	}
}

func (m *Model) saveSortCommand(field, direction string) tea.Cmd {
	err := config.UpdateArgonautConfig(func(c *config.ArgonautConfig) {
		c.Sort = config.SortConfig{Field: field, Direction: direction}
	})
	if errors.Is(err, config.ErrUnreadableConfig) {
		cblog.Warn("Could not read config, not saving sort preference", "err", err)
		return m.showFooterNotice(unreadableConfigNotice("sort " + field + " " + direction))
	}
	if err != nil {
		cblog.Warn("Failed to save sort preference", "err", err)
	}
	return func() tea.Msg {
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
