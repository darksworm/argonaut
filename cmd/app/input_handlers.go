package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/kubeconfig"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// Navigation handlers matching TypeScript functionality

// handleNavigationUp moves cursor up with bounds checking
func (m *Model) handleNavigationUp() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View == model.ViewTree {
		return m, nil // Tree view handles its own navigation
	}

	m.listNav.SetItemCount(len(m.getVisibleItemsForCurrentView()))
	m.listNav.SetViewportHeight(m.listViewportHeight())
	m.listNav.MoveUp()
	m.state.Navigation.SelectedIdx = m.listNav.Cursor()

	return m, nil
}

// handleNavigationDown moves cursor down with bounds checking
func (m *Model) handleNavigationDown() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View == model.ViewTree {
		return m, nil // Tree view handles its own navigation
	}

	m.listNav.SetItemCount(len(m.getVisibleItemsForCurrentView()))
	m.listNav.SetViewportHeight(m.listViewportHeight())
	m.listNav.MoveDown()
	m.state.Navigation.SelectedIdx = m.listNav.Cursor()

	return m, nil
}

// treeViewportHeight computes the number of rows available to render the
// tree panel body, mirroring the layout math in renderMainLayout/renderTreePanel.
// viewportRowBudget returns the rows available to the content box after the
// banner, bars and status line — the budget paneLayout splits when a pane
// is open.
func (m *Model) viewportRowBudget() int {
	const (
		BORDER_LINES       = 2
		TABLE_HEADER_LINES = 0
		TAG_LINE           = 0
		STATUS_LINES       = 1
	)
	header := m.renderBanner()
	headerLines := countLines(header)
	searchLines := 0
	if m.state.Mode == model.ModeSearch {
		searchLines = 1 // search bar is single-line
	}
	commandLines := 0
	if m.state.Mode == model.ModeCommand {
		commandLines = 1 // command bar is single-line
	}
	overhead := BORDER_LINES + headerLines + searchLines + commandLines + TABLE_HEADER_LINES + TAG_LINE + STATUS_LINES
	return max(0, m.state.Terminal.Rows-overhead)
}

func (m *Model) treeViewportHeight() int {
	budget := m.viewportRowBudget()
	if m.paneOpen() {
		// A bottom pane spends tree rows; derive from the same geometry
		// the renderer uses so scroll math cannot drift.
		return m.paneLayout(budget).treeBodyRows
	}
	return budget
}

// listViewportHeight computes the number of visible rows in the list view,
// matching the calculation in renderListView: availableRows - 2 (for table header and border)
func (m *Model) listViewportHeight() int {
	const (
		BORDER_LINES       = 2
		TABLE_HEADER_LINES = 0
		TAG_LINE           = 0
		STATUS_LINES       = 1
	)
	header := m.renderBanner()
	headerLines := countLines(header)
	searchLines := 0
	if m.state.Mode == model.ModeSearch {
		searchLines = 1
	}
	commandLines := 0
	if m.state.Mode == model.ModeCommand {
		commandLines = 1
	}
	overhead := BORDER_LINES + headerLines + searchLines + commandLines + TABLE_HEADER_LINES + TAG_LINE + STATUS_LINES
	availableRows := max(0, m.state.Terminal.Rows-overhead)
	// Match renderListView: tableHeight = availableRows - 1, visibleRows = tableHeight - 1
	return max(1, availableRows-2)
}

// handleToggleSelection toggles selection of current item (space key)
func (m *Model) handleToggleSelection() (tea.Model, tea.Cmd) {
	visibleItems := m.getVisibleItemsForCurrentView()
	if len(visibleItems) == 0 || m.state.Navigation.SelectedIdx >= len(visibleItems) {
		return m, nil
	}

	selectedItem := visibleItems[m.state.Navigation.SelectedIdx]

	switch m.state.Navigation.View {
	case model.ViewApps:
		if app, ok := selectedItem.(model.App); ok {
			m.toggleSelectionOfApp(app.Name)
		}
		// For clusters/namespaces/projects views, Space has no effect by design.
	}

	return m, nil
}

func (m *Model) toggleSelectionOfApp(name string) {
	if model.HasInStringSet(m.state.Selections.SelectedApps, name) {
		m.state.Selections.SelectedApps = model.RemoveFromStringSet(m.state.Selections.SelectedApps, name)
	} else {
		m.state.Selections.SelectedApps = model.AddToStringSet(m.state.Selections.SelectedApps, name)
	}
}

// handleDrillDown implements drill-down navigation (enter key)
func (m *Model) handleDrillDown() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View == model.ViewContexts {
		return m, m.drillDownContextSwitch()
	}
	if m.state.Navigation.View == model.ViewApps {
		return m.handleOpenResourcesForSelection()
	}
	visibleItems := m.getVisibleItemsForCurrentView()
	if len(visibleItems) == 0 || m.state.Navigation.SelectedIdx >= len(visibleItems) {
		return m, nil
	}
	selectedItem := visibleItems[m.state.Navigation.SelectedIdx]
	result := m.navigationService.DrillDown(
		m.state.Navigation.View,
		selectedItem,
		visibleItems,
		m.state.Navigation.SelectedIdx,
	)
	if result == nil {
		return m, nil
	}

	m.applyDrillDownResult(result)
	var cmds []tea.Cmd
	if cmd := m.maybeRestartWatchForScope(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) drillDownContextSwitch() tea.Cmd {
	visibleItems := m.getVisibleItemsForCurrentView()
	if len(visibleItems) > 0 && m.state.Navigation.SelectedIdx < len(visibleItems) {
		ctxName := fmt.Sprintf("%v", visibleItems[m.state.Navigation.SelectedIdx])
		return m.performContextSwitch(ctxName)
	}
	return nil
}

func (m *Model) applyDrillDownResult(result *services.NavigationUpdate) {
	prevView := m.state.Navigation.View
	if result.NewView != nil {
		m.state.Navigation.View = *result.NewView
	}
	m.applyDrillDownScopes(result)
	if result.ShouldResetNavigation {
		m.resetDrillDownNavigation()
	}
	if result.ShouldClearLowerLevelSelections {
		m.clearDrillDownLowerSelections(prevView)
	}
}

func (m *Model) applyDrillDownScopes(result *services.NavigationUpdate) {
	if result.ScopeClusters != nil {
		m.state.Selections.ScopeClusters = result.ScopeClusters
	}
	if result.ScopeNamespaces != nil {
		m.state.Selections.ScopeNamespaces = result.ScopeNamespaces
	}
	if result.ScopeProjects != nil {
		m.state.Selections.ScopeProjects = result.ScopeProjects
	}
	if result.ScopeApplicationSets != nil {
		m.state.Selections.ScopeApplicationSets = result.ScopeApplicationSets
	}
	if result.SelectedApps != nil {
		m.state.Selections.SelectedApps = result.SelectedApps
	}
}

func (m *Model) resetDrillDownNavigation() {
	// Reset index and clear transient UI filters similar to TS resetNavigation()
	m.state.Navigation.SelectedIdx = 0
	m.state.UI.ActiveFilter = ""
	m.state.UI.SearchQuery = ""
	// Also reset the list navigator to keep cursor/scroll in sync
	m.listNav.Reset()
}

func (m *Model) clearDrillDownLowerSelections(prevView model.View) {
	cleared := m.navigationService.ClearLowerLevelSelections(prevView)
	if set, ok := drillDownClearedSet(cleared, "scopeNamespaces"); ok {
		m.state.Selections.ScopeNamespaces = set
	}
	if set, ok := drillDownClearedSet(cleared, "scopeProjects"); ok {
		m.state.Selections.ScopeProjects = set
	}
	if set, ok := drillDownClearedSet(cleared, "selectedApps"); ok {
		m.state.Selections.SelectedApps = set
	}
}

func drillDownClearedSet(cleared map[string]interface{}, key string) (map[string]bool, bool) {
	v, ok := cleared[key]
	if !ok {
		return nil, false
	}
	set, ok := v.(map[string]bool)
	return set, ok
}

// Mode switching handlers

// handleEnterSearchMode switches to search mode
func (m *Model) handleEnterSearchMode() (tea.Model, tea.Cmd) {
	return m.handleEnhancedEnterSearchMode()
}

// handleEnterCommandMode switches to command mode
func (m *Model) handleEnterCommandMode() (tea.Model, tea.Cmd) {
	return m.handleEnhancedEnterCommandMode()
}

// handleShowHelp shows the help modal
func (m *Model) handleShowHelp() (tea.Model, tea.Cmd) {
	m.state.Mode = model.ModeHelp
	m.state.Modals.HelpScrollOffset = 0
	m.state.Navigation.LastGPressed = 0
	m.diffToolLabel = "" // look up the diff tool again for this opening
	return m, nil
}

// Action handlers

// handleSyncModal shows sync confirmation modal for selected apps
func (m *Model) handleSyncModal() (tea.Model, tea.Cmd) {
	if len(m.state.Selections.SelectedApps) == 0 {
		if cmd := m.setSyncTargetFromCursor(); cmd != nil {
			return m, cmd
		}
	} else {
		m.setMultiSyncTarget()
	}

	if m.state.Modals.ConfirmTarget != nil {
		m.openSyncConfirmOnYes()
	}

	return m, nil
}

func (m *Model) setSyncTargetFromCursor() tea.Cmd {
	if m.state.Navigation.View != model.ViewApps {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view to sync applications"}
		}
	}

	visibleItems := m.getVisibleItemsForCurrentView()
	m.logSyncModalSelection(visibleItems)

	if len(visibleItems) == 0 {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "No applications visible to sync"}
		}
	}

	selectedIdx := m.syncModalCursorIndex(len(visibleItems))
	app, ok := visibleItems[selectedIdx].(model.App)
	if !ok {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "Selected item is not an application"}
		}
	}
	m.setSyncTargetApp(app, selectedIdx)
	return nil
}

func (m *Model) logSyncModalSelection(visibleItems []interface{}) {
	cblog.With("component", "sync").Debug("handleSyncModal: selecting current app",
		"selectedIdx", m.state.Navigation.SelectedIdx,
		"visibleItemsCount", len(visibleItems),
		"view", m.state.Navigation.View,
		"visibleItemsNames", syncModalItemNames(visibleItems))
}

func syncModalItemNames(visibleItems []interface{}) []string {
	names := make([]string, len(visibleItems))
	for i, item := range visibleItems {
		if app, ok := item.(model.App); ok {
			names[i] = app.Name
		} else {
			names[i] = fmt.Sprintf("%v", item)
		}
	}
	return names
}

func (m *Model) syncModalCursorIndex(visibleCount int) int {
	selectedIdx := m.state.Navigation.SelectedIdx
	if selectedIdx < 0 || selectedIdx >= visibleCount {
		cblog.With("component", "sync").Warn("SelectedIdx out of bounds, using 0",
			"selectedIdx", selectedIdx,
			"visibleItemsCount", visibleCount)
		selectedIdx = 0
	}
	return selectedIdx
}

func (m *Model) setSyncTargetApp(app model.App, selectedIdx int) {
	target := app.Name
	cblog.With("component", "sync").Info("Setting sync target",
		"targetApp", target,
		"selectedIdx", selectedIdx,
		"correctedIdx", selectedIdx != m.state.Navigation.SelectedIdx)
	m.state.Modals.ConfirmTarget = &target
	m.state.Modals.ConfirmTargetNamespace = app.AppNamespace
}

func (m *Model) setMultiSyncTarget() {
	target := "__MULTI__"
	m.state.Modals.ConfirmTarget = &target
	m.state.Modals.ConfirmTargetNamespace = nil
}

func (m *Model) openSyncConfirmOnYes() {
	m.state.Modals.ConfirmSyncSelected = 0
	m.state.Mode = model.ModeConfirmSync
}

// handleRollback initiates rollback for selected or current app
func (m *Model) handleRollback() (tea.Model, tea.Cmd) {
	switch m.state.Navigation.View {
	case model.ViewTree:
		return m.openRollbackFromTree()
	case model.ViewApps:
		// Rollback is single-app: several deliberately-selected apps have
		// no unambiguous target
		if len(m.state.Selections.SelectedApps) > 1 {
			return m, m.showFooterNotice("Rollback works on one app at a time — clear the selection first")
		}
		return m.openRollbackTarget(m.rollbackCursorApp())
	default:
		// Other views have no app under the cursor
		return m, nil
	}
}

func (m *Model) openRollbackFromTree() (tea.Model, tea.Cmd) {
	// A hovered child Application (app-of-apps) is the target; any
	// other row means the app the tree itself shows
	if name, namespace, ok := m.rollbackTreeChildApp(); ok {
		return m.openRollback(name, &namespace)
	}
	var appName string
	var appNamespace *string
	if m.state.UI.TreeApp != nil {
		appName = m.state.UI.TreeApp.Name
		appNamespace = m.state.UI.TreeApp.AppNamespace
	}
	return m.openRollbackTarget(appName, appNamespace)
}

func (m *Model) rollbackTreeChildApp() (string, string, bool) {
	if m.treeView == nil {
		return "", "", false
	}
	_, kind, namespace, name, ok := m.treeView.SelectedResource()
	if ok && kind == "Application" && !m.treeView.IsSelectedSyntheticRoot() {
		return name, namespace, true
	}
	return "", "", false
}

func (m *Model) rollbackCursorApp() (string, *string) {
	visibleItems := m.getVisibleItemsForCurrentView()
	if len(visibleItems) > 0 && m.state.Navigation.SelectedIdx < len(visibleItems) {
		if app, ok := visibleItems[m.state.Navigation.SelectedIdx].(model.App); ok {
			return app.Name, app.AppNamespace
		}
	}
	return "", nil
}

func (m *Model) openRollbackTarget(appName string, appNamespace *string) (tea.Model, tea.Cmd) {
	if appName == "" {
		m.statusService.Set("No app selected for rollback")
		return m, nil
	}

	return m.openRollback(appName, appNamespace)
}

// openRollback switches to the rollback view for the given app and starts
// loading its deployment history.
func (m *Model) openRollback(appName string, appNamespace *string) (tea.Model, tea.Cmd) {
	m.state.Modals.RollbackAppName = &appName
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{
		AppName:      appName,
		AppNamespace: appNamespace,
		Loading:      true,
		Mode:         "list",
	}

	cblog.With("component", "rollback").Info("Starting rollback session", "app", appName)

	return m, m.startRollbackSession(appName, appNamespace)
}

// returnFromTreeToApps leaves the tree for the apps view. If we have a saved
// navigation entry from when we drilled in, the apps-view filter is restored
// so the user lands back in the same filtered context.
func (m *Model) returnFromTreeToApps() {
	m = m.safeChangeView(model.ViewApps)
	m.clearTreeApp()
	m.state.Navigation.SelectedIdx = 0
	if n := len(m.state.SavedNavigation); n > 0 {
		top := m.state.SavedNavigation[n-1]
		if top.View == model.ViewApps {
			m.state.UI.SearchQuery = top.SavedSearchQuery
			m.state.UI.ActiveFilter = top.SavedActiveFilter
			m.state.SavedNavigation = m.state.SavedNavigation[:n-1]
		}
	}
}

// handleEscape handles escape key (clear filters, exit modes)
func (m *Model) handleEscape() (tea.Model, tea.Cmd) {
	// Note: Global escape debounce is now handled in handleKeyMsg

	// If there's an active text selection, clear it first
	if !m.selection.IsEmpty() {
		m.selection.Clear()
		return m, nil
	}

	switch m.state.Mode {
	case model.ModeSearch, model.ModeCommand, model.ModeTheme, model.ModeHelp, model.ModeConfirmSync, model.ModeRollback, model.ModeDiff, model.ModeNoDiff:
		m.state.Mode = model.ModeNormal
		return m, nil
	default:
		return m.escapeView()
	}
}

// escapeView drills up one level from the current view, clearing the
// current and prior scope selections and the transient UI inputs.
func (m *Model) escapeView() (tea.Model, tea.Cmd) {
	curr := m.state.Navigation.View
	// Edge case: in apps view with an applied filter, first Esc only clears the filter
	if curr == model.ViewApps && (m.state.UI.ActiveFilter != "" || m.state.UI.SearchQuery != "") {
		m.state.UI.SearchQuery = ""
		m.state.UI.ActiveFilter = ""
		return m, nil
	}

	m.state.UI.SearchQuery = ""
	m.state.UI.ActiveFilter = ""
	m.state.UI.Command = ""

	if next, cmd, done := m.escapeViewLevel(curr); done {
		return next, cmd
	}
	// Phase 4: Check if project scope changed → restart watch with project filter
	return m, m.maybeRestartWatchForScope()
}

// escapeViewLevel leaves the view curr for the one above it. done is true
// when that step returned at once, without a watch restart for the scope.
func (m *Model) escapeViewLevel(curr model.View) (tea.Model, tea.Cmd, bool) {
	switch curr {
	case model.ViewContexts:
		m = m.safeChangeView(model.ViewClusters)
		m.state.Navigation.SelectedIdx = 0
	case model.ViewTree:
		return m.escapeTree()
	case model.ViewApps:
		return m.escapeApps()
	default:
		m.escapeScopeView(curr)
	}
	return m, nil, false
}

// escapeTree leaves the tree view. done is true when it went back to a
// rollback's deployment history or to a parent tree.
func (m *Model) escapeTree() (tea.Model, tea.Cmd, bool) {
	if m.treeView != nil {
		m.treeView.ClearFilter()
	}
	// A rollback-watch tree steps back to the deployment history it
	// came from, with the apps view beneath for the esc after that.
	if m.rollbackWatchApp != nil {
		target := m.rollbackWatchApp
		m.rollbackWatchApp = nil
		m.returnFromTreeToApps()
		return keyHandled(m.openRollback(target.Name, target.AppNamespace))
	}
	// If we drilled into this tree from a parent tree (app-of-apps), pop the stack and go back.
	if next, cmd, done := m.escapeToParentTree(); done {
		return next, cmd, true
	}
	m.returnFromTreeToApps()
	return m, nil, false
}

// escapeToParentTree pops an app-of-apps entry off the navigation stack and
// opens the parent app's tree. It pops the entry even when the parent is no
// longer listed; done is false then, and when the top entry is no tree.
func (m *Model) escapeToParentTree() (tea.Model, tea.Cmd, bool) {
	n := len(m.state.SavedNavigation)
	if n == 0 {
		return m, nil, false
	}
	top := m.state.SavedNavigation[n-1]
	if top.View != model.ViewTree || top.TreeApp == nil {
		return m, nil, false
	}
	m.state.SavedNavigation = m.state.SavedNavigation[:n-1]
	parentAppName := top.TreeApp.Name
	parentAppNamespace := ""
	if top.TreeApp.AppNamespace != nil {
		parentAppNamespace = *top.TreeApp.AppNamespace
	}
	parentApp := m.findAppByNameAndNamespace(parentAppName, parentAppNamespace)
	if parentApp == nil {
		return m, nil, false
	}
	return keyHandled(m.openParentTree(*parentApp))
}

// openParentTree shows the tree of parentApp in place of the current one.
func (m *Model) openParentTree(parentApp model.App) (tea.Model, tea.Cmd) {
	m = m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(parentApp)
	m.treeLoading = true
	return m, tea.Batch(m.startLoadingResourceTree(parentApp), m.startWatchingResourceTree(parentApp), m.consumeTreeEvent())
}

// escapeApps leaves the apps view, clearing the selected apps. done is
// true when an ApplicationSet scoped it (a separate hierarchy): it goes back
// to the ApplicationSets. Otherwise it clears the project scope and goes up
// to the projects.
func (m *Model) escapeApps() (tea.Model, tea.Cmd, bool) {
	if len(m.state.Selections.ScopeApplicationSets) > 0 {
		m.state.Selections.SelectedApps = model.NewStringSet()
		m.state.Selections.ScopeApplicationSets = model.NewStringSet()
		m = m.safeChangeView(model.ViewApplicationSets)
		m.state.Navigation.SelectedIdx = 0
		return m, nil, true
	}
	m.state.Selections.SelectedApps = model.NewStringSet()
	m.state.Selections.ScopeProjects = model.NewStringSet()
	m = m.safeChangeView(model.ViewProjects)
	m.state.Navigation.SelectedIdx = 0
	return m, nil, false
}

// escapeScopeView clears the scope of a scope list view and the one above
// it, and goes up to that level.
func (m *Model) escapeScopeView(curr model.View) {
	switch curr {
	case model.ViewApplicationSets:
		// At ApplicationSets view, escape just clears the scope (stay in place)
		m.state.Selections.ScopeApplicationSets = model.NewStringSet()
		m.state.Navigation.SelectedIdx = 0
	case model.ViewProjects:
		m.state.Selections.ScopeProjects = model.NewStringSet()
		m.state.Selections.ScopeNamespaces = model.NewStringSet()
		m = m.safeChangeView(model.ViewNamespaces)
		m.state.Navigation.SelectedIdx = 0
	case model.ViewNamespaces:
		m.state.Selections.ScopeNamespaces = model.NewStringSet()
		m.state.Selections.ScopeClusters = model.NewStringSet()
		m = m.safeChangeView(model.ViewClusters)
		m.state.Navigation.SelectedIdx = 0
	case model.ViewClusters:
		// At top level: clear current scope only; stay on Clusters
		m.state.Selections.ScopeClusters = model.NewStringSet()
		m.state.Navigation.SelectedIdx = 0
	}
}

// Mode-specific key handlers

// handleSearchModeKeys handles input when in search mode
func (m *Model) handleSearchModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	return m.handleEnhancedSearchModeKeys(msg)
}

// handleCommandModeKeys handles input when in command mode
func (m *Model) handleCommandModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	return m.handleEnhancedCommandModeKeys(msg)
}

// handleThemeModeKeys handles input when in theme selection mode.
// Navigation keys (up/k, down/j, pgup, pgdown, g, G) are handled by the centralized router.
func (m *Model) handleThemeModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.ensureThemeOptionsLoaded()

	if len(m.themeOptions) == 0 {
		m.state.Mode = model.ModeNormal
		return m, nil
	}

	switch msg.String() {
	case "esc", "q":
		m.themeModeKeyRestoreOriginal()
		m.themeModeKeyClearCommand()
		m.state.Mode = model.ModeNormal
		return m, nil
	case "enter":
		return m.themeModeKeyApply()
	}
	return m, nil
}

func (m *Model) themeModeKeyRestoreOriginal() {
	if m.state.UI.ThemeOriginalName != "" {
		m.applyThemePreview(m.state.UI.ThemeOriginalName)
	}
}

func (m *Model) themeModeKeyClearCommand() {
	m.inputComponents.BlurInputs()
	m.inputComponents.ClearCommandInput()
	m.state.UI.Command = ""
}

func (m *Model) themeModeKeyApply() (tea.Model, tea.Cmd) {
	selectedTheme := m.themeOptions[m.themeNav.Cursor()].Name
	newModel, cmd := m.handleThemeCommand(selectedTheme)
	newModel.themeModeKeyClearCommand()
	newModel.state.Mode = model.ModeNormal
	return newModel, cmd
}

// syncThemeNavToState syncs themeNav cursor/scroll to the legacy state fields for rendering
func (m *Model) syncThemeNavToState() {
	m.state.UI.ThemeSelectedIndex = m.themeNav.Cursor()
	m.state.UI.ThemeScrollOffset = m.themeNav.ScrollOffset()
}

// applyThemePreview applies a theme temporarily for preview without saving to config
func (m *Model) applyThemePreview(themeName string) {
	// Create a temporary config with the preview theme
	tempConfig := &config.ArgonautConfig{
		Appearance: config.AppearanceConfig{
			Theme: themeName,
		},
	}

	// Apply the theme temporarily
	palette := theme.FromConfig(tempConfig)
	applyTheme(palette)
	m.applyThemeToModel()
}

// themePageSize returns the number of visible theme rows for page scrolling
func (m *Model) themePageSize() int {
	headerLines := 2 // title + blank line
	borderLines := 4 // top + bottom border + padding
	footerLines := 2 // potential warning message + blank line
	statusLine := 1  // status line at bottom
	maxAvailableHeight := m.state.Terminal.Rows - headerLines - borderLines - footerLines - statusLine
	maxThemeLines := max(5, maxAvailableHeight)
	return max(1, maxThemeLines-2) // Reserve 2 lines for scroll indicators
}

// handleHelpModeKeys handles input when in help mode
func (m *Model) handleHelpModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "?":
		m.state.Mode = model.ModeNormal
		m.state.Navigation.LastGPressed = 0
		return m, nil
	}
	return m, nil
}

// handleNoDiffModeKeys handles input when in no-diff modal mode
func (m *Model) handleNoDiffModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Any key press closes the modal
	m.state.Mode = model.ModeNormal
	return m, nil
}

// handleK9sErrorModeKeys handles input when k9s error modal is shown
func (m *Model) handleK9sErrorModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc", "q":
		m.state.Mode = model.ModeNormal
		m.state.Modals.K9sError = nil
		return m, nil
	}
	return m, nil
}

// handleDefaultViewWarningModeKeys handles input when default_view warning modal is shown
func (m *Model) handleDefaultViewWarningModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc", "q":
		m.state.Mode = model.ModeNormal
		m.state.Modals.DefaultViewWarning = nil
		m.state.Modals.ConfigLoadWarning = nil
		return m, nil
	}
	return m, nil
}

// removed: resources list mode

// handleDiffModeKeys handles non-navigation input in diff mode.
// Navigation keys (up/k, down/j, pgup, pgdown, g, G) are handled by the centralized router.
func (m *Model) handleDiffModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.state.Diff == nil {
		return m, nil
	}
	switch msg.String() {
	case "q", "esc":
		m.state.Mode = model.ModeNormal
		m.state.Diff = nil
		return m, nil
	case "/":
		// Reuse search input for diff filtering
		m.inputComponents.ClearSearchInput()
		m.inputComponents.FocusSearchInput()
		m.state.Mode = model.ModeSearch
		return m, nil
	default:
		return m, nil
	}
}

// diffPageSize returns the number of visible rows for page scrolling in diff mode
func (m *Model) diffPageSize() int {
	// Diff view uses most of the terminal height minus borders and header
	overhead := 6 // header, footer, borders
	return max(1, m.state.Terminal.Rows-overhead)
}

// handleConfirmSyncKeys handles input when in sync confirmation mode
func (m *Model) handleConfirmSyncKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// The force confirmation is its own input state. The options are not on
	// screen behind it, so keys that would change them must not: toggling
	// force off there would run a plain sync from a dialog that said "Force
	// sync".
	if m.state.Modals.ConfirmSyncForcePending {
		return m.handleForceSyncConfirmKeys(msg)
	}

	switch msg.String() {
	case "esc", "q":
		return m.escapeSyncConfirmModal()
	case "left", "h", "right", "l":
		m.moveSyncConfirmButton(msg.String())
	case "enter":
		if m.state.Modals.ConfirmSyncSelected == 1 {
			m.closeSyncConfirmModal()
			return m, nil
		}
		return m.submitSyncConfirm()
	case "y":
		return m.submitSyncConfirm()
	default:
		m.toggleSyncConfirmOption(msg.String())
	}
	return m, nil
}

func (m *Model) escapeSyncConfirmModal() (tea.Model, tea.Cmd) {
	// Backing out of the force confirmation returns to the options
	// rather than abandoning the sync the user was setting up.
	if m.state.Modals.ConfirmSyncForcePending {
		m.state.Modals.ConfirmSyncForcePending = false
		return m, nil
	}
	m.closeSyncConfirmModal()
	return m, nil
}

func (m *Model) closeSyncConfirmModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.ConfirmTarget = nil
	m.state.Modals.ConfirmTargetNamespace = nil
}

func (m *Model) moveSyncConfirmButton(key string) {
	switch key {
	case "left", "h":
		if m.state.Modals.ConfirmSyncSelected > 0 {
			m.state.Modals.ConfirmSyncSelected = 0
		}
	case "right", "l":
		if m.state.Modals.ConfirmSyncSelected < 1 {
			m.state.Modals.ConfirmSyncSelected = 1
		}
	}
}

func (m *Model) submitSyncConfirm() (tea.Model, tea.Cmd) {
	// Force deletes and recreates live resources, so it gets its own
	// confirmation rather than riding along on this one.
	if m.state.Modals.ConfirmSyncForce && !m.state.Modals.ConfirmSyncDryRun {
		m.state.Modals.ConfirmSyncForcePending = true
		return m, nil
	}

	return m.startConfirmedSync()
}

func (m *Model) toggleSyncConfirmOption(key string) {
	md := &m.state.Modals
	switch key {
	case "p":
		md.ConfirmSyncPrune = !md.ConfirmSyncPrune
	case "f":
		md.ConfirmSyncForce = !md.ConfirmSyncForce
	case "d":
		md.ConfirmSyncDryRun = !md.ConfirmSyncDryRun
	case "w":
		md.ConfirmSyncWatch = !md.ConfirmSyncWatch
	}
}

// handleForceSyncConfirmKeys handles the second step of a forced sync. Only
// the two buttons and the ways out are live here.
func (m *Model) handleForceSyncConfirmKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.state.Modals.ConfirmSyncForcePending = false
		return m, nil
	case "left", "h":
		m.state.Modals.ConfirmSyncSelected = 0
		return m, nil
	case "right", "l":
		m.state.Modals.ConfirmSyncSelected = 1
		return m, nil
	case "enter":
		if m.state.Modals.ConfirmSyncSelected == 1 {
			// Back to the options, with everything the user chose intact.
			m.state.Modals.ConfirmSyncForcePending = false
			return m, nil
		}
		fallthrough
	case "y":
		m.state.Modals.ConfirmSyncForcePending = false
		return m.startConfirmedSync()
	}
	return m, nil
}

// startConfirmedSync kicks off the sync the modal has been configuring.
func (m *Model) startConfirmedSync() (tea.Model, tea.Cmd) {
	{
		// Confirm sync - keep modal open and show loading overlay
		target := m.state.Modals.ConfirmTarget
		targetNamespace := m.state.Modals.ConfirmTargetNamespace
		prune := m.state.Modals.ConfirmSyncPrune
		force := m.state.Modals.ConfirmSyncForce
		dryRun := m.state.Modals.ConfirmSyncDryRun
		m.state.Modals.ConfirmSyncLoading = true
		m.state.Mode = model.ModeConfirmSync

		if target != nil {
			cblog.With("component", "sync").Info("Executing sync confirmation",
				"target", *target,
				"isMulti", *target == "__MULTI__")
			if *target == "__MULTI__" {
				return m, m.syncSelectedApplications(prune, force, dryRun)
			} else {
				return m, m.syncSingleApplication(*target, targetNamespace, prune, force, dryRun)
			}
		}
		return m, nil
	}
	return m, nil
}

// rollbackPageSize is how many history entries one page scroll moves —
// exactly the rows visible in the list frame (flush: one row per entry).
func (m *Model) rollbackPageSize() int {
	_, bodyRows := rollbackListGeometry(m.rollbackPaneLayout(m.renderBanner()))
	return max(1, bodyRows)
}

// handleRollbackModeKeys handles input when in rollback mode.
// Navigation keys (up/k, down/j, pgup, pgdown, g, G) are handled by the centralized router.
func (m *Model) handleRollbackModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		return m.escapeRollbackMode()
	}

	if m.state.Rollback == nil || m.state.Rollback.Loading {
		return m, nil
	}

	return m.handleLoadedRollbackKey(msg.String())
}

func (m *Model) escapeRollbackMode() (tea.Model, tea.Cmd) {
	// Step back from confirm to the list; close the session from the
	// list (also allowed while loading)
	if m.state.Rollback != nil && !m.state.Rollback.Loading && m.state.Rollback.Mode == "confirm" {
		m.state.Rollback.Mode = "list"
		return m, nil
	}
	m.state.Mode = model.ModeNormal
	m.state.Modals.RollbackAppName = nil
	m.state.Rollback = nil
	return m, nil
}

func (m *Model) handleLoadedRollbackKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case ":":
		if m.state.Rollback.Mode == "list" {
			return m.handleEnterCommandMode()
		}
	case "u", "shift+down":
		// Scroll the detail pane, mirroring the events pane keys
		m.state.Rollback.DetailOffset++
	case "i", "shift+up":
		m.state.Rollback.DetailOffset = max(0, m.state.Rollback.DetailOffset-1)
	case "R":
		// R opened this view; in the list it selects, like enter
		m.openRollbackConfirmFromList()
	case "enter":
		return m.handleRollbackEnter()
	case "y":
		if m.state.Rollback.Mode == "confirm" {
			return m.executeSelectedRollback()
		}
	case "d":
		return m, m.rollbackDiffFromList()
	default:
		m.setRollbackConfirmOption(key)
	}
	return m, nil
}

func (m *Model) openRollbackConfirmFromList() bool {
	if m.state.Rollback.Mode != "list" || len(m.state.Rollback.Rows) == 0 {
		return false
	}
	// Switch to confirmation mode; Cancel is the safe default
	m.state.Rollback.Mode = "confirm"
	m.state.Rollback.ConfirmSelected = 1
	return true
}

func (m *Model) handleRollbackEnter() (tea.Model, tea.Cmd) {
	if m.openRollbackConfirmFromList() || m.state.Rollback.Mode != "confirm" {
		return m, nil
	}
	if m.state.Rollback.ConfirmSelected == 1 {
		// Cancel steps back to the list, like esc
		m.state.Rollback.Mode = "list"
		return m, nil
	}
	return m.executeSelectedRollback()
}

func (m *Model) rollbackDiffFromList() tea.Cmd {
	rb := m.state.Rollback
	if rb.Mode != "list" || rb.SelectedIdx >= len(rb.Rows) {
		return nil
	}
	selectedRow := rb.Rows[rb.SelectedIdx]
	return m.startRollbackDiffSession(rb.AppName, rb.AppNamespace, selectedRow.Revision, rb.CurrentRevision)
}

func (m *Model) setRollbackConfirmOption(key string) {
	rb := m.state.Rollback
	if rb.Mode != "confirm" {
		return
	}
	switch key {
	case "p":
		rb.Prune = !rb.Prune
	case "w":
		rb.Watch = !rb.Watch
	case "left", "h":
		rb.ConfirmSelected = 0
	case "right", "l":
		rb.ConfirmSelected = 1
	}
}

func (m *Model) executeSelectedRollback() (tea.Model, tea.Cmd) {
	if len(m.state.Rollback.Rows) == 0 || m.state.Rollback.SelectedIdx >= len(m.state.Rollback.Rows) {
		return m, nil
	}
	selectedRow := m.state.Rollback.Rows[m.state.Rollback.SelectedIdx]
	request := model.RollbackRequest{
		ID:           selectedRow.ID,
		Name:         m.state.Rollback.AppName,
		AppNamespace: m.state.Rollback.AppNamespace,
		Prune:        m.state.Rollback.Prune,
	}
	m.state.Rollback.Loading = true
	m.state.Rollback.Error = ""
	return m, m.executeRollback(request, m.state.Rollback.AutoSyncEnabled)
}

// handleConfirmAppDeleteKeys handles input when in app delete confirmation mode
func (m *Model) handleConfirmAppDeleteKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc", "ctrl+c":
		m.cancelAppDeleteModal()
	case "backspace":
		m.state.Modals.DeleteConfirmationKey = trimDeleteConfirmationKey(m.state.Modals.DeleteConfirmationKey)
	case "c":
		m.state.Modals.DeleteCascade = !m.state.Modals.DeleteCascade
	case "p":
		m.state.Modals.DeletePropagationPolicy = nextDeletePropagationPolicy(m.state.Modals.DeletePropagationPolicy)
	default:
		return m.recordAppDeleteKey(msg)
	}
	return m, nil
}

func (m *Model) cancelAppDeleteModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.DeleteAppName = nil
	m.state.Modals.DeleteAppNamespace = nil
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
}

func (m *Model) recordAppDeleteKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Record the key press, normalizing space handling for Bubble Tea v2
	// where space may stringify as "space" instead of " ".
	keyStr := msg.String()
	if len(keyStr) == 1 {
		m.state.Modals.DeleteConfirmationKey = keyStr
		if keyStr == "y" || keyStr == "Y" {
			return m.executeAppDeletion()
		}
	} else if msg.Key().Code == tea.KeySpace || keyStr == "space" {
		m.state.Modals.DeleteConfirmationKey = " "
	}
	return m, nil
}

// handleAppDelete initiates the app deletion confirmation
func (m *Model) handleAppDelete() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View != model.ViewApps {
		return m, nil
	}

	if len(m.state.Selections.SelectedApps) == 0 {
		m.openAppDeleteForCursor()
	} else {
		m.openMultiAppDelete()
	}

	return m, nil
}

func (m *Model) openAppDeleteForCursor() {
	visibleItems := m.getVisibleItemsForCurrentView()
	if len(visibleItems) == 0 || m.state.Navigation.SelectedIdx >= len(visibleItems) {
		return
	}
	app, ok := visibleItems[m.state.Navigation.SelectedIdx].(model.App)
	if !ok {
		return
	}
	m.openAppDeleteModal(&app.Name, app.AppNamespace)

	cblog.With("component", "app-delete").Debug("Opening delete confirmation", "app", app.Name)
}

func (m *Model) openMultiAppDelete() {
	multiTarget := "__MULTI__"
	m.openAppDeleteModal(&multiTarget, nil)

	cblog.With("component", "app-delete").Debug("Opening multi-delete confirmation", "count", len(m.state.Selections.SelectedApps))
}

func (m *Model) openAppDeleteModal(appName, appNamespace *string) {
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = appName
	m.state.Modals.DeleteAppNamespace = appNamespace
	m.state.Modals.DeleteConfirmationKey = ""
	m.state.Modals.DeleteError = nil
	m.state.Modals.DeleteLoading = false
	m.state.Modals.DeleteCascade = true
	m.state.Modals.DeletePropagationPolicy = "foreground"
}

// executeAppDeletion performs the actual deletion after confirmation
func (m *Model) executeAppDeletion() (tea.Model, tea.Cmd) {
	if m.state.Modals.DeleteAppName == nil {
		return m, nil
	}

	appName := *m.state.Modals.DeleteAppName
	isMulti := appName == "__MULTI__"
	m.state.Modals.DeleteLoading = true

	if isMulti {
		// Multi-app deletion
		return m, m.deleteSelectedApplications(m.state.Modals.DeleteCascade, m.state.Modals.DeletePropagationPolicy)
	} else {
		// Single app deletion
		return m, m.deleteSingleApplication(AppDeleteParams{
			AppName:   appName,
			Namespace: m.state.Modals.DeleteAppNamespace,
			Options: DeleteOptions{
				Cascade:           m.state.Modals.DeleteCascade,
				PropagationPolicy: m.state.Modals.DeletePropagationPolicy,
			},
		})
	}
}

// handleResourceDelete initiates the resource deletion confirmation
func (m *Model) handleResourceDelete() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View != model.ViewTree {
		return m, nil
	}

	if m.treeView == nil {
		return m, nil
	}

	if !m.treeView.HasSelection() && m.treeView.CurrentResourceIsMissing() {
		return m, nil
	}

	selections := m.treeView.GetSelectedResources()
	if len(selections) == 0 {
		return m, nil
	}

	validSelections := liveResourceDeleteSelections(selections)
	if len(validSelections) == 0 {
		return m, nil
	}

	m.openResourceDeleteModal(resourceDeleteTargetsFrom(validSelections))

	return m, nil
}

func liveResourceDeleteSelections(selections []treeview.ResourceSelection) []treeview.ResourceSelection {
	var validSelections []treeview.ResourceSelection
	for _, sel := range selections {
		if sel.IsMissing() {
			continue
		}
		validSelections = append(validSelections, sel)
	}
	return validSelections
}

func resourceDeleteTargetsFrom(validSelections []treeview.ResourceSelection) []model.ResourceDeleteTarget {
	targets := make([]model.ResourceDeleteTarget, 0, len(validSelections))
	for _, sel := range validSelections {
		targets = append(targets, model.ResourceDeleteTarget{
			AppName:   sel.AppName,
			Group:     sel.Group,
			Version:   sel.Version,
			Kind:      sel.Kind,
			Namespace: sel.Namespace,
			Name:      sel.Name,
		})
	}
	return targets
}

func (m *Model) openResourceDeleteModal(targets []model.ResourceDeleteTarget) {
	appName := m.treeView.GetAppName()
	if len(targets) > 0 {
		appName = targets[0].AppName
	}

	m.state.Mode = model.ModeConfirmResourceDelete
	m.state.Modals.ResourceDeleteAppName = &appName
	m.state.Modals.ResourceDeleteAppNamespace = nil // TODO: Get from app if needed
	m.state.Modals.ResourceDeleteTargets = targets
	m.state.Modals.ResourceDeleteConfirmationKey = ""
	m.state.Modals.ResourceDeleteError = nil
	m.state.Modals.ResourceDeleteLoading = false
	m.state.Modals.ResourceDeleteCascade = true
	m.state.Modals.ResourceDeletePropagationPolicy = "foreground"
	m.state.Modals.ResourceDeleteForce = false

	cblog.With("component", "resource-delete").Debug("Opening resource delete confirmation", "count", len(targets))
}

// handleConfirmResourceDeleteKeys handles input when in resource delete confirmation mode
func (m *Model) handleConfirmResourceDeleteKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc", "ctrl+c":
		m.cancelResourceDeleteModal()
	case "backspace":
		m.state.Modals.ResourceDeleteConfirmationKey = trimDeleteConfirmationKey(m.state.Modals.ResourceDeleteConfirmationKey)
	case "c":
		m.state.Modals.ResourceDeleteCascade = !m.state.Modals.ResourceDeleteCascade
	case "p":
		m.state.Modals.ResourceDeletePropagationPolicy = nextDeletePropagationPolicy(m.state.Modals.ResourceDeletePropagationPolicy)
	case "f":
		m.state.Modals.ResourceDeleteForce = !m.state.Modals.ResourceDeleteForce
	default:
		return m.recordResourceDeleteKey(msg.String())
	}
	return m, nil
}

func (m *Model) cancelResourceDeleteModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.ResourceDeleteAppName = nil
	m.state.Modals.ResourceDeleteTargets = nil
	m.state.Modals.ResourceDeleteConfirmationKey = ""
	m.state.Modals.ResourceDeleteError = nil
	m.state.Modals.ResourceDeleteLoading = false
}

func (m *Model) recordResourceDeleteKey(keyStr string) (tea.Model, tea.Cmd) {
	if len(keyStr) != 1 {
		return m, nil
	}
	m.state.Modals.ResourceDeleteConfirmationKey = keyStr
	if keyStr == "y" || keyStr == "Y" {
		return m.executeResourceDeletion()
	}
	return m, nil
}

func trimDeleteConfirmationKey(key string) string {
	if len(key) > 0 {
		return key[:len(key)-1]
	}
	return key
}

func nextDeletePropagationPolicy(policy string) string {
	switch policy {
	case "foreground":
		return "background"
	case "background":
		return "orphan"
	case "orphan":
		return "foreground"
	default:
		return "foreground"
	}
}

// executeResourceDeletion performs the actual resource deletion after confirmation
func (m *Model) executeResourceDeletion() (tea.Model, tea.Cmd) {
	if m.state.Modals.ResourceDeleteAppName == nil || len(m.state.Modals.ResourceDeleteTargets) == 0 {
		return m, nil
	}

	m.state.Modals.ResourceDeleteLoading = true

	return m, m.deleteSelectedResources(
		m.state.Modals.ResourceDeleteTargets,
		DeleteOptions{
			Cascade:           m.state.Modals.ResourceDeleteCascade,
			PropagationPolicy: m.state.Modals.ResourceDeletePropagationPolicy,
			Force:             m.state.Modals.ResourceDeleteForce,
		},
	)
}

// handleResourceSync initiates the resource sync confirmation
func (m *Model) handleResourceSync() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View != model.ViewTree {
		return m, nil
	}

	if m.treeView == nil {
		return m, nil
	}

	selections := m.treeView.GetSelectedResources()

	// Without explicit resource selections, an Application row represents an
	// application sync. A child Application must target that child rather than
	// falling back to the synthetic root app that owns the resource tree.
	if len(selections) == 0 {
		m.openTreeAppSyncConfirm()
		return m, nil
	}

	// Note: Unlike delete, we DO allow Missing resources in sync
	// (syncing Missing resources will recreate them from git)

	m.openResourceSyncConfirm(treeResourceSyncTargets(selections))

	return m, nil
}

func (m *Model) openTreeAppSyncConfirm() {
	appName, appNamespace := m.treeAppSyncTarget()
	if appName != "" {
		m.state.Modals.ConfirmTarget = &appName
		m.state.Modals.ConfirmTargetNamespace = appNamespace
		m.openSyncConfirmOnYes()
	}
}

func (m *Model) treeAppSyncTarget() (string, *string) {
	appName := m.treeView.GetAppName()
	var appNamespace *string

	_, kind, selectedNamespace, selectedName, ok := m.treeView.SelectedResource()
	if ok && kind == "Application" && !m.treeView.IsSelectedSyntheticRoot() {
		appName = selectedName
		if selectedNamespace != "" {
			appNamespace = &selectedNamespace
		}
	} else if m.state.UI.TreeApp != nil {
		appNamespace = m.state.UI.TreeApp.AppNamespace
	}
	return appName, appNamespace
}

func treeResourceSyncTargets(selections []treeview.ResourceSelection) []model.ResourceSyncTarget {
	targets := make([]model.ResourceSyncTarget, 0, len(selections))
	for _, sel := range selections {
		targets = append(targets, model.ResourceSyncTarget{
			AppName:   sel.AppName,
			Group:     sel.Group,
			Kind:      sel.Kind,
			Namespace: sel.Namespace,
			Name:      sel.Name,
		})
	}
	return targets
}

func (m *Model) openResourceSyncConfirm(targets []model.ResourceSyncTarget) {
	appName := m.treeView.GetAppName()
	if len(targets) > 0 {
		appName = targets[0].AppName
	}

	m.state.Mode = model.ModeConfirmResourceSync
	m.state.Modals.ResourceSyncAppName = &appName
	m.state.Modals.ResourceSyncTargets = targets
	m.state.Modals.ResourceSyncConfirmSelected = 0
	m.state.Modals.ResourceSyncError = nil
	m.state.Modals.ResourceSyncLoading = false
	m.state.Modals.ResourceSyncPrune = false
	m.state.Modals.ResourceSyncForce = false

	cblog.With("component", "resource-sync").Debug("Opening resource sync confirmation", "count", len(targets))
}

// handleRefreshCommand handles the :refresh and :refresh! commands
func (m *Model) handleRefreshCommand(arg string, hard bool) (tea.Model, tea.Cmd) {
	req := refreshCommandRequest{arg: arg, hard: hard, refreshType: "refresh"}
	if hard {
		req.refreshType = "hard refresh"
	}

	if m.state.Navigation.View == model.ViewTree {
		return m, m.refreshTreeViewApp(req)
	}

	target, cmd := m.refreshCommandTarget(req)
	if cmd != nil {
		return m, cmd
	}
	return m, m.refreshNamedApp(req, target)
}

type refreshCommandRequest struct {
	arg         string
	hard        bool
	refreshType string
}

func (m *Model) refreshTreeViewApp(req refreshCommandRequest) tea.Cmd {
	appName := ""
	if m.treeView != nil {
		appName = m.treeView.GetAppName()
	}

	if appName == "" {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "No application in tree view to refresh"}
		}
	}

	appNamespace := m.refreshTreeAppNamespace(appName)

	cblog.With("component", req.refreshType).Debug(":refresh command invoked from tree view", "app", appName, "hard", req.hard)
	return m.refreshSingleApplication(appName, appNamespace, req.hard)
}

func (m *Model) refreshTreeAppNamespace(appName string) *string {
	for _, app := range m.state.Apps {
		if app.Name == appName {
			return app.AppNamespace
		}
	}
	return nil
}

func (m *Model) refreshCommandTarget(req refreshCommandRequest) (string, tea.Cmd) {
	target := req.arg
	if target == "" {
		var cmd tea.Cmd
		if target, cmd = m.refreshTargetFromSelection(req); cmd != nil {
			return "", cmd
		}
	}

	if target == "" {
		return "", func() tea.Msg {
			return model.StatusChangeMsg{Status: "No app selected for refresh"}
		}
	}
	return target, nil
}

func (m *Model) refreshTargetFromSelection(req refreshCommandRequest) (string, tea.Cmd) {
	names := m.checkedRefreshAppNames()
	if len(names) > 1 {
		cblog.With("component", req.refreshType).Debug(":refresh command invoked for multi-selection", "count", len(names), "hard", req.hard)
		return "", m.refreshMultipleApplications(req.hard)
	} else if len(names) == 1 {
		return names[0], nil
	}
	return m.refreshTargetFromCursor()
}

func (m *Model) checkedRefreshAppNames() []string {
	sel := m.state.Selections.SelectedApps
	names := make([]string, 0, len(sel))
	for name, ok := range sel {
		if ok {
			names = append(names, name)
		}
	}
	return names
}

func (m *Model) refreshTargetFromCursor() (string, tea.Cmd) {
	if m.state.Navigation.View != model.ViewApps {
		return "", func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps or tree view to refresh"}
		}
	}

	items := m.getVisibleItemsForCurrentView()
	if len(items) > 0 && m.state.Navigation.SelectedIdx < len(items) {
		if app, ok := items[m.state.Navigation.SelectedIdx].(model.App); ok {
			return app.Name, nil
		}
	}
	return "", nil
}

func (m *Model) refreshNamedApp(req refreshCommandRequest, target string) tea.Cmd {
	targetApp := m.findRefreshApp(target)
	if targetApp == nil {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "App not found: " + target}
		}
	}

	cblog.With("component", req.refreshType).Debug(":refresh command invoked", "app", target, "hard", req.hard)
	return m.refreshSingleApplication(targetApp.Name, targetApp.AppNamespace, req.hard)
}

func (m *Model) findRefreshApp(target string) *model.App {
	for i := range m.state.Apps {
		if strings.EqualFold(m.state.Apps[i].Name, target) {
			return &m.state.Apps[i]
		}
	}
	return nil
}

// handleConfirmResourceSyncKeys handles input when in resource sync confirmation mode
func (m *Model) handleConfirmResourceSyncKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc", "ctrl+c":
		m.cancelResourceSyncModal()
		return m, nil
	case "left", "h", "right", "l":
		m.moveResourceSyncButton(msg.String())
	case "enter":
		if m.state.Modals.ResourceSyncConfirmSelected == 1 {
			m.closeResourceSyncModal()
			return m, nil
		}
		return m.executeResourceSync()
	case "y":
		return m.executeResourceSync()
	default:
		m.toggleResourceSyncOption(msg.String())
	}
	return m, nil
}

func (m *Model) cancelResourceSyncModal() {
	m.closeResourceSyncModal()
	m.state.Modals.ResourceSyncError = nil
	m.state.Modals.ResourceSyncLoading = false
}

func (m *Model) closeResourceSyncModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.ResourceSyncAppName = nil
	m.state.Modals.ResourceSyncTargets = nil
}

func (m *Model) moveResourceSyncButton(key string) {
	switch key {
	case "left", "h":
		if m.state.Modals.ResourceSyncConfirmSelected > 0 {
			m.state.Modals.ResourceSyncConfirmSelected = 0
		}
	case "right", "l":
		if m.state.Modals.ResourceSyncConfirmSelected < 1 {
			m.state.Modals.ResourceSyncConfirmSelected = 1
		}
	}
}

func (m *Model) toggleResourceSyncOption(key string) {
	switch key {
	case "p":
		m.state.Modals.ResourceSyncPrune = !m.state.Modals.ResourceSyncPrune
	case "f":
		m.state.Modals.ResourceSyncForce = !m.state.Modals.ResourceSyncForce
	}
}

// executeResourceSync performs the actual resource sync after confirmation
func (m *Model) executeResourceSync() (tea.Model, tea.Cmd) {
	if m.state.Modals.ResourceSyncAppName == nil || len(m.state.Modals.ResourceSyncTargets) == 0 {
		return m, nil
	}

	m.state.Modals.ResourceSyncLoading = true

	return m, m.syncSelectedResources(
		m.state.Modals.ResourceSyncTargets,
		m.state.Modals.ResourceSyncPrune,
		m.state.Modals.ResourceSyncForce,
	)
}

// handleTerminateOperation opens the confirmation for cancelling the selected
// application's in-flight operation.
func (m *Model) handleTerminateOperation() (tea.Model, tea.Cmd) {
	name, appNamespace, phase := m.terminateTarget()
	// Argo CD rejects the call unless an operation is in flight, and a
	// Terminating one is already on its way out.
	if name == "" || phase != "Running" {
		return m, nil
	}

	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{
		AppName:      name,
		AppNamespace: appNamespace,
	}

	cblog.With("component", "terminate").Debug("Opening terminate confirmation", "app", name)

	return m, nil
}

// terminateTarget resolves which app the terminate hint belongs to, and the
// freshest phase known for it.
//
// The open pane wins on both counts: it fetches the app directly while the list
// waits on a watch event, so just after a sync starts it knows Running first —
// and sorting by health/sync can move rows out from under the cursor while the
// pane keeps showing the app it was opened for. Acting on anything else lets
// the hint promise a key that then does nothing.
func (m *Model) terminateTarget() (name string, appNamespace *string, phase string) {
	if st := m.state.Events; st != nil && st.Target.AppName != "" && st.Details != nil {
		return terminateTargetFromPane(st)
	}
	name, appNamespace, ok := m.terminateTargetCandidate()
	if !ok {
		return "", nil, ""
	}
	return m.terminateTargetPhase(name, appNamespace)
}

// terminateTargetFromPane reads the target and its phase from the open pane.
func terminateTargetFromPane(st *model.EventsState) (string, *string, string) {
	ns := st.Target.AppNamespace
	var nsPtr *string
	if ns != "" {
		nsPtr = &ns
	}
	return st.Target.AppName, nsPtr, st.Details.Phase
}

// terminateTargetCandidate is the app under the cursor in the apps view, or
// the tree's app in the tree view; ok is false in every other case.
func (m *Model) terminateTargetCandidate() (name string, appNamespace *string, ok bool) {
	switch m.state.Navigation.View {
	case model.ViewApps:
		return m.terminateTargetFromCursor()
	case model.ViewTree:
		if m.state.UI.TreeApp == nil {
			return "", nil, false
		}
		return m.state.UI.TreeApp.Name, m.state.UI.TreeApp.AppNamespace, true
	default:
		return "", nil, false
	}
}

// terminateTargetFromCursor is the app under the cursor in the apps view.
func (m *Model) terminateTargetFromCursor() (name string, appNamespace *string, ok bool) {
	visibleItems := m.getVisibleItemsForCurrentView()
	if m.state.Navigation.SelectedIdx >= len(visibleItems) {
		return "", nil, false
	}
	app, ok := visibleItems[m.state.Navigation.SelectedIdx].(model.App)
	if !ok {
		return "", nil, false
	}
	return app.Name, app.AppNamespace, true
}

// terminateTargetPhase finds the app in the watched list and its phase.
//
// The tree carries only a snapshot of the app, so read the phase from the
// watched list instead. The same name can appear in several application
// namespaces, so both parts of the identity have to match.
func (m *Model) terminateTargetPhase(name string, appNamespace *string) (string, *string, string) {
	for i := range m.state.Apps {
		app := m.state.Apps[i]
		if app.Name != name || !sameAppNamespace(app.AppNamespace, appNamespace) {
			continue
		}
		if app.SyncOp == nil {
			return app.Name, app.AppNamespace, ""
		}
		return app.Name, app.AppNamespace, app.SyncOp.Phase
	}
	return "", nil, ""
}

// sameAppNamespace compares application namespaces, treating unset and empty
// as the same: the tree and the watched list disagree on which they use.
func sameAppNamespace(a, b *string) bool {
	av, bv := "", ""
	if a != nil {
		av = *a
	}
	if b != nil {
		bv = *b
	}
	return av == bv
}

// closeTerminateModal drops the modal state wholesale, so no field survives
// into the next time the modal opens.
func (m *Model) closeTerminateModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.Terminate = nil
}

// handleConfirmTerminateKeys drives the terminate-operation confirmation.
func (m *Model) handleConfirmTerminateKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.state.Modals.Terminate
	if st == nil {
		m.state.Mode = model.ModeNormal
		return m, nil
	}

	switch msg.String() {
	case "q", "esc", "ctrl+c":
		m.closeTerminateModal()
		return m, nil
	case "left", "h":
		st.ConfirmSelected = 0
		return m, nil
	case "right", "l":
		st.ConfirmSelected = 1
		return m, nil
	case "enter":
		if st.ConfirmSelected == 1 {
			m.closeTerminateModal()
			return m, nil
		}
		return m.executeTerminate()
	case "y":
		return m.executeTerminate()
	}
	return m, nil
}

// executeTerminate fires the termination for the confirmed application.
func (m *Model) executeTerminate() (tea.Model, tea.Cmd) {
	st := m.state.Modals.Terminate
	// A second confirmation while the first is in flight would fire a second
	// DELETE for the same operation.
	if st == nil || st.Loading {
		return m, nil
	}
	st.Loading = true
	return m, m.terminateOperation(st.AppName, st.AppNamespace)
}

// handleResourceAction opens the resource actions modal for the selected resource
func (m *Model) handleResourceAction() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View != model.ViewTree || m.treeView == nil {
		return m, nil
	}

	sel, statusCmd := m.resourceActionSelection()
	if statusCmd != nil {
		return m, statusCmd
	}

	target := m.resourceActionTarget(sel)
	m.state.Mode = model.ModeResourceAction
	m.state.Modals.ResourceAction = &model.ResourceActionState{
		Target:  target,
		Loading: true,
	}

	cblog.With("component", "resource-action").Debug("Opening actions modal",
		"app", target.AppName, "kind", target.Kind, "name", target.Name)

	return m, m.loadResourceActions(target)
}

// resourceActionSelection returns the one selected resource, or a status
// command that says why there is none.
func (m *Model) resourceActionSelection() (treeview.ResourceSelection, tea.Cmd) {
	selections := m.treeView.GetSelectedResources()
	if len(selections) == 0 {
		return treeview.ResourceSelection{}, func() tea.Msg {
			return model.StatusChangeMsg{Status: "No resource selected for action"}
		}
	}
	if len(selections) > 1 {
		return treeview.ResourceSelection{}, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Resource actions only work on a single resource"}
		}
	}
	return selections[0], nil
}

// resourceActionTarget identifies the selected resource and its app.
func (m *Model) resourceActionTarget(sel treeview.ResourceSelection) model.ResourceActionTarget {
	return model.ResourceActionTarget{
		AppName:      sel.AppName,
		AppNamespace: m.resourceActionAppNamespace(sel.AppName),
		Group:        sel.Group,
		Version:      sel.Version,
		Kind:         sel.Kind,
		Namespace:    sel.Namespace,
		Name:         sel.Name,
	}
}

// resourceActionAppNamespace resolves AppNamespace using the tree-scoped app
// first — Argo CD apps are not unique by name across ArgoCD namespaces, so a
// first-name-match in m.state.Apps can pick the wrong app.
func (m *Model) resourceActionAppNamespace(appName string) *string {
	if treeApp := m.state.UI.TreeApp; treeApp != nil && treeApp.Name == appName && treeApp.AppNamespace != nil {
		return treeApp.AppNamespace
	}
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == appName {
			return m.state.Apps[i].AppNamespace
		}
	}
	return nil
}

// handleResourceActionKeys handles input when the resource action modal is open.
func (m *Model) handleResourceActionKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.state.Modals.ResourceAction
	if st == nil {
		m.state.Mode = model.ModeNormal
		return m, nil
	}
	key := msg.String()
	if st.Loading || st.Executing {
		m.closeResourceActionOn(key, "q", "esc", "ctrl+c")
		return m, nil
	}
	if len(st.Actions) == 0 {
		m.closeResourceActionOn(key, "enter", "esc", "q", "ctrl+c")
		return m, nil
	}

	// 'q' closes the modal whenever no action starts with 'q' (the common case
	// for argo-rollouts and built-in actions). If a custom action does start
	// with 'q', it stays reachable via type-ahead at the cost of q-close —
	// that's a deliberate trade-off in favor of muscle memory.
	if key == "q" && !anyActionStartsWith(st.Actions, 'q') {
		m.closeResourceActionModal()
		return m, nil
	}
	if handled, cmd := m.handleResourceActionControlKey(st, key); handled {
		return m, cmd
	}
	return m, m.typeAheadResourceAction(st, key)
}

// closeResourceActionOn closes the modal when key is one of keys.
func (m *Model) closeResourceActionOn(key string, keys ...string) {
	for _, k := range keys {
		if k == key {
			m.closeResourceActionModal()
			return
		}
	}
}

func (m *Model) closeResourceActionModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.ResourceAction = nil
}

// handleResourceActionControlKey handles the keys that do not type into the
// filter; handled is false for every other key.
func (m *Model) handleResourceActionControlKey(st *model.ResourceActionState, key string) (handled bool, cmd tea.Cmd) {
	switch key {
	case "ctrl+c":
		m.closeResourceActionModal()
	case "esc":
		m.escapeResourceActionModal(st)
	case "left", "up":
		st.Filter = ""
		if st.SelectedIdx > 0 {
			st.SelectedIdx--
		}
	case "right", "down":
		st.Filter = ""
		if st.SelectedIdx < len(st.Actions)-1 {
			st.SelectedIdx++
		}
	case "enter":
		return true, m.runSelectedResourceAction(st)
	case "backspace":
		// Full reset of the type-ahead buffer (Explorer-style).
		st.Filter = ""
	default:
		return false, nil
	}
	return true, nil
}

// escapeResourceActionModal is a two-stage Esc so a fresh buffer can be
// cleared without losing the modal: first Esc clears any in-flight
// type-ahead, second Esc closes.
func (m *Model) escapeResourceActionModal(st *model.ResourceActionState) {
	if st.Filter != "" {
		st.Filter = ""
		st.FilterSeq++
		return
	}
	m.closeResourceActionModal()
}

func (m *Model) runSelectedResourceAction(st *model.ResourceActionState) tea.Cmd {
	action := st.Actions[st.SelectedIdx]
	st.Executing = true
	st.Error = ""
	return m.executeResourceAction(st.Target, action)
}

// typeAheadResourceAction: any printable single rune extends the buffer and
// jumps to the first action whose name matches as a case-insensitive prefix.
// If nothing matches the keypress is dropped silently.
func (m *Model) typeAheadResourceAction(st *model.ResourceActionState, key string) tea.Cmd {
	if len(key) != 1 || !isResourceActionFilterRune(rune(key[0])) {
		return nil
	}
	candidate := st.Filter + strings.ToLower(string(rune(key[0])))
	matchIdx := firstResourceActionMatch(st.Actions, candidate)
	if matchIdx < 0 {
		return nil
	}
	st.Filter = candidate
	st.SelectedIdx = matchIdx
	st.FilterSeq++
	return m.resourceActionFilterDecay(st)
}

// resourceActionFilterDecay clears the type-ahead buffer after a short idle
// period. The tick carries the target, epoch and sequence of this key press.
func (m *Model) resourceActionFilterDecay(st *model.ResourceActionState) tea.Cmd {
	seq := st.FilterSeq
	target := st.Target
	epoch := m.switchEpoch
	return tea.Tick(800*time.Millisecond, func(time.Time) tea.Msg {
		return model.ResourceActionFilterDecayMsg{
			Target:      target,
			SwitchEpoch: epoch,
			Seq:         seq,
		}
	})
}

func isResourceActionFilterRune(r rune) bool {
	if r >= 'a' && r <= 'z' {
		return true
	}
	if r >= 'A' && r <= 'Z' {
		return true
	}
	if r >= '0' && r <= '9' {
		return true
	}
	switch r {
	case '-', '_', '.':
		return true
	}
	return false
}

func anyActionStartsWith(actions []string, c rune) bool {
	for _, a := range actions {
		if a == "" {
			continue
		}
		if strings.ToLower(a)[0] == byte(c) {
			return true
		}
	}
	return false
}

func firstResourceActionMatch(actions []string, prefix string) int {
	if prefix == "" {
		if len(actions) == 0 {
			return -1
		}
		return 0
	}
	lower := strings.ToLower(prefix)
	for i, a := range actions {
		if strings.HasPrefix(strings.ToLower(a), lower) {
			return i
		}
	}
	return -1
}

// handleAuthRequiredModeKeys handles input when authentication is required
func (m *Model) handleAuthRequiredModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, func() tea.Msg { return model.QuitMsg{} }
	case "l":
		return m, m.authModeKeyOpenLogsPager()
	}
	return m, nil
}

func (m *Model) authModeKeyOpenLogsPager() tea.Cmd {
	logFile := os.Getenv("ARGONAUT_LOG_FILE")
	if strings.TrimSpace(logFile) == "" {
		return func() tea.Msg { return model.ApiErrorMsg{Message: "No logs available"} }
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		return func() tea.Msg { return model.ApiErrorMsg{Message: "No logs available"} }
	}

	highlightedContent := authModeKeyHighlightNonBlankLines(string(data))

	return m.openTextPager("Logs", highlightedContent)
}

func authModeKeyHighlightNonBlankLines(text string) string {
	lines := strings.Split(text, "\n")
	var highlightedLines []string
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			highlightedLines = append(highlightedLines, HighlightLogLine(line))
		} else {
			highlightedLines = append(highlightedLines, line)
		}
	}
	return strings.Join(highlightedLines, "\n")
}

// handleErrorModeKeys handles input when in error mode
func (m *Model) handleErrorModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		return m.errorModeKeyClose()
	case "l":
		m.errorModeKeyClearError()
		return m, m.errorModeKeyOpenLogsPager()
	}
	return m, nil
}

func (m *Model) errorModeKeyClose() (tea.Model, tea.Cmd) {
	// If no apps have been loaded (initial load failed), exit the application
	// Otherwise, clear error state and return to normal mode
	if len(m.state.Apps) == 0 {
		return m, func() tea.Msg { return model.QuitMsg{} }
	}

	m.errorModeKeyClearError()
	m.state.Mode = model.ModeNormal
	return m, nil
}

func (m *Model) errorModeKeyClearError() {
	m.state.CurrentError = nil
	if m.state.ErrorState != nil {
		m.state.ErrorState.Current = nil
	}
}

func (m *Model) errorModeKeyOpenLogsPager() tea.Cmd {
	logContent := m.readLogContent()
	lines := strings.Split(logContent, "\n")
	highlightedLines := make([]string, 0, len(lines))
	for _, line := range lines {
		highlightedLines = append(highlightedLines, HighlightLogLine(line))
	}
	highlightedContent := strings.Join(highlightedLines, "\n")
	return m.openTextPager("Logs", highlightedContent)
}

// handleConnectionErrorModeKeys handles input when in connection error mode
func (m *Model) handleConnectionErrorModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		// Exit application when there's no connection
		return m, func() tea.Msg { return model.QuitMsg{} }
	case "esc":
		// Return to normal mode from connection error (for retry attempts)
		m.state.Mode = model.ModeNormal
		return m, nil
	case "l":
		// Open system logs view to help debug connection issues
		// Open logs in ov pager with syntax highlighting
		logContent := m.readLogContent()
		// Apply syntax highlighting
		lines := strings.Split(logContent, "\n")
		highlightedLines := make([]string, 0, len(lines))
		for _, line := range lines {
			highlightedLines = append(highlightedLines, HighlightLogLine(line))
		}
		highlightedContent := strings.Join(highlightedLines, "\n")
		return m, m.openTextPager("Logs", highlightedContent)
	}
	return m, nil
}

// handleCoreDetectedModeKeys handles input when core mode is detected
func (m *Model) handleCoreDetectedModeKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c", "esc":
		// Exit application
		return m, func() tea.Msg { return model.QuitMsg{} }
	}
	// Ignore other keys including ":" to prevent command mode
	return m, nil
}

// Helper function to get visible items for current view
func (m *Model) getVisibleItemsForCurrentView() []interface{} {
	// Delegate to shared computation used by the view
	return m.getVisibleItems()
}

// handleKeyMsg centralizes keyboard handling and delegates to mode/view handlers
func (m *Model) handleKeyMsg(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Global kill: always quit on Ctrl+C
	if msg.String() == "ctrl+c" {
		return m, func() tea.Msg { return model.QuitMsg{} }
	}

	if m.escapeDebounced(msg) {
		return m, nil
	}

	if next, cmd, handled := m.routeNavigationKey(msg); handled {
		return next, cmd
	}

	// Mode-specific handling (non-navigation keys only for modes that support navigation)
	if next, cmd, handled := m.routeModeKey(msg); handled {
		return next, cmd
	}

	// Tree view keys when in normal mode.
	// Navigation keys (up/k, down/j, pgup, pgdown, g, G) are handled by the centralized router.
	if m.state.Navigation.View == model.ViewTree {
		return m.handleTreeViewKeys(msg)
	}

	return m.handleNormalModeGlobalKeys(msg)
}

// escapeDebounced reports whether msg is an esc within 100 ms of the last
// one, which the global debounce drops to prevent rapid consecutive escape
// key presses. An esc that passes is stamped.
func (m *Model) escapeDebounced(msg tea.KeyMsg) bool {
	if msg.String() != "esc" {
		return false
	}
	now := time.Now().UnixMilli()
	const GLOBAL_ESCAPE_DEBOUNCE_MS = 100

	if now-m.state.Navigation.LastEscPressed < GLOBAL_ESCAPE_DEBOUNCE_MS {
		return true
	}

	m.state.Navigation.LastEscPressed = now
	return false
}

// routeNavigationKey is the centralized navigation interception: the
// navigation keys (up/k, down/j, pgup, pgdown, g, G) are handled here for all
// modes that support list navigation, so mode-specific handlers only handle
// non-navigation keys. handled is false when navigation is not supported:
// the key falls through to the mode-specific handler.
func (m *Model) routeNavigationKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	if !isNavigationKey(msg) {
		return m, nil, false
	}
	ctx := m.getNavigatorContext()
	if !ctx.SupportsNavigation {
		return m, nil, false
	}
	return keyHandled(m.executeNavigation(ctx, msg))
}

// keyHandled marks the result of a key handler as handled, for the routers
// that try the next handler when a key is not theirs.
func keyHandled(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd, bool) {
	return next, cmd, true
}

// routeModeKey sends msg to the handler of the current mode. handled is
// false in a mode without its own handler, such as normal mode.
func (m *Model) routeModeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	if next, cmd, handled := m.routeInputModeKey(msg); handled {
		return next, cmd, true
	}
	return m.routeModalModeKey(msg)
}

// routeInputModeKey routes the modes that take text or confirm an action.
func (m *Model) routeInputModeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch m.state.Mode {
	case model.ModeSearch:
		return keyHandled(m.handleSearchModeKeys(msg))
	case model.ModeCommand:
		return keyHandled(m.handleCommandModeKeys(msg))
	case model.ModeTheme:
		return keyHandled(m.handleThemeModeKeys(msg))
	case model.ModeHelp:
		return keyHandled(m.handleHelpModeKeys(msg))
	case model.ModeNoDiff:
		return keyHandled(m.handleNoDiffModeKeys(msg))
	case model.ModeConfirmSync:
		return keyHandled(m.handleConfirmSyncKeys(msg))
	case model.ModeRollback:
		return keyHandled(m.handleRollbackModeKeys(msg))
	case model.ModeConfirmAppDelete:
		return keyHandled(m.handleConfirmAppDeleteKeys(msg))
	case model.ModeConfirmResourceDelete:
		return keyHandled(m.handleConfirmResourceDeleteKeys(msg))
	case model.ModeConfirmResourceSync:
		return keyHandled(m.handleConfirmResourceSyncKeys(msg))
	case model.ModeConfirmTerminate:
		return keyHandled(m.handleConfirmTerminateKeys(msg))
	case model.ModeConfirmSyncPolicy:
		return keyHandled(m.handleConfirmSyncPolicyKeys(msg))
	}
	return m, nil, false
}

// routeModalModeKey routes the modes of modals, errors and upgrades.
func (m *Model) routeModalModeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch m.state.Mode {
	case model.ModeResourceAction:
		return keyHandled(m.handleResourceActionKeys(msg))
	case model.ModeDiff:
		return keyHandled(m.handleDiffModeKeys(msg))
	case model.ModeAuthRequired:
		return keyHandled(m.handleAuthRequiredModeKeys(msg))
	case model.ModeError:
		return keyHandled(m.handleErrorModeKeys(msg))
	case model.ModeConnectionError:
		return keyHandled(m.handleConnectionErrorModeKeys(msg))
	case model.ModeCoreDetected:
		return keyHandled(m.handleCoreDetectedModeKeys(msg))
	case model.ModeUpgrade:
		return keyHandled(m.handleUpgradeModeKeys(msg))
	case model.ModeUpgradeError:
		return keyHandled(m.handleUpgradeErrorModeKeys(msg))
	case model.ModeUpgradeSuccess:
		return keyHandled(m.handleUpgradeSuccessModeKeys(msg))
	case model.ModeK9sContextSelect:
		return keyHandled(m.handleK9sContextSelectKeys(msg))
	case model.ModeK9sError:
		return keyHandled(m.handleK9sErrorModeKeys(msg))
	case model.ModeDefaultViewWarning:
		return keyHandled(m.handleDefaultViewWarningModeKeys(msg))
	}
	return m, nil, false
}

// handleTreeViewKeys handles the tree view's hotkeys — also delegated to by
// the side pane, which passes through anything it does not own.
func (m *Model) handleTreeViewKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if next, cmd, handled := m.handleTreeMoveKey(msg); handled {
		return next, cmd
	}
	if next, cmd, handled := m.handleTreeActionKey(msg); handled {
		return next, cmd
	}
	if m.treeView != nil {
		_, cmd := m.treeView.Update(msg)
		return m, cmd
	}
	return m, nil
}

// handleTreeMoveKey handles the tree keys that move: the side pane's scroll,
// leaving the tree, the tree filter and its matches, enter and expand/collapse.
func (m *Model) handleTreeMoveKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "u", "shift+down":
		// Scroll the side pane; u/i mirror j/k from one row up
		return keyHandled(m.scrollTreePaneDown())
	case "i", "shift+up":
		return keyHandled(m.scrollTreePaneUp())
	case "q":
		return keyHandled(m.leaveTreeForApps())
	case "esc":
		// Delegate to handleEscape which handles app-of-apps back-navigation
		return keyHandled(m.handleEscape())
	case "/":
		return keyHandled(m.handleEnterSearchMode())
	case "n":
		return keyHandled(m.nextTreeMatch())
	case "N":
		return keyHandled(m.prevTreeMatch())
	case "enter":
		return keyHandled(m.handleTreeEnter())
	case "left", "h", "right", "l":
		return keyHandled(m.toggleTreeExpansion(msg))
	case "e":
		return keyHandled(m.toggleTreeEventsPane())
	}
	return m, nil, false
}

// handleTreeActionKey handles the tree keys that open a modal, a mode or k9s.
func (m *Model) handleTreeActionKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "K":
		return keyHandled(m.handleOpenK9s())
	case "d":
		return keyHandled(m.handleResourceDiff())
	case " ", "space":
		return keyHandled(m.toggleTreeResourceSelection())
	case "ctrl+d":
		return keyHandled(m.handleResourceDelete())
	case "ctrl+s":
		return keyHandled(m.handleSyncPolicy())
	case "s":
		return keyHandled(m.handleResourceSync())
	case "a":
		// Open resource actions modal (Rollouts promote/abort/restart/etc.)
		return keyHandled(m.handleResourceAction())
	case ":":
		return keyHandled(m.handleEnterCommandMode())
	case "R":
		// Roll back the hovered child Application, or the tree's app
		return keyHandled(m.handleRollback())
	case "t":
		return keyHandled(m.handleTerminateOperation())
	case "?":
		return keyHandled(m.handleShowHelp())
	}
	return m, nil, false
}

// scrollTreePaneDown scrolls the open side pane one row down.
func (m *Model) scrollTreePaneDown() (tea.Model, tea.Cmd) {
	if st := m.state.Events; st != nil {
		st.Offset++
	}
	return m, nil
}

// scrollTreePaneUp scrolls the open side pane one row up, to row 0 at most.
func (m *Model) scrollTreePaneUp() (tea.Model, tea.Cmd) {
	if st := m.state.Events; st != nil {
		st.Offset = max(0, st.Offset-1)
	}
	return m, nil
}

// leaveTreeForApps clears the filter, drops any app-of-apps back stack, and
// returns to the apps list.
func (m *Model) leaveTreeForApps() (tea.Model, tea.Cmd) {
	if m.treeView != nil {
		m.treeView.ClearFilter()
	}
	m.rollbackWatchApp = nil
	m.state.SavedNavigation = nil
	m = m.safeChangeView(model.ViewApps)
	visibleItems := m.getVisibleItemsForCurrentView()
	m.state.Navigation.SelectedIdx = m.navigationService.ValidateBounds(
		m.state.Navigation.SelectedIdx,
		len(visibleItems),
	)
	return m, nil
}

// nextTreeMatch moves to the next match of the tree filter.
func (m *Model) nextTreeMatch() (tea.Model, tea.Cmd) {
	if m.treeView != nil && m.treeView.MatchCount() > 0 {
		m.treeView.NextMatch()
		m.treeNav.SetCursor(m.treeView.SelectedIndex())
	}
	return m, nil
}

// prevTreeMatch moves to the previous match of the tree filter.
func (m *Model) prevTreeMatch() (tea.Model, tea.Cmd) {
	if m.treeView != nil && m.treeView.MatchCount() > 0 {
		m.treeView.PrevMatch()
		m.treeNav.SetCursor(m.treeView.SelectedIndex())
	}
	return m, nil
}

// handleTreeEnter navigates to the app of a child Application node;
// everywhere else it opens the events pane (root row → app events).
func (m *Model) handleTreeEnter() (tea.Model, tea.Cmd) {
	if m.treeView == nil {
		return m, nil
	}
	_, kind, childNamespace, childName, ok := m.treeView.SelectedResource()
	if ok && kind == "Application" && !m.treeView.IsSelectedSyntheticRoot() {
		return m.handleNavigateToChildApp(childName, childNamespace)
	}
	return m.handleShowEvents()
}

// toggleTreeExpansion lets the tree view expand or collapse the selected
// row, then syncs treeNav: the item count may have changed.
func (m *Model) toggleTreeExpansion(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.treeView == nil {
		return m, nil
	}
	updatedModel, _ := m.treeView.Update(msg)
	m.treeView = updatedModel.(*treeview.TreeView)
	newLine := m.treeView.SelectedIndex()
	if s, ok := interface{}(m.treeView).(interface{ SelectedLineIndex() int }); ok {
		newLine = s.SelectedLineIndex()
	}
	m.treeNav.SetItemCount(m.treeView.VisibleCount())
	m.treeNav.SetViewportHeight(m.treeViewportHeight())
	m.treeNav.SetCursor(newLine)
	return m, nil
}

// toggleTreeEventsPane closes the events pane, or opens it for the selected row.
func (m *Model) toggleTreeEventsPane() (tea.Model, tea.Cmd) {
	if m.state.Events != nil {
		m.closePane()
		return m, nil
	}
	return m.handleShowEvents()
}

// toggleTreeResourceSelection toggles the selected resource for delete. A
// Missing resource cannot be selected; the status line says so.
func (m *Model) toggleTreeResourceSelection() (tea.Model, tea.Cmd) {
	if m.treeView == nil {
		return m, nil
	}
	if !m.treeView.ToggleSelection() && m.treeView.CurrentResourceIsMissing() {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Cannot select: resource is missing"}
		}
	}
	return m, nil
}

// handleNormalModeGlobalKeys handles the list views' global hotkeys.
// Navigation keys (up/k, down/j, pgup, pgdown, g, G) are handled by the centralized router.
func (m *Model) handleNormalModeGlobalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if next, cmd, handled := m.handleListGlobalKey(msg); handled {
		return next, cmd
	}
	if next, cmd, handled := m.handleAppsViewKey(msg); handled {
		return next, cmd
	}
	return m, nil
}

// handleListGlobalKey handles the hotkeys that work in every list view.
func (m *Model) handleListGlobalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		return m, func() tea.Msg { return model.QuitMsg{} }, true
	case " ", "space":
		return keyHandled(m.handleToggleSelection())
	case "enter":
		return keyHandled(m.handleDrillDown())
	case "/":
		return keyHandled(m.handleEnterSearchMode())
	case ":":
		return keyHandled(m.handleEnterCommandMode())
	case "?":
		return keyHandled(m.handleShowHelp())
	case "R":
		return keyHandled(m.handleRollback())
	case "esc":
		return keyHandled(m.handleEscape())
	case "Z":
		return keyHandled(m.handleQuitChordZ())
	case "Q":
		return keyHandled(m.handleQuitChordQ())
	}
	return m, nil, false
}

// handleAppsViewKey handles the hotkeys for the apps view's selected app;
// handled is false in the other list views, where they do nothing.
func (m *Model) handleAppsViewKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	if m.state.Navigation.View != model.ViewApps {
		return m, nil, false
	}
	switch msg.String() {
	case "s":
		return keyHandled(m.handleSyncModal())
	case "r":
		return keyHandled(m.handleOpenResourcesForSelection())
	case "t":
		return keyHandled(m.handleTerminateOperation())
	case "d":
		return keyHandled(m.handleOpenDiffForSelection())
	case "K":
		// Open Application CR in k9s (apps view)
		return keyHandled(m.handleOpenAppK9s())
	case "ctrl+d":
		return keyHandled(m.handleAppDelete())
	case "ctrl+s":
		// Sync policy dialog for the current app, or every selected app
		return keyHandled(m.handleSyncPolicy())
	}
	return m, nil, false
}

// handleQuitChordZ quits on ZZ (save and quit, like vim): a second Z within
// 500 ms. A first Z only stamps its time.
func (m *Model) handleQuitChordZ() (tea.Model, tea.Cmd) {
	now := time.Now().UnixMilli()
	if m.state.Navigation.LastZPressed > 0 && now-m.state.Navigation.LastZPressed < 500 {
		return m, func() tea.Msg { return model.QuitMsg{} }
	}
	m.state.Navigation.LastZPressed = now
	return m, nil
}

// handleQuitChordQ quits on ZQ (quit without saving, like vim): a Q within
// 500 ms of a Z. It resets the Z state.
func (m *Model) handleQuitChordQ() (tea.Model, tea.Cmd) {
	now := time.Now().UnixMilli()
	if m.state.Navigation.LastZPressed > 0 && now-m.state.Navigation.LastZPressed < 500 {
		m.state.Navigation.LastZPressed = 0
		return m, func() tea.Msg { return model.QuitMsg{} }
	}
	return m, nil
}

// handleOpenResourcesForSelection opens the resources (tree) view for the selected app
func (m *Model) handleOpenResourcesForSelection() (tea.Model, tea.Cmd) {
	selected := openSelectionCheckedNames(m.state.Selections.SelectedApps)
	if len(selected) > 1 {
		return m, m.openResourcesForCheckedApps(selected)
	}
	items := m.getVisibleItemsForCurrentView()
	if len(items) == 0 || m.state.Navigation.SelectedIdx >= len(items) {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for resources"} }
	}
	app, ok := items[m.state.Navigation.SelectedIdx].(model.App)
	if !ok {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for resources"}
		}
	}
	return m, m.openResourcesForApp(app)
}

func openSelectionCheckedNames(sel map[string]bool) []string {
	selected := make([]string, 0, len(sel))
	for name, ok := range sel {
		if ok {
			selected = append(selected, name)
		}
	}
	return selected
}

func (m *Model) openResourcesForCheckedApps(selected []string) tea.Cmd {
	m.resetOpenResourcesTree()
	// Clear single-app tracker (multi-app tree has no single owner)
	m.clearTreeApp()
	m.treeLoading = true
	var cmds []tea.Cmd
	for _, name := range selected {
		app := m.openResourcesAppByName(name)
		cmds = append(cmds, m.startLoadingResourceTree(app))
		cmds = append(cmds, m.startWatchingResourceTree(app))
	}
	cmds = append(cmds, m.consumeTreeEvent())
	return tea.Batch(cmds...)
}

func (m *Model) openResourcesAppByName(name string) model.App {
	for i := range m.state.Apps {
		if m.state.Apps[i].Name == name {
			return m.state.Apps[i]
		}
	}
	return model.App{Name: name}
}

func (m *Model) openResourcesForApp(app model.App) tea.Cmd {
	m.resetOpenResourcesTree()
	m.setTreeApp(app)
	m.treeLoading = true
	return tea.Batch(m.startLoadingResourceTree(app), m.startWatchingResourceTree(app), m.consumeTreeEvent())
}

func (m *Model) resetOpenResourcesTree() {
	m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.SaveNavigationState()
	m.state.Navigation.View = model.ViewTree
}

// handleNavigateToChildApp navigates from the current tree view to a child application's tree view.
// Used in app-of-apps pattern when Enter is pressed on a child Application node.
func (m *Model) handleNavigateToChildApp(appName string, appNamespace string) (tea.Model, tea.Cmd) {
	app := m.findAppByNameAndNamespace(appName, appNamespace)
	if app == nil {
		return m, func() tea.Msg {
			if appNamespace != "" {
				return model.StatusChangeMsg{Status: fmt.Sprintf("Application %q in namespace %q not found", appName, appNamespace)}
			}
			return model.StatusChangeMsg{Status: fmt.Sprintf("Application %q not found", appName)}
		}
	}
	m.state.SaveNavigationState()
	m = m.cleanupTreeWatchers()
	m.treeView = m.newTreeView()
	m.treeNav.Reset()
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(*app)
	m.treeLoading = true
	return m, tea.Batch(m.startLoadingResourceTree(*app), m.startWatchingResourceTree(*app), m.consumeTreeEvent())
}

func (m *Model) findAppByNameAndNamespace(name string, namespace string) *model.App {
	var fallback *model.App
	for i := range m.state.Apps {
		app := &m.state.Apps[i]
		if app.Name != name {
			continue
		}
		if namespace == "" && fallback == nil {
			fallback = app
		}
		if namespace == "" {
			continue
		}
		if app.AppNamespace != nil && *app.AppNamespace == namespace {
			return app
		}
	}
	return fallback
}

func (m *Model) currentTreeAppNamespace() *string {
	if m.state.UI.TreeApp == nil {
		return nil
	}
	return m.state.UI.TreeApp.AppNamespace
}

// handleResourceDiff shows the diff for the currently selected resource in tree view
func (m *Model) handleResourceDiff() (*Model, tea.Cmd) {
	if m.treeView == nil {
		return m, nil
	}

	group, kind, namespace, name, ok := m.treeView.SelectedResource()
	if !ok {
		return m, nil
	}

	res := ResourceIdentifier{Group: group, Kind: kind, Namespace: namespace, Name: name}
	switch {
	case kind == "Application" && m.treeView.IsSelectedSyntheticRoot():
		return m, m.resourceDiffOfViewedApp(name)
	case kind == "Application":
		return m, m.resourceDiffOfChildApp(res)
	}
	return m, m.resourceDiffOfResource(res)
}

func (m *Model) resourceDiffOfViewedApp(name string) tea.Cmd {
	m.markDiffStateLoading()
	return m.startDiffSession(name, m.currentTreeAppNamespace())
}

func (m *Model) resourceDiffOfChildApp(res ResourceIdentifier) tea.Cmd {
	// Child Application CR (app-of-apps): show diff of the Application CR itself
	// as a resource within the parent app
	parentApp := m.treeView.SelectedNodeApp()
	if parentApp == "" {
		return func() tea.Msg {
			return model.StatusChangeMsg{Status: "Could not determine parent application name"}
		}
	}
	m.markDiffStateLoading()
	res.AppName = parentApp
	res.AppNamespace = m.currentTreeAppNamespace()
	return m.startResourceDiffSession(res)
}

func (m *Model) resourceDiffOfResource(res ResourceIdentifier) tea.Cmd {
	appName := m.resourceDiffAppName()
	if appName == "" {
		return func() tea.Msg { return model.StatusChangeMsg{Status: "Could not determine application name"} }
	}

	m.markDiffStateLoading()

	var treeAppNS *string
	if m.state.UI.TreeApp != nil {
		treeAppNS = m.state.UI.TreeApp.AppNamespace
	}
	res.AppName = appName
	res.AppNamespace = treeAppNS
	return m.startResourceDiffSession(res)
}

func (m *Model) resourceDiffAppName() string {
	if m.state.UI.TreeApp != nil {
		return m.state.UI.TreeApp.Name
	}
	if m.treeView != nil {
		return m.treeView.GetAppName()
	}
	return ""
}

func (m *Model) markDiffStateLoading() {
	if m.state.Diff == nil {
		m.state.Diff = &model.DiffState{}
	}
	m.state.Diff.Loading = true
}

// handleOpenK9s opens k9s for the currently selected resource in tree view
func (m *Model) handleOpenK9s() (tea.Model, tea.Cmd) {
	if m.treeView == nil {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No resource selected"} }
	}

	_, kind, namespace, name, ok := m.treeView.SelectedResource()
	if !ok {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "No resource selected"} }
	}

	if kind == "Application" {
		return m.openK9sForApplicationCR(name)
	}

	return m.k9sOpenResource(kind, namespace, name)
}

func (m *Model) k9sOpenResource(kind, namespace, name string) (tea.Model, tea.Cmd) {
	cblog.With("component", "k9s").Debug("Opening k9s for resource",
		"kind", kind,
		"namespace", namespace,
		"name", name)

	context, contextFound := m.k9sOpenTreeAppContext()

	// If we couldn't auto-detect the context, show the context picker
	// IMPORTANT: Always prompt user to select - never auto-select to prevent
	// accidentally operating on the wrong cluster
	if !contextFound {
		return m.showK9sContextPicker(kind, namespace, name)
	}

	return m, m.openK9s(K9sResourceParams{
		Kind:      kind,
		Namespace: namespace,
		Context:   context,
		Name:      name,
	})
}

func (m *Model) k9sOpenTreeAppContext() (string, bool) {
	if m.state.UI.TreeApp == nil {
		return "", false
	}
	// Use name + AppNamespace to disambiguate when multiple apps share the same name.
	app := m.findAppByNameAndNamespace(m.state.UI.TreeApp.Name, k9sOpenTreeAppNamespace(m.state.UI.TreeApp))
	if app == nil || app.ClusterID == nil {
		return "", false
	}
	clusterID := *app.ClusterID
	ctx, err := m.findK9sContext(clusterID)
	if err != nil {
		cblog.With("component", "k9s").Debug("Could not find context for cluster",
			"clusterID", clusterID, "err", err)
		return "", false
	}
	return ctx, true
}

func k9sOpenTreeAppNamespace(treeApp *model.TreeAppInfo) string {
	if treeApp.AppNamespace == nil {
		return ""
	}
	return *treeApp.AppNamespace
}

// openK9sForApplicationCR opens k9s for an ArgoCD Application CR.
// We always show the context picker because we don't know which kubeconfig
// context maps to the ArgoCD management cluster.
func (m *Model) openK9sForApplicationCR(appName string) (tea.Model, tea.Cmd) {
	// Default to "argocd" — the standard ArgoCD installation namespace.
	// Override only when the app is found with an explicit AppNamespace.
	namespace := "argocd"
	usingDefault := true
	for i := range m.state.Apps {
		if m.state.Apps[i].Name != appName {
			continue
		}
		if m.state.Apps[i].AppNamespace != nil {
			namespace = *m.state.Apps[i].AppNamespace
			usingDefault = false
		}
		break
	}

	cblog.With("component", "k9s").Debug("Opening k9s for Application CR",
		"name", appName, "namespace", namespace, "usingDefault", usingDefault)

	return m.showK9sContextPicker("Application", namespace, appName)
}

// showK9sContextPicker loads kubeconfig contexts and shows the context picker UI.
// Falls back to launching k9s without a context if no contexts are available.
func (m *Model) showK9sContextPicker(kind, namespace, name string) (tea.Model, tea.Cmd) {
	contexts, err := kubeconfig.ListContextNames()
	if err != nil || len(contexts) == 0 {
		cblog.With("component", "k9s").Warn("Could not load kubeconfig contexts", "err", err)
		return m, m.openK9s(K9sResourceParams{
			Kind:      kind,
			Namespace: namespace,
			Name:      name,
		})
	}

	m.k9sContextOptions = contexts
	// Pre-select current context for convenience so users who haven't
	// switched contexts can just press Enter
	m.k9sContextSelected = k9sPickerCurrentIndex(contexts)
	m.k9sPendingKind = kind
	m.k9sPendingNamespace = namespace
	m.k9sPendingName = name
	m.state.Mode = model.ModeK9sContextSelect
	return m, nil
}

func k9sPickerCurrentIndex(contexts []string) int {
	kc, kcErr := kubeconfig.Load()
	if kcErr != nil {
		return 0
	}
	current := kc.GetCurrentContext()
	if current == "" {
		return 0
	}
	for i, c := range contexts {
		if c == current {
			return i
		}
	}
	return 0
}

// handleOpenAppK9s opens k9s for the Application CR from the app list view
func (m *Model) handleOpenAppK9s() (tea.Model, tea.Cmd) {
	if m.state.Navigation.View != model.ViewApps {
		return m, nil
	}

	visibleItems := m.getVisibleItemsForCurrentView()
	if len(visibleItems) == 0 {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "No applications visible"}
		}
	}

	idx := m.state.Navigation.SelectedIdx
	if idx < 0 || idx >= len(visibleItems) {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "No application selected"}
		}
	}

	app, ok := visibleItems[idx].(model.App)
	if !ok {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Selected item is not an application"}
		}
	}

	return m.openK9sForApplicationCR(app.Name)
}

// handleK9sContextSelectKeys handles input when selecting a kubeconfig context for k9s
func (m *Model) handleK9sContextSelectKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if len(m.k9sContextOptions) == 0 {
		m.state.Mode = model.ModeNormal
		return m, nil
	}

	switch msg.String() {
	case "q", "esc":
		m.k9sPickerKeyClear()
		return m, nil
	case "up", "k":
		m.k9sPickerKeyUp()
		return m, nil
	case "down", "j":
		m.k9sPickerKeyDown()
		return m, nil
	case "enter":
		return m, m.k9sPickerKeyLaunch()
	}

	return m, nil
}

func (m *Model) k9sPickerKeyClear() {
	m.state.Mode = model.ModeNormal
	m.k9sContextOptions = nil
	m.k9sPendingKind = ""
	m.k9sPendingNamespace = ""
	m.k9sPendingName = ""
}

func (m *Model) k9sPickerKeyUp() {
	if m.k9sContextSelected > 0 {
		m.k9sContextSelected--
	}
}

func (m *Model) k9sPickerKeyDown() {
	if m.k9sContextSelected < len(m.k9sContextOptions)-1 {
		m.k9sContextSelected++
	}
}

func (m *Model) k9sPickerKeyLaunch() tea.Cmd {
	selectedContext := m.k9sContextOptions[m.k9sContextSelected]
	kind := m.k9sPendingKind
	namespace := m.k9sPendingNamespace
	name := m.k9sPendingName

	m.k9sPickerKeyClear()

	return m.openK9s(K9sResourceParams{
		Kind:      kind,
		Namespace: namespace,
		Context:   selectedContext,
		Name:      name,
	})
}

// findK9sContext tries to find a kubeconfig context for the given cluster ID.
// It only returns a match for EXACT matches to prevent accidentally opening
// the wrong cluster. If no exact match is found, the caller should prompt the user.
func (m *Model) findK9sContext(clusterID string) (string, error) {
	kc, err := kubeconfig.Load()
	if err != nil {
		return "", err
	}

	// in-cluster uses https://kubernetes.default.svc which doesn't map to any
	// external kubeconfig URL, so auto-detection is unreliable. The user's
	// current-context may have been switched to a different cluster.
	// Force the context picker so the user explicitly confirms.
	if clusterID == "in-cluster" {
		return "", fmt.Errorf("in-cluster apps require manual context selection")
	}

	// Only accept exact name match - no fuzzy or partial matching
	// This is intentionally strict to prevent opening wrong clusters
	if ctx, found := kc.FindContextByName(clusterID); found {
		return ctx, nil
	}

	return "", fmt.Errorf("no exact context match found for cluster: %s", clusterID)
}

// handleOpenDiffForSelection opens the diff for the selected app
func (m *Model) handleOpenDiffForSelection() (tea.Model, tea.Cmd) {
	selected := openSelectionCheckedNames(m.state.Selections.SelectedApps)

	cblog.With("component", "diff").Debug("handleOpenDiffForSelection",
		"selected_apps", selected,
		"selected_count", len(selected),
		"cursor_idx", m.state.Navigation.SelectedIdx)

	if len(selected) > 1 {
		return m, func() tea.Msg { return model.StatusChangeMsg{Status: "Cannot show diff for multiple apps"} }
	}
	appName, appNamespace, failed := m.openDiffTarget(selected)
	if failed != nil {
		return m, failed
	}

	cblog.With("component", "diff").Debug("Starting diff session", "app", appName)
	m.markDiffStateLoading()
	return m, m.startDiffSession(appName, appNamespace)
}

func (m *Model) openDiffTarget(selected []string) (string, *string, tea.Cmd) {
	if len(selected) == 1 {
		appName, appNamespace := m.openDiffCheckedApp(selected[0])
		return appName, appNamespace, nil
	}
	return m.openDiffCursorApp()
}

func (m *Model) openDiffCheckedApp(appName string) (string, *string) {
	var appNamespace *string
	if found := m.findAppByNameAndNamespace(appName, ""); found != nil {
		appNamespace = found.AppNamespace
	}
	cblog.With("component", "diff").Debug("Using single selected app", "app", appName)
	return appName, appNamespace
}

func (m *Model) openDiffCursorApp() (string, *string, tea.Cmd) {
	items := m.getVisibleItemsForCurrentView()
	if len(items) == 0 || m.state.Navigation.SelectedIdx >= len(items) {
		return "", nil, func() tea.Msg { return model.StatusChangeMsg{Status: "No app selected for diff"} }
	}
	app, ok := items[m.state.Navigation.SelectedIdx].(model.App)
	if !ok {
		return "", nil, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Navigate to apps view first to select an app for diff"}
		}
	}
	cblog.With("component", "diff").Debug("Using cursor position", "app", app.Name, "idx", m.state.Navigation.SelectedIdx)
	return app.Name, app.AppNamespace, nil
}
