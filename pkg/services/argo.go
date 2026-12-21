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
		return nil, argoServerMissingError()
	}
	s.ensureArgoAppService(server)

	ctx, cancel := appcontext.WithResourceTimeout(ctx)
	defer cancel()

	var result *api.ListApplicationsResult
	err := retry.RetryAPIOperation(ctx, "ListApplications", func(attempt int) error {
		var opErr error
		result, opErr = s.appService.ListApplicationsWithMeta(ctx)
		return opErr
	})
	if err != nil {
		return nil, listApplicationsError(err, server)
	}

	return result, nil
}

func argoServerMissingError() *apperrors.ArgonautError {
	return apperrors.ConfigError("SERVER_MISSING",
		"Server configuration is required").
		WithUserAction("Please run 'argocd login' to configure the server")
}

func (s *ArgoApiServiceImpl) ensureArgoAppService(server *model.Server) {
	if s.appService == nil {
		s.appService = api.NewApplicationService(server)
	}
}

func listApplicationsError(err error, server *model.Server) error {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("operation", "ListApplications")
	}

	return apperrors.Wrap(err, apperrors.ErrorAPI, "LIST_APPS_FAILED",
		"Failed to list applications").
		WithContext("server", server.BaseURL).
		AsRecoverable().
		WithUserAction("Check your ArgoCD server connection and try again")
}

// WatchApplications implements ArgoApiService.WatchApplications
func (s *ArgoApiServiceImpl) WatchApplications(ctx context.Context, server *model.Server) (<-chan ArgoApiEvent, func(), error) {
	return s.WatchApplicationsWithOptions(ctx, server, nil)
}

// WatchApplicationsWithOptions implements ArgoApiService.WatchApplicationsWithOptions
func (s *ArgoApiServiceImpl) WatchApplicationsWithOptions(ctx context.Context, server *model.Server, opts *api.WatchOptions) (<-chan ArgoApiEvent, func(), error) {
	if server == nil {
		return nil, nil, argoServerMissingError()
	}
	s.ensureArgoAppService(server)

	eventChan := make(chan ArgoApiEvent, 100)
	watchCtx, cancel := appcontext.WithCancel(ctx) // No timeout for streams
	s.mu.Lock()
	s.watchCancel = cancel
	s.mu.Unlock()

	go func() {
		defer close(eventChan)
		s.startWatchStream(watchCtx, eventChan, opts)
	}()

	return eventChan, s.Cleanup, nil
}

// SyncApplication implements ArgoApiService.SyncApplication
func (s *ArgoApiServiceImpl) SyncApplication(ctx context.Context, server *model.Server, appName string, appNamespace *string, opts api.SyncOptions) error {
	if err := argoAppRequestError(server, appName, "Specify an application name for the sync operation"); err != nil {
		return err
	}
	s.ensureArgoAppService(server)

	ctx, cancel := appcontext.WithSyncTimeout(ctx)
	defer cancel()

	if appNamespace != nil {
		opts.AppNamespace = *appNamespace
	}

	// No retries: a network error can occur after the server has already
	// started the sync, so re-sending could run it twice.
	err := s.appService.SyncApplication(ctx, appName, &opts)
	if err != nil {
		return syncApplicationCall{server: server, appName: appName, opts: opts}.failure(err)
	}

	return nil
}

func argoAppRequestError(server *model.Server, appName, nameAction string) error {
	if server == nil {
		return argoServerMissingError()
	}
	if appName == "" {
		return apperrors.ValidationError("APP_NAME_MISSING",
			"Application name is required").
			WithUserAction(nameAction)
	}
	return nil
}

type syncApplicationCall struct {
	server  *model.Server
	appName string
	opts    api.SyncOptions
}

func (c syncApplicationCall) failure(err error) error {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("operation", "SyncApplication").
			WithContext("appName", c.appName).
			WithContext("prune", c.opts.Prune).
			WithContext("force", c.opts.Force)
	}

	return apperrors.Wrap(err, apperrors.ErrorAPI, "SYNC_FAILED",
		"Failed to sync application").
		WithContext("server", c.server.BaseURL).
		WithContext("appName", c.appName).
		WithContext("prune", c.opts.Prune).
		WithContext("force", c.opts.Force).
		AsRecoverable().
		WithUserAction("Check the application status and try syncing again")
}

// GetResourceDiffs implements ArgoApiService.GetResourceDiffs
func (s *ArgoApiServiceImpl) GetResourceDiffs(ctx context.Context, server *model.Server, appName string, appNamespace *string) ([]ResourceDiff, error) {
	if err := argoAppRequestError(server, appName, "Specify an application name to get resource diffs"); err != nil {
		return nil, err
	}
	s.ensureArgoAppService(server)

	ns := ""
	if appNamespace != nil {
		ns = *appNamespace
	}

	var diffs []api.ManagedResourceDiff
	err := retry.RetryAPIOperation(ctx, "GetManagedResourceDiffs", func(attempt int) error {
		var opErr error
		diffs, opErr = s.appService.GetManagedResourceDiffs(ctx, appName, ns)
		return opErr
	})
	if err != nil {
		return nil, resourceDiffsError(err, appName)
	}
	return toServiceResourceDiffs(diffs), nil
}

func resourceDiffsError(err error, appName string) error {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("operation", "GetManagedResourceDiffs").
			WithContext("appName", appName)
	}
	return apperrors.Wrap(err, apperrors.ErrorAPI, "GET_DIFFS_FAILED",
		"Failed to get resource diffs").
		WithContext("appName", appName).
		AsRecoverable().
		WithUserAction("Check the application exists and try again")
}

func toServiceResourceDiffs(diffs []api.ManagedResourceDiff) []ResourceDiff {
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
	return out
}

// GetAPIVersion fetches /api/version and returns a version string
func (s *ArgoApiServiceImpl) GetAPIVersion(ctx context.Context, server *model.Server) (string, error) {
	if server == nil {
		return "", argoServerMissingError()
	}
	client := api.NewClient(server)
	var data []byte
	err := retry.RetryAPIOperation(ctx, "GetAPIVersion", func(attempt int) error {
		var opErr error
		data, opErr = client.Get(ctx, "/api/version")
		return opErr
	})
	if err != nil {
		return "", apiVersionError(err, server)
	}
	return apiVersionFromBody(data), nil
}

func apiVersionError(err error, server *model.Server) error {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("operation", "GetAPIVersion")
	}
	return apperrors.Wrap(err, apperrors.ErrorAPI, "GET_VERSION_FAILED",
		"Failed to get API version").
		WithContext("server", server.BaseURL).
		AsRecoverable().
		WithUserAction("Check ArgoCD server connectivity")
}

func apiVersionFromBody(data []byte) string {
	var anyMap map[string]interface{}
	if err := json.Unmarshal(data, &anyMap); err == nil {
		if v, ok := anyMap["Version"].(string); ok && v != "" {
			return v
		}
		if v, ok := anyMap["version"].(string); ok && v != "" {
			return v
		}
	}
	return string(data)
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
	ch := argoWatchStreamChans{watch: make(chan api.ApplicationWatchEvent, 100), out: eventChan}

	go s.runArgoWatchStreamSource(ctx, ch, opts)

	cblog.With("component", "services").Info("startWatchStream: entering event loop")
	for {
		if !s.forwardArgoWatchStreamEvent(ctx, ch) {
			return
		}
	}
}

type argoWatchStreamChans struct {
	watch chan api.ApplicationWatchEvent
	out   chan<- ArgoApiEvent
}

func (s *ArgoApiServiceImpl) runArgoWatchStreamSource(ctx context.Context, ch argoWatchStreamChans, opts *api.WatchOptions) {
	defer close(ch.watch)
	cblog.With("component", "services").Info("startWatchStream: calling WatchApplications")
	err := s.appService.WatchApplicationsWithOptions(ctx, ch.watch, opts)
	if err != nil && ctx.Err() == nil {
		cblog.With("component", "services").Error("Watch stream error", "err", err)
		sendArgoWatchStreamError(err, ch.out)
	}
}

func sendArgoWatchStreamError(err error, eventChan chan<- ArgoApiEvent) {
	// Map auth-related errors to a dedicated event so the TUI can switch to auth-required
	if ae, ok := err.(*apperrors.ArgonautError); ok && isArgoWatchStreamAuthError(ae) {
		sendArgoWatchStreamAuthRequired(err, eventChan)
		return
	}
	if isAuthError(err.Error()) {
		sendArgoWatchStreamAuthRequired(err, eventChan)
	} else {
		eventChan <- ArgoApiEvent{Type: "api-error", Error: err}
	}
}

func isArgoWatchStreamAuthError(ae *apperrors.ArgonautError) bool {
	return ae.IsCategory(apperrors.ErrorAuth) || hasHTTPStatus(ae, 401, 403) || ae.IsCode("UNAUTHORIZED") || ae.IsCode("AUTHENTICATION_FAILED")
}

func sendArgoWatchStreamAuthRequired(err error, eventChan chan<- ArgoApiEvent) {
	eventChan <- ArgoApiEvent{Type: "auth-error", Error: err}
	eventChan <- ArgoApiEvent{Type: "status-change", Status: "Auth required"}
}

func (s *ArgoApiServiceImpl) forwardArgoWatchStreamEvent(ctx context.Context, ch argoWatchStreamChans) bool {
	select {
	case <-ctx.Done():
		cblog.With("component", "services").Debug("startWatchStream: context cancelled, exiting")
		return false
	case event, ok := <-ch.watch:
		if !ok {
			cblog.With("component", "services").Debug("startWatchStream: watch channel closed, exiting")
			return false
		}
		cblog.With("component", "services").Debug("startWatchStream: received event from watch", "type", event.Type, "app", event.Application.Metadata.Name)
		s.handleWatchEvent(event, ch.out)
		return true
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
	if err := argoAppRequestError(server, appName, "Specify an application name to load the resource tree"); err != nil {
		return nil, err
	}
	s.ensureArgoAppService(server)

	ctx, cancel := appcontext.WithResourceTimeout(ctx)
	defer cancel()

	var tree *api.ResourceTree
	err := retry.RetryAPIOperation(ctx, "GetResourceTree", func(attempt int) error {
		var opErr error
		tree, opErr = s.appService.GetResourceTree(ctx, appName, appNamespace)
		return opErr
	})
	if err != nil {
		return nil, resourceTreeError(err, appName, appNamespace)
	}
	return tree, nil
}

func resourceTreeError(err error, appName, appNamespace string) error {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("operation", "GetResourceTree").
			WithContext("appName", appName).
			WithContext("appNamespace", appNamespace)
	}
	return apperrors.Wrap(err, apperrors.ErrorAPI, "GET_RESOURCE_TREE_FAILED",
		"Failed to load resource tree").
		WithContext("appName", appName).
		WithContext("appNamespace", appNamespace).
		AsRecoverable().
		WithUserAction("Check the application exists and try again")
}

// WatchResourceTree implements ArgoApiService.WatchResourceTree
func (s *ArgoApiServiceImpl) WatchResourceTree(ctx context.Context, server *model.Server, appName string, appNamespace string) (<-chan *api.ResourceTree, func(), error) {
	if err := argoAppRequestError(server, appName, "Specify an application name to watch the resource tree"); err != nil {
		return nil, nil, err
	}
	s.ensureArgoAppService(server)

	cblog.With("component", "services").Info("Starting resource tree watch", "app", appName, "namespace", appNamespace)
	out := make(chan *api.ResourceTree, 32)
	watchCtx, cancel := appcontext.WithCancel(ctx)

	go s.runResourceTreeWatch(watchCtx, &resourceTreeWatch{appName: appName, appNamespace: appNamespace, out: out})

	cleanup := func() { cancel() }
	return out, cleanup, nil
}

type resourceTreeWatch struct {
	appName      string
	appNamespace string
	trees        chan api.ResourceTree
	out          chan *api.ResourceTree
	eventCount   int
}

func (s *ArgoApiServiceImpl) runResourceTreeWatch(ctx context.Context, w *resourceTreeWatch) {
	defer close(w.out)
	w.trees = make(chan api.ResourceTree, 32)
	go s.readResourceTreeStream(ctx, w)
	for {
		if !w.forwardTree(ctx) {
			return
		}
	}
}

func (s *ArgoApiServiceImpl) readResourceTreeStream(ctx context.Context, w *resourceTreeWatch) {
	defer close(w.trees)
	err := s.appService.WatchResourceTree(ctx, w.appName, w.appNamespace, w.trees)
	if err != nil {
		cblog.With("component", "services").Error("WatchResourceTree error", "err", err, "app", w.appName)
	} else {
		cblog.With("component", "services").Info("WatchResourceTree completed normally", "app", w.appName)
	}
}

func (w *resourceTreeWatch) forwardTree(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		cblog.With("component", "services").Debug("Watch context done", "app", w.appName)
		return false
	case t, ok := <-w.trees:
		if !ok {
			cblog.With("component", "services").Debug("Channel closed", "app", w.appName, "events", w.eventCount)
			return false
		}
		w.eventCount++
		cblog.With("component", "services").Debug("Forwarding tree event", "app", w.appName, "event", w.eventCount)
		// copy to heap pointer
		tt := t
		w.out <- &tt
		return true
	}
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
	n, ok := httpStatusAsInt(v)
	if !ok {
		return false
	}
	for _, s := range statuses {
		if n == s {
			return true
		}
	}
	return false
}

func httpStatusAsInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}
