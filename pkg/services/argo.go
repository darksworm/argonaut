package services

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/retry"
)

// ArgoApiService interface defines operations for interacting with ArgoCD API
type ArgoApiService interface {
	// ListApplications retrieves all applications from ArgoCD
	ListApplications(ctx context.Context, server *model.Server) ([]model.App, error)

	// ListApplicationsWithMeta retrieves all applications with metadata (resourceVersion)
	ListApplicationsWithMeta(ctx context.Context, server *model.Server) (*api.ListApplicationsResult, error)

	// WatchApplications starts watching for application changes
	// Returns a channel for events and a cleanup function
	WatchApplications(ctx context.Context, server *model.Server) (<-chan ArgoApiEvent, func(), error)

	// WatchApplicationsWithOptions starts watching with configurable options
	WatchApplicationsWithOptions(ctx context.Context, server *model.Server, opts *api.WatchOptions) (<-chan ArgoApiEvent, func(), error)

	// SyncApplication syncs a specific application
	SyncApplication(ctx context.Context, server *model.Server, appName string, appNamespace *string, opts api.SyncOptions) error

	// GetResourceDiffs gets resource diffs for an application
	GetResourceDiffs(ctx context.Context, server *model.Server, appName string, appNamespace *string) ([]ResourceDiff, error)

	// GetAPIVersion fetches the ArgoCD API server version string
	GetAPIVersion(ctx context.Context, server *model.Server) (string, error)

	// GetApplication fetches a single application with full details including history
	GetApplication(ctx context.Context, server *model.Server, appName string, appNamespace *string) (*api.ArgoApplication, error)

	// GetRevisionMetadata fetches git metadata for a specific revision
	GetRevisionMetadata(ctx context.Context, server *model.Server, appName string, revision string, appNamespace *string) (*model.RevisionMetadata, error)

	// RollbackApplication performs a rollback operation
	RollbackApplication(ctx context.Context, server *model.Server, request model.RollbackRequest) error

	// GetApplicationManifests fetches the rendered manifests for an application at a revision
	GetApplicationManifests(ctx context.Context, server *model.Server, appName string, revision string, appNamespace *string) ([]string, error)

	// DisableAutoSync removes the automated sync policy from an application
	DisableAutoSync(ctx context.Context, server *model.Server, appName string, appNamespace *string) error

	// GetResourceTree fetches the resource tree for an application
	GetResourceTree(ctx context.Context, server *model.Server, appName string, appNamespace string) (*api.ResourceTree, error)

	// WatchResourceTree streams resource tree updates for an application
	WatchResourceTree(ctx context.Context, server *model.Server, appName string, appNamespace string) (<-chan *api.ResourceTree, func(), error)

	// Cleanup stops all watchers and cleans up resources
	Cleanup()
}

// ArgoApiEvent represents events from the ArgoCD API
type ArgoApiEvent struct {
	Type    string      `json:"type"`
	Apps    []model.App `json:"apps,omitempty"`
	App     *model.App  `json:"app,omitempty"`
	AppName string      `json:"appName,omitempty"`
	// AppNamespace is set with AppName on app-deleted events (ADR-0004)
	AppNamespace *string              `json:"appNamespace,omitempty"`
	Error        error                `json:"error,omitempty"`
	Status       string               `json:"status,omitempty"`
	Resources    []api.ResourceStatus `json:"resources,omitempty"` // Resource sync statuses for tree view
}

// ResourceDiff represents a resource difference
type ResourceDiff struct {
	Group               string `json:"group,omitempty"`
	Kind                string `json:"kind"`
	Name                string `json:"name"`
	Namespace           string `json:"namespace"`
	LiveState           string `json:"liveState,omitempty"`
	TargetState         string `json:"targetState,omitempty"`
	Diff                string `json:"diff,omitempty"`
	Hook                bool   `json:"hook,omitempty"`
	NormalizedLiveState string `json:"normalizedLiveState,omitempty"`
	PredictedLiveState  string `json:"predictedLiveState,omitempty"`
}

// ArgoApiServiceImpl provides a concrete implementation of ArgoApiService
type ArgoApiServiceImpl struct {
	appService  *api.ApplicationService
	watchCancel context.CancelFunc
	mu          sync.RWMutex
}

// NewArgoApiService creates a new ArgoApiService implementation
func NewArgoApiService(server *model.Server) ArgoApiService {
	impl := &ArgoApiServiceImpl{}
	if server != nil {
		impl.appService = api.NewApplicationService(server)
	}
	return impl
}

// ListApplications implements ArgoApiService.ListApplications
func (s *ArgoApiServiceImpl) ListApplications(ctx context.Context, server *model.Server) ([]model.App, error) {
	result, err := s.ListApplicationsWithMeta(ctx, server)
	if err != nil {
		return nil, err
	}
	return result.Apps, nil
}

// ListApplicationsWithMeta implements ArgoApiService.ListApplicationsWithMeta
func (s *ArgoApiServiceImpl) ListApplicationsWithMeta(ctx context.Context, server *model.Server) (*api.ListApplicationsResult, error) {
	if server == nil {
		return nil, apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}

	// Use the real API service with resource timeout
	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}

	ctx, cancel := appcontext.WithResourceTimeout(ctx)
	defer cancel()

	// Use retry mechanism for network operations
	var result *api.ListApplicationsResult
	err := retry.RetryAPIOperation(ctx, "ListApplications", func(attempt int) error {
		var opErr error
		result, opErr = s.appService.ListApplicationsWithMeta(ctx)
		return opErr
	})

	if err != nil {
		// Convert API errors to structured format if needed
		if argErr, ok := err.(*apperrors.ArgonautError); ok {
			return nil, argErr.WithContext("operation", "ListApplications")
		}

		return nil, apperrors.Wrap(err, apperrors.ErrorAPI, "LIST_APPS_FAILED",
			"Failed to list applications").
			WithContext("server", server.BaseURL).
			AsRecoverable().
			WithUserAction("Check your ArgoCD server connection and try again")
	}

	return result, nil
}

// WatchApplications implements ArgoApiService.WatchApplications
func (s *ArgoApiServiceImpl) WatchApplications(ctx context.Context, server *model.Server) (<-chan ArgoApiEvent, func(), error) {
	return s.WatchApplicationsWithOptions(ctx, server, nil)
}

// WatchApplicationsWithOptions implements ArgoApiService.WatchApplicationsWithOptions
func (s *ArgoApiServiceImpl) WatchApplicationsWithOptions(ctx context.Context, server *model.Server, opts *api.WatchOptions) (<-chan ArgoApiEvent, func(), error) {
	if server == nil {
		return nil, nil, apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}

	// Use the real API service
	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}

	eventChan := make(chan ArgoApiEvent, 100)
	watchCtx, cancel := appcontext.WithCancel(ctx) // No timeout for streams
	s.mu.Lock()
	s.watchCancel = cancel
	s.mu.Unlock()

	// Start watching in a goroutine
	go func() {
		defer close(eventChan)

		// Start real watch stream with options
		s.startWatchStream(watchCtx, eventChan, opts)
	}()

	cleanup := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.watchCancel != nil {
			s.watchCancel()
			s.watchCancel = nil
		}
	}

	return eventChan, cleanup, nil
}

// SyncApplication implements ArgoApiService.SyncApplication
func (s *ArgoApiServiceImpl) SyncApplication(ctx context.Context, server *model.Server, appName string, appNamespace *string, opts api.SyncOptions) error {
	if server == nil {
		return apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}
	if appName == "" {
		return apperrors.ValidationError("APP_NAME_MISSING",
			"Application name is required").
			WithUserAction("Specify an application name for the sync operation")
	}

	// Use the real API service with sync timeout
	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}

	ctx, cancel := appcontext.WithSyncTimeout(ctx)
	defer cancel()

	if appNamespace != nil {
		opts.AppNamespace = *appNamespace
	}

	// No retries: a network error can occur after the server has already
	// started the sync, so re-sending could run it twice.
	err := s.appService.SyncApplication(ctx, appName, &opts)

	if err != nil {
		// Convert API errors to structured format if needed
		if argErr, ok := err.(*apperrors.ArgonautError); ok {
			return argErr.WithContext("operation", "SyncApplication").
				WithContext("appName", appName).
				WithContext("prune", opts.Prune).
				WithContext("force", opts.Force)
		}

		return apperrors.Wrap(err, apperrors.ErrorAPI, "SYNC_FAILED",
			"Failed to sync application").
			WithContext("server", server.BaseURL).
			WithContext("appName", appName).
			WithContext("prune", opts.Prune).
			WithContext("force", opts.Force).
			AsRecoverable().
			WithUserAction("Check the application status and try syncing again")
	}

	return nil
}

// GetResourceDiffs implements ArgoApiService.GetResourceDiffs
func (s *ArgoApiServiceImpl) GetResourceDiffs(ctx context.Context, server *model.Server, appName string, appNamespace *string) ([]ResourceDiff, error) {
	if server == nil {
		return nil, apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}
	if appName == "" {
		return nil, apperrors.ValidationError("APP_NAME_MISSING",
			"Application name is required").
			WithUserAction("Specify an application name to get resource diffs")
	}

	// Use the real API service
	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}

	ns := ""
	if appNamespace != nil {
		ns = *appNamespace
	}

	// Use retry mechanism for API calls
	var diffs []api.ManagedResourceDiff
	err := retry.RetryAPIOperation(ctx, "GetManagedResourceDiffs", func(attempt int) error {
		var opErr error
		diffs, opErr = s.appService.GetManagedResourceDiffs(ctx, appName, ns)
		return opErr
	})
	if err != nil {
		if argErr, ok := err.(*apperrors.ArgonautError); ok {
			return nil, argErr.WithContext("operation", "GetManagedResourceDiffs").
				WithContext("appName", appName)
		}
		return nil, apperrors.Wrap(err, apperrors.ErrorAPI, "GET_DIFFS_FAILED",
			"Failed to get resource diffs").
			WithContext("appName", appName).
			AsRecoverable().
			WithUserAction("Check the application exists and try again")
	}
	// Map to service layer struct
	out := make([]ResourceDiff, len(diffs))
	for i, d := range diffs {
		out[i] = ResourceDiff{
			Group:               d.Group,
			Kind:                d.Kind,
			Name:                d.Name,
			Namespace:           d.Namespace,
			LiveState:           d.LiveState,
			TargetState:         d.TargetState,
			Diff:                d.Diff,
			Hook:                d.Hook,
			NormalizedLiveState: d.NormalizedLiveState,
			PredictedLiveState:  d.PredictedLiveState,
		}
	}
	return out, nil
}

// GetAPIVersion fetches /api/version and returns a version string
func (s *ArgoApiServiceImpl) GetAPIVersion(ctx context.Context, server *model.Server) (string, error) {
	if server == nil {
		return "", apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}
	client := api.NewClient(server)
	var data []byte
	err := retry.RetryAPIOperation(ctx, "GetAPIVersion", func(attempt int) error {
		var opErr error
		data, opErr = client.Get(ctx, "/api/version")
		return opErr
	})
	if err != nil {
		if argErr, ok := err.(*apperrors.ArgonautError); ok {
			return "", argErr.WithContext("operation", "GetAPIVersion")
		}
		return "", apperrors.Wrap(err, apperrors.ErrorAPI, "GET_VERSION_FAILED",
			"Failed to get API version").
			WithContext("server", server.BaseURL).
			AsRecoverable().
			WithUserAction("Check ArgoCD server connectivity")
	}
	// Accept {Version:"..."} or {version:"..."}
	var anyMap map[string]interface{}
	if err := json.Unmarshal(data, &anyMap); err == nil {
		if v, ok := anyMap["Version"].(string); ok && v != "" {
			return v, nil
		}
		if v, ok := anyMap["version"].(string); ok && v != "" {
			return v, nil
		}
	}
	return string(data), nil
}

// Cleanup implements ArgoApiService.Cleanup
func (s *ArgoApiServiceImpl) Cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watchCancel != nil {
		s.watchCancel()
		s.watchCancel = nil
	}
}

// startWatchStream starts the application watch stream
func (s *ArgoApiServiceImpl) startWatchStream(ctx context.Context, eventChan chan<- ArgoApiEvent, opts *api.WatchOptions) {
	cblog.With("component", "services").Info("startWatchStream: starting watch stream")
	watchEventChan := make(chan api.ApplicationWatchEvent, 100)

	go func() {
		defer close(watchEventChan)
		cblog.With("component", "services").Info("startWatchStream: calling WatchApplications")
		err := s.appService.WatchApplicationsWithOptions(ctx, watchEventChan, opts)
		if err != nil && ctx.Err() == nil {
			cblog.With("component", "services").Error("Watch stream error", "err", err)
			// Map auth-related errors to a dedicated event so the TUI can switch to auth-required
			if ae, ok := err.(*apperrors.ArgonautError); ok {
				if ae.IsCategory(apperrors.ErrorAuth) || hasHTTPStatus(ae, 401, 403) || ae.IsCode("UNAUTHORIZED") || ae.IsCode("AUTHENTICATION_FAILED") {
					eventChan <- ArgoApiEvent{Type: "auth-error", Error: err}
					eventChan <- ArgoApiEvent{Type: "status-change", Status: "Auth required"}
					return
				}
			}
			if isAuthError(err.Error()) {
				eventChan <- ArgoApiEvent{Type: "auth-error", Error: err}
				eventChan <- ArgoApiEvent{Type: "status-change", Status: "Auth required"}
			} else {
				eventChan <- ArgoApiEvent{Type: "api-error", Error: err}
			}
		}
	}()

	cblog.With("component", "services").Info("startWatchStream: entering event loop")
	for {
		select {
		case <-ctx.Done():
			cblog.With("component", "services").Debug("startWatchStream: context cancelled, exiting")
			return
		case event, ok := <-watchEventChan:
			if !ok {
				cblog.With("component", "services").Debug("startWatchStream: watch channel closed, exiting")
				return
			}
			cblog.With("component", "services").Debug("startWatchStream: received event from watch", "type", event.Type, "app", event.Application.Metadata.Name)
			s.handleWatchEvent(event, eventChan)
		}
	}
}

// handleWatchEvent processes watch events from the API stream
func (s *ArgoApiServiceImpl) handleWatchEvent(event api.ApplicationWatchEvent, eventChan chan<- ArgoApiEvent) {
	appName := event.Application.Metadata.Name
	if appName == "" {
		return
	}

	switch event.Type {
	case "DELETED":
		var appNamespace *string
		if ns := event.Application.Metadata.Namespace; ns != "" {
			appNamespace = &ns
		}
		eventChan <- ArgoApiEvent{
			Type:         "app-deleted",
			AppName:      appName,
			AppNamespace: appNamespace,
		}
	default:
		// Convert to our model
		app := s.appService.ConvertToApp(event.Application)
		eventChan <- ArgoApiEvent{
			Type:      "app-updated",
			App:       &app,
			Resources: event.Application.Status.Resources,
		}
	}
}

// GetApplication fetches a single application with full details including history
func (s *ArgoApiServiceImpl) GetApplication(ctx context.Context, server *model.Server, appName string, appNamespace *string) (*api.ArgoApplication, error) {
	return s.appService.GetApplication(ctx, appName, appNamespace)
}

// GetRevisionMetadata fetches git metadata for a specific revision
func (s *ArgoApiServiceImpl) GetRevisionMetadata(ctx context.Context, server *model.Server, appName string, revision string, appNamespace *string) (*model.RevisionMetadata, error) {
	return s.appService.GetRevisionMetadata(ctx, appName, revision, appNamespace)
}

// RollbackApplication performs a rollback operation
func (s *ArgoApiServiceImpl) RollbackApplication(ctx context.Context, server *model.Server, request model.RollbackRequest) error {
	return s.appService.RollbackApplication(ctx, request)
}

// GetApplicationManifests fetches the rendered manifests for an application at a revision
func (s *ArgoApiServiceImpl) GetApplicationManifests(ctx context.Context, server *model.Server, appName string, revision string, appNamespace *string) ([]string, error) {
	return s.appService.GetApplicationManifests(ctx, appName, revision, appNamespace)
}

// DisableAutoSync removes the automated sync policy from an application
func (s *ArgoApiServiceImpl) DisableAutoSync(ctx context.Context, server *model.Server, appName string, appNamespace *string) error {
	return s.appService.DisableAutoSync(ctx, appName, appNamespace)
}

// GetResourceTree implements ArgoApiService.GetResourceTree
func (s *ArgoApiServiceImpl) GetResourceTree(ctx context.Context, server *model.Server, appName string, appNamespace string) (*api.ResourceTree, error) {
	if server == nil {
		return nil, apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}
	if appName == "" {
		return nil, apperrors.ValidationError("APP_NAME_MISSING",
			"Application name is required").
			WithUserAction("Specify an application name to load the resource tree")
	}

	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}

	// Respect resource timeout
	ctx, cancel := appcontext.WithResourceTimeout(ctx)
	defer cancel()

	var tree *api.ResourceTree
	err := retry.RetryAPIOperation(ctx, "GetResourceTree", func(attempt int) error {
		var opErr error
		tree, opErr = s.appService.GetResourceTree(ctx, appName, appNamespace)
		return opErr
	})
	if err != nil {
		if argErr, ok := err.(*apperrors.ArgonautError); ok {
			return nil, argErr.WithContext("operation", "GetResourceTree").
				WithContext("appName", appName).
				WithContext("appNamespace", appNamespace)
		}
		return nil, apperrors.Wrap(err, apperrors.ErrorAPI, "GET_RESOURCE_TREE_FAILED",
			"Failed to load resource tree").
			WithContext("appName", appName).
			WithContext("appNamespace", appNamespace).
			AsRecoverable().
			WithUserAction("Check the application exists and try again")
	}
	return tree, nil
}

// WatchResourceTree implements ArgoApiService.WatchResourceTree
func (s *ArgoApiServiceImpl) WatchResourceTree(ctx context.Context, server *model.Server, appName string, appNamespace string) (<-chan *api.ResourceTree, func(), error) {
	if server == nil {
		return nil, nil, apperrors.ConfigError("SERVER_MISSING",
			"Server configuration is required").
			WithUserAction("Please run 'argocd login' to configure the server")
	}
	if appName == "" {
		return nil, nil, apperrors.ValidationError("APP_NAME_MISSING",
			"Application name is required").
			WithUserAction("Specify an application name to watch the resource tree")
	}
	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}

	cblog.With("component", "services").Info("Starting resource tree watch", "app", appName, "namespace", appNamespace)
	out := make(chan *api.ResourceTree, 32)
	watchCtx, cancel := appcontext.WithCancel(ctx)

	go func() {
		defer close(out)
		// internal channel of plain ResourceTree values from api
		ch := make(chan api.ResourceTree, 32)
		go func() {
			defer close(ch)
			err := s.appService.WatchResourceTree(watchCtx, appName, appNamespace, ch)
			if err != nil {
				cblog.With("component", "services").Error("WatchResourceTree error", "err", err, "app", appName)
			} else {
				cblog.With("component", "services").Info("WatchResourceTree completed normally", "app", appName)
			}
		}()
		eventCount := 0
		for {
			select {
			case <-watchCtx.Done():
				cblog.With("component", "services").Debug("Watch context done", "app", appName)
				return
			case t, ok := <-ch:
				if !ok {
					cblog.With("component", "services").Debug("Channel closed", "app", appName, "events", eventCount)
					return
				}
				eventCount++
				cblog.With("component", "services").Debug("Forwarding tree event", "app", appName, "event", eventCount)
				// copy to heap pointer
				tt := t
				out <- &tt
			}
		}
	}()

	cleanup := func() { cancel() }
	return out, cleanup, nil
}

// isAuthError checks if an error indicates authentication issues
func isAuthError(errMsg string) bool {
	authIndicators := []string{
		"401", "403", "unauthorized", "forbidden", "auth", "login",
	}

	errLower := strings.ToLower(errMsg)
	for _, indicator := range authIndicators {
		if strings.Contains(errLower, indicator) {
			return true
		}
	}
	return false
}

// hasHTTPStatus checks structured error context for specific HTTP status codes
func hasHTTPStatus(err *apperrors.ArgonautError, statuses ...int) bool {
	if err == nil || err.Context == nil {
		return false
	}
	v, ok := err.Context["statusCode"]
	if !ok {
		return false
	}
	switch n := v.(type) {
	case int:
		for _, s := range statuses {
			if n == s {
				return true
			}
		}
	case int64:
		for _, s := range statuses {
			if int(n) == s {
				return true
			}
		}
	case float64:
		for _, s := range statuses {
			if int(n) == s {
				return true
			}
		}
	}
	return false
}
