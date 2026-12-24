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

var newModelClock = time.Now

func NewModel(cfg *config.ArgonautConfig) *Model {
	if cfg == nil {
		cfg = config.GetDefaultConfig()
	}

	m := &Model{
		config:  cfg,
		ready:   false,
		err:     nil,
		now:     newModelClock,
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

func newModelSpinner() spinner.Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(magentaBright)
	return s
}

func (m *Model) initModelTables() {
	m.appsTable = newAppsTable()
	m.clustersTable = newSimpleTable()
	m.namespacesTable = newSimpleTable()
	m.projectsTable = newSimpleTable()
}

func (m *Model) initModelServices() {
	m.updateService = services.NewUpdateService(services.UpdateServiceConfig{
		HTTPClient:       nil,
		GitHubRepo:       "darksworm/argonaut",
		CheckIntervalMin: 60,
	})
	m.argoService = services.NewArgoApiService(nil)
	m.navigationService = services.NewNavigationService()
	m.statusService = services.NewStatusService(services.StatusServiceConfig{Handler: createFileStatusHandler(), DebugEnabled: true})
	m.inputComponents = NewInputComponents()
	m.autocompleteEngine = autocomplete.NewAutocompleteEngine()
}

func applyConfigDefaultView(cfg *config.ArgonautConfig, state *model.AppState) *defaultViewScope {
	view, scopeType, scopeValue, errMsg := cfg.ParseDefaultView()
	if errMsg != "" {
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

type defaultViewScope struct {
	scopeType  string
	scopeValue string
}

func (m *Model) validateDefaultViewScope() {
	if m.pendingDefaultViewScope == nil {
		return
	}

	if m.state.Index == nil {
		return
	}

	scope := m.pendingDefaultViewScope
	m.pendingDefaultViewScope = nil

	label, exists := defaultViewScopeLabel(m.state.Index, scope)
	if !exists {
		warning := fmt.Sprintf("%s %q from default_view not found.\nFalling back to default view.", label, scope.scopeValue)
		m.state.Modals.DefaultViewWarning = &warning
		m.state.Navigation.View = model.ViewApps
		m.state.Navigation.SelectedIdx = 0
		m.state.Selections = *model.NewSelectionState()
	}
}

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

var _ table.Model
var _ tea.Msg

func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	cmds = append(cmds, m.spinner.Tick)

	if copyCmd := m.config.GetClipboardCopyCommand(); copyCmd != "" {
		clipboard.SetCopyCommand(copyCmd)
	}

	m.applyThemeToModel()

	if m.state.Server != nil {
		cmds = append(cmds, func() tea.Msg { return model.SetInitialLoadingMsg{Loading: true} })
		cmds = append(cmds, m.fetchAPIVersion())
	}

	cmds = append(cmds,
		m.validateAuthentication(),
		m.scheduleInitialUpdateCheck(),
	)

	_ = context.TODO()
	_ = time.Second
	return tea.Batch(cmds...)
}

func (m *Model) validateAuthentication() tea.Cmd {
	epoch := m.switchEpoch
	server := m.state.Server
	currentMode := m.state.Mode
	return func() tea.Msg {
		if server == nil {
			return noServerAuthResult(currentMode, epoch)
		}
		return checkServerAuth(server, epoch)
	}
}

func noServerAuthResult(currentMode model.Mode, epoch int) tea.Msg {
	if currentMode == model.ModeCoreDetected {
		return model.AuthValidationResultMsg{Mode: model.ModeCoreDetected, SwitchEpoch: epoch}
	}
	cblog.With("component", "auth").Info("No server configured - showing auth required")
	return model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, SwitchEpoch: epoch}
}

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

func authFailureMode(err error) model.Mode {
	if tokenRejected(err) {
		return model.ModeAuthRequired
	}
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

	return model.ModeAuthRequired
}
