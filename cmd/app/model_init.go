package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/autocomplete"
	"github.com/darksworm/argonaut/pkg/config"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
	"github.com/darksworm/argonaut/pkg/tui/listnav"
	"github.com/darksworm/argonaut/pkg/tui/selection"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func NewModel(cfg *config.ArgonautConfig) *Model {
	// Use default config if none provided
	if cfg == nil {
		cfg = config.GetDefaultConfig()
	}

	m := &Model{
		config:  cfg,
		ready:   false,
		err:     nil,
		now:     time.Now,
		spinner: newModelSpinner(),
		program: nil,
		inPager: false,
	}
	m.initModelTables()
	m.initModelServices()
	m.state = model.NewAppState()
	m.pendingDefaultViewScope = applyConfigDefaultView(cfg, m.state)
	m.initModelNavigation()
	return m
}

// newModelSpinner is the loading spinner of a new model.
func newModelSpinner() spinner.Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(magentaBright)
	return s
}

// initModelTables gives a new model its list tables.
func (m *Model) initModelTables() {
	m.appsTable = newAppsTable()
	m.clustersTable = newSimpleTable()
	m.namespacesTable = newSimpleTable()
	m.projectsTable = newSimpleTable()
}

// initModelServices gives a new model its services and input helpers.
func (m *Model) initModelServices() {
	m.updateService = services.NewUpdateService(services.UpdateServiceConfig{
		HTTPClient:       nil, // Use default HTTP client
		GitHubRepo:       "darksworm/argonaut",
		CheckIntervalMin: 60, // Check every hour
	})
	m.argoService = services.NewArgoApiService(nil)
	m.navigationService = services.NewNavigationService()
	m.statusService = services.NewStatusService(services.StatusServiceConfig{Handler: createFileStatusHandler(), DebugEnabled: true})
	m.inputComponents = NewInputComponents()
	m.autocompleteEngine = autocomplete.NewAutocompleteEngine()
}

// applyConfigDefaultView applies the configured default_view to a new state.
// It returns the scope to check once apps are loaded, or nil.
func applyConfigDefaultView(cfg *config.ArgonautConfig, state *model.AppState) *defaultViewScope {
	view, scopeType, scopeValue, errMsg := cfg.ParseDefaultView()
	if errMsg != "" {
		// Malformed default_view — store warning to show after app loads
		state.Modals.DefaultViewWarning = &errMsg
		return nil
	}
	if view == "" {
		return nil
	}
	state.Navigation.View = model.View(view)
	if scopeType == "" || scopeValue == "" {
		return nil
	}
	scopeDefaultViewSelection(&state.Selections, scopeType, scopeValue)
	return &defaultViewScope{scopeType: scopeType, scopeValue: scopeValue}
}

// scopeDefaultViewSelection scopes the selection to the default_view's entity.
func scopeDefaultViewSelection(selections *model.SelectionState, scopeType, scopeValue string) {
	switch scopeType {
	case "cluster":
		selections.ScopeClusters = model.StringSetFromSlice([]string{scopeValue})
	case "namespace":
		selections.ScopeNamespaces = model.StringSetFromSlice([]string{scopeValue})
	case "project":
		selections.ScopeProjects = model.StringSetFromSlice([]string{scopeValue})
	case "appset":
		selections.ScopeApplicationSets = model.StringSetFromSlice([]string{scopeValue})
	}
}

// initModelNavigation gives a new model its tree view, tree stream and navigators.
func (m *Model) initModelNavigation() {
	m.treeView = treeview.NewTreeView(0, 0)
	m.treeStream = make(chan model.ResourceTreeStreamMsg, 64)
	m.treeStreamDone = make(chan struct{})
	m.listNav = listnav.New()
	m.treeNav = listnav.New()
	m.themeNav = listnav.New()
	m.rollbackNav = listnav.New()
	m.selection = selection.New()
}

// defaultViewScope holds pending scope validation info from default_view config.
// Validated after apps are loaded to check if the scoped entity actually exists.
type defaultViewScope struct {
	scopeType  string // "cluster", "namespace", "project", or "appset"
	scopeValue string
}

// validateDefaultViewScope checks if the scoped entity from default_view exists
// in the loaded app data. If not, sets a warning and resets navigation to defaults.
func (m *Model) validateDefaultViewScope() {
	if m.pendingDefaultViewScope == nil {
		return
	}

	if m.state.Index == nil {
		return // Index not yet built; keep pendingDefaultViewScope for next call
	}

	scope := m.pendingDefaultViewScope
	m.pendingDefaultViewScope = nil

	label, exists := defaultViewScopeLabel(m.state.Index, scope)
	if !exists {
		warning := fmt.Sprintf("%s %q from default_view not found.\nFalling back to default view.", label, scope.scopeValue)
		m.state.Modals.DefaultViewWarning = &warning
		// Reset to default navigation
		m.state.Navigation.View = model.ViewApps
		m.state.Navigation.SelectedIdx = 0
		m.state.Selections = *model.NewSelectionState()
	}
}

// defaultViewScopeLabel returns the label of the scope's entity type and
// whether the index holds the scoped entity.
func defaultViewScopeLabel(index *model.AppIndex, scope *defaultViewScope) (string, bool) {
	switch scope.scopeType {
	case "cluster":
		return "Cluster", slices.Contains(index.Clusters, scope.scopeValue)
	case "namespace":
		return "Namespace", slices.Contains(index.Namespaces, scope.scopeValue)
	case "project":
		return "Project", slices.Contains(index.Projects, scope.scopeValue)
	case "appset":
		return "ApplicationSet", slices.Contains(index.ApplicationSets, scope.scopeValue)
	}
	return "", false
}

// preserve imports used by other files in this package
var _ table.Model
var _ tea.Msg

// Init implements tea.Model.Init
func (m *Model) Init() tea.Cmd {
	// Initialize with terminal size request and startup commands
	var cmds []tea.Cmd
	cmds = append(cmds, m.spinner.Tick)

	// Configure clipboard from config
	if copyCmd := m.config.GetClipboardCopyCommand(); copyCmd != "" {
		clipboard.SetCopyCommand(copyCmd)
	}

	// Apply theme to model components
	m.applyThemeToModel()

	// Show initial loading modal immediately if server is configured
	if m.state.Server != nil {
		cmds = append(cmds, func() tea.Msg { return model.SetInitialLoadingMsg{Loading: true} })
		cmds = append(cmds, m.fetchAPIVersion())
	}

	cmds = append(cmds,
		// Validate authentication if server is configured
		m.validateAuthentication(),
		// Start periodic update check (delayed)
		m.scheduleInitialUpdateCheck(),
	)

	_ = context.TODO() // keep import stable if unused on some builds
	_ = time.Second
	return tea.Batch(cmds...)
}

func (m *Model) validateAuthentication() tea.Cmd {
	epoch := m.switchEpoch      // capture at call time
	server := m.state.Server    // capture at call time
	currentMode := m.state.Mode // capture at call time
	return func() tea.Msg {
		if server == nil {
			return noServerAuthResult(currentMode, epoch)
		}
		return checkServerAuth(server, epoch)
	}
}

// noServerAuthResult is the auth result when no server is configured.
func noServerAuthResult(currentMode model.Mode, epoch int) tea.Msg {
	// Check if we're already in core detected mode (set during config loading)
	if currentMode == model.ModeCoreDetected {
		return model.AuthValidationResultMsg{Mode: model.ModeCoreDetected, SwitchEpoch: epoch}
	}
	cblog.With("component", "auth").Info("No server configured - showing auth required")
	return model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, SwitchEpoch: epoch}
}

// checkServerAuth asks the server who the user is and returns the auth result.
func checkServerAuth(server *model.Server, epoch int) tea.Msg {
	appService := api.NewApplicationService(server)
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	username, err := appService.GetUserInfo(ctx)
	if err != nil {
		cblog.With("component", "auth").Error("Authentication validation failed", "err", err)
		return model.AuthValidationResultMsg{Mode: authFailureMode(err), Rejected: tokenRejected(err), SwitchEpoch: epoch}
	}

	cblog.With("component", "auth").Info("Authentication validated successfully")
	return model.AuthValidationResultMsg{Mode: model.ModeLoading, Username: username, SwitchEpoch: epoch}
}

// authFailureMode is the mode to show for a failed auth check.
func authFailureMode(err error) model.Mode {
	// Check if this is a connection error rather than authentication error
	errStr := err.Error()
	if strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "no such host") ||
		strings.Contains(errStr, "network is unreachable") ||
		strings.Contains(errStr, "timeout") ||
		strings.Contains(errStr, "dial tcp") ||
		strings.Contains(errStr, "tls:") ||
		strings.Contains(errStr, "x509:") ||
		strings.Contains(errStr, "certificate") {
		return model.ModeConnectionError
	}

	// Otherwise, it's likely an authentication issue
	return model.ModeAuthRequired
}
