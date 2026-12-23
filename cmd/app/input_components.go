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

type InputComponentState struct {
	searchInput  textinput.Model
	commandInput textinput.Model
}

func NewInputComponents() *InputComponentState {
	searchInput := textinput.New()
	searchInput.Placeholder = "Search..."
	searchInput.CharLimit = 200
	searchInput.SetWidth(50)

	commandInput := textinput.New()
	commandInput.Placeholder = "Enter command..."
	commandInput.CharLimit = 200
	commandInput.SetWidth(50)

	return &InputComponentState{
		searchInput:  searchInput,
		commandInput: commandInput,
	}
}

func (ic *InputComponentState) UpdateSearchInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	ic.searchInput, cmd = ic.searchInput.Update(msg)
	return cmd
}

func (ic *InputComponentState) UpdateCommandInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	ic.commandInput, cmd = ic.commandInput.Update(msg)
	return cmd
}

func (ic *InputComponentState) FocusSearchInput() {
	ic.searchInput.Focus()
}

func (ic *InputComponentState) FocusCommandInput() {
	ic.commandInput.Focus()
}

func (ic *InputComponentState) BlurInputs() {
	ic.searchInput.Blur()
	ic.commandInput.Blur()
}

func (ic *InputComponentState) GetSearchValue() string {
	return ic.searchInput.Value()
}

func (ic *InputComponentState) GetCommandValue() string {
	return ic.commandInput.Value()
}

func (ic *InputComponentState) SetSearchValue(value string) {
	ic.searchInput.SetValue(value)
}

func (ic *InputComponentState) SetCommandValue(value string) {
	ic.commandInput.SetValue(value)
}

func (ic *InputComponentState) ClearSearchInput() {
	ic.searchInput.SetValue("")
}

func (ic *InputComponentState) ClearCommandInput() {
	ic.commandInput.SetValue("")
}

func (m *Model) renderEnhancedSearchBar() string {
	if m.state.Mode != model.ModeSearch {
		return ""
	}

	searchBarStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(yellowBright).
		PaddingLeft(1).
		PaddingRight(1)

	searchLabel := lipgloss.NewStyle().Bold(true).Foreground(cyanBright).Render("Search")

	styleWidth := maxInt(0, m.state.Terminal.Cols-2)
	m.fitSearchInput(styleWidth, lipgloss.Width(searchLabel))

	searchInputView := m.inputComponents.searchInput.View()
	content := fmt.Sprintf("%s %s", searchLabel, searchInputView)

	return searchBarStyle.Width(styleWidth).Render(content)
}

func (m *Model) fitSearchInput(styleWidth, labelWidth int) {
	innerWidth := maxInt(0, styleWidth-4)
	baseUsed := labelWidth + 1
	minInput := 5
	inputWidth := maxInt(minInput, innerWidth-baseUsed)
	if inputWidth != m.inputComponents.searchInput.Width() {
		m.inputComponents.searchInput.SetWidth(inputWidth)
	}
}

func (m *Model) renderEnhancedCommandBar() string {
	if m.state.Mode != model.ModeCommand {
		return ""
	}

	commandBarStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(yellowBright).
		PaddingLeft(1).
		PaddingRight(1)

	totalWidth := m.state.Terminal.Cols
	styleWidth := maxInt(0, totalWidth-2)
	innerWidth := maxInt(0, styleWidth-4)
	minInput := 5
	inputWidth := maxInt(minInput, innerWidth)
	if inputWidth != m.inputComponents.commandInput.Width() {
		m.inputComponents.commandInput.SetWidth(inputWidth)
	}

	commandInputView := m.renderCommandInputWithAutocomplete(inputWidth)
	return commandBarStyle.Width(styleWidth).Render(commandInputView)
}

func (m *Model) validateCommand(input string) bool {
	if input == "" {
		return true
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

	if (canonical == "events" || canonical == "delta-hint") && len(parts) == 1 {
		return false
	}

	if len(parts) >= 2 {
		return m.validateCommandArgs(canonical, parts)
	}
	return true
}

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
		return true
	case "events":
		return isValidEventsArgs(parts)
	case "delta-hint":
		return len(parts) == 2 && (strings.EqualFold(arg, "on") || strings.EqualFold(arg, "off"))
	}
	return true
}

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

func (m *Model) isAppName(arg string) bool {
	for _, a := range m.state.Apps {
		if strings.EqualFold(a.Name, arg) {
			return true
		}
	}
	return false
}

func isThemeName(arg string) bool {
	themeNames := theme.GetAvailableThemes()
	for _, themeName := range themeNames {
		if strings.EqualFold(themeName, arg) {
			return true
		}
	}
	return false
}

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

type commandLine struct {
	typed      string
	suggestion string
	prompt     string
	styled     string
	hint       string
}

func (m *Model) firstCommandSuggestion(typed string) string {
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
	if strings.HasSuffix(typed, " ") && !strings.HasSuffix(inputText, " ") {
		inputText += " "
	}
	return inputText
}

func (l commandLine) completionHint() string {
	hint := l.suggestionSuffix()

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
	inputTrimmed := strings.TrimRight(l.typed, " ")
	if !strings.HasPrefix(strings.ToLower(l.suggestion), strings.ToLower(inputTrimmed)) {
		return ""
	}
	suffix := strings.TrimPrefix(l.suggestion[len(inputTrimmed):], " ")
	return lipgloss.NewStyle().Foreground(dimColor).Render(suffix)
}

func (m *Model) commandPrompt() string {
	if m.state.UI.CommandInvalid {
		return lipgloss.NewStyle().Foreground(outOfSyncColor).Render("⚠ ")
	}
	return lipgloss.NewStyle().Foreground(dimColor).Render("> ")
}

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

func (m *Model) handleEnhancedSearchModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "paste":
		return m.pasteSearchKey(msg)
	case "ctrl+c":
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
	return m, m.retargetOpenPane()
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
	m.state.UI.CommandInvalid = false
	return m, cmd
}

func (m *Model) handleEnhancedEnterSearchMode() (tea.Model, tea.Cmd) {
	m.state.Mode = model.ModeSearch
	m.state.UI.SearchQuery = ""
	m.inputComponents.ClearSearchInput()
	m.inputComponents.FocusSearchInput()
	return m, nil
}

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

func (m *Model) handleEnhancedEnterCommandMode() (tea.Model, tea.Cmd) {
	m.state.Mode = model.ModeCommand
	m.state.UI.Command = ""
	m.state.UI.CommandInvalid = false
	m.inputComponents.ClearCommandInput()
	m.inputComponents.FocusCommandInput()
	return m, nil
}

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

func (m *Model) handleThemeCommand(arg string) (*Model, tea.Cmd) {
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

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func unreadableConfigNotice(setting string) string {
	return "Could not read config; " + setting + " for this session only"
}
