package main

import (
	"context"
	"fmt"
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

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(magentaBright)

	// Initialize tables using helpers
	appsTable := newAppsTable()
	clustersTable := newSimpleTable()
	namespacesTable := newSimpleTable()
	projectsTable := newSimpleTable()

	// Initialize update service
	updateService := services.NewUpdateService(services.UpdateServiceConfig{
		HTTPClient:       nil, // Use default HTTP client
		GitHubRepo:       "darksworm/argonaut",
		CheckIntervalMin: 60, // Check every hour
	})

	state := model.NewAppState()

	// Apply default view from config
	var pendingDefaultViewScope *defaultViewScope
	if view, scopeType, scopeValue, errMsg := cfg.ParseDefaultView(); errMsg != "" {
		// Malformed default_view — store warning to show after app loads
		state.Modals.DefaultViewWarning = &errMsg
	} else if view != "" {
		state.Navigation.View = model.View(view)
		if scopeType != "" && scopeValue != "" {
			switch scopeType {
			case "cluster":
				state.Selections.ScopeClusters = model.StringSetFromSlice([]string{scopeValue})
			case "namespace":
				state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{scopeValue})
			case "project":
				state.Selections.ScopeProjects = model.StringSetFromSlice([]string{scopeValue})
			case "appset":
				state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{scopeValue})
			}
			pendingDefaultViewScope = &defaultViewScope{scopeType: scopeType, scopeValue: scopeValue}
		}
	}

	return &Model{
		state:                   state,
		argoService:             services.NewArgoApiService(nil),
		navigationService:       services.NewNavigationService(),
		statusService:           services.NewStatusService(services.StatusServiceConfig{Handler: createFileStatusHandler(), DebugEnabled: true}),
		updateService:           updateService,
		config:                  cfg,
		inputComponents:         NewInputComponents(),
		autocompleteEngine:      autocomplete.NewAutocompleteEngine(),
		ready:                   false,
		err:                     nil,
		now:                     time.Now,
		spinner:                 s,
		appsTable:               appsTable,
		clustersTable:           clustersTable,
		namespacesTable:         namespacesTable,
		projectsTable:           projectsTable,
		program:                 nil,
		inPager:                 false,
		treeView:                treeview.NewTreeView(0, 0),
		treeStream:              make(chan model.ResourceTreeStreamMsg, 64),
		treeStreamDone:          make(chan struct{}),
		listNav:                 listnav.New(),
		treeNav:                 listnav.New(),
		themeNav:                listnav.New(),
		rollbackNav:             listnav.New(),
		selection:               selection.New(),
		pendingDefaultViewScope: pendingDefaultViewScope,
	}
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

	var exists bool
	var label string
	switch scope.scopeType {
	case "cluster":
		label = "Cluster"
		for _, c := range m.state.Index.Clusters {
			if c == scope.scopeValue {
				exists = true
				break
			}
		}
	case "namespace":
		label = "Namespace"
		for _, n := range m.state.Index.Namespaces {
			if n == scope.scopeValue {
				exists = true
				break
			}
		}
	case "project":
		label = "Project"
		for _, p := range m.state.Index.Projects {
			if p == scope.scopeValue {
				exists = true
				break
			}
		}
	case "appset":
		label = "ApplicationSet"
		for _, a := range m.state.Index.ApplicationSets {
			if a == scope.scopeValue {
				exists = true
				break
			}
		}
	}

	if !exists {
		warning := fmt.Sprintf("%s %q from default_view not found.\nFalling back to default view.", label, scope.scopeValue)
		m.state.Modals.DefaultViewWarning = &warning
		// Reset to default navigation
		m.state.Navigation.View = model.ViewApps
		m.state.Navigation.SelectedIdx = 0
		m.state.Selections = *model.NewSelectionState()
	}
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
			// Check if we're already in core detected mode (set during config loading)
			if currentMode == model.ModeCoreDetected {
				return model.AuthValidationResultMsg{Mode: model.ModeCoreDetected, SwitchEpoch: epoch}
			}
			cblog.With("component", "auth").Info("No server configured - showing auth required")
			return model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, SwitchEpoch: epoch}
		}

		// Create API service to validate authentication
		appService := api.NewApplicationService(server)
		ctx, cancel := appcontext.WithAPITimeout(context.Background())
		defer cancel()

		// Validate user info (similar to TypeScript getUserInfo call)
		username, err := appService.GetUserInfo(ctx)
		if err != nil {
			cblog.With("component", "auth").Error("Authentication validation failed", "err", err)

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
				return model.AuthValidationResultMsg{Mode: model.ModeConnectionError, SwitchEpoch: epoch}
			}

			// Otherwise, it's likely an authentication issue
			return model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, SwitchEpoch: epoch}
		}

		cblog.With("component", "auth").Info("Authentication validated successfully")
		return model.AuthValidationResultMsg{Mode: model.ModeLoading, Username: username, SwitchEpoch: epoch}
	}
}
