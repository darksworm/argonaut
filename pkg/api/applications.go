package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

type OwnerReference struct {
	APIVersion string `json:"apiVersion,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Name       string `json:"name,omitempty"`
	UID        string `json:"uid,omitempty"`
}

type ApplicationSource struct {
	RepoURL        string `json:"repoURL,omitempty"`
	Path           string `json:"path,omitempty"`
	TargetRevision string `json:"targetRevision,omitempty"`
}

type ApplicationMetadata struct {
	Name              string            `json:"name"`
	DeletionTimestamp string            `json:"deletionTimestamp,omitempty"`
	Annotations       map[string]string `json:"annotations,omitempty"`
	Namespace         string            `json:"namespace,omitempty"`
	OwnerReferences   []OwnerReference  `json:"ownerReferences,omitempty"`
}

type ApplicationDestination struct {
	Name      string `json:"name,omitempty"`
	Server    string `json:"server,omitempty"`
	Namespace string `json:"namespace,omitempty"`
}

type ApplicationSpec struct {
	Project     string                 `json:"project,omitempty"`
	Source      *ApplicationSource     `json:"source,omitempty"`
	Sources     []ApplicationSource    `json:"sources,omitempty"`
	Destination ApplicationDestination `json:"destination"`
	SyncPolicy  *SyncPolicy            `json:"syncPolicy,omitempty"`
}

type SyncPolicy struct {
	Automated *AutomatedSyncPolicy `json:"automated,omitempty"`
}

type AutomatedSyncPolicy struct {
	Enabled  *bool `json:"enabled,omitempty"`
	Prune    bool  `json:"prune,omitempty"`
	SelfHeal bool  `json:"selfHeal,omitempty"`
}

func (s *ApplicationSpec) AutoSyncEnabled() bool {
	if s.SyncPolicy == nil || s.SyncPolicy.Automated == nil {
		return false
	}
	enabled := s.SyncPolicy.Automated.Enabled
	return enabled == nil || *enabled
}

func automatedPrune(spec ApplicationSpec) bool {
	if spec.SyncPolicy == nil || spec.SyncPolicy.Automated == nil {
		return false
	}
	return spec.SyncPolicy.Automated.Prune
}

func automatedSelfHeal(spec ApplicationSpec) bool {
	if spec.SyncPolicy == nil || spec.SyncPolicy.Automated == nil {
		return false
	}
	return spec.SyncPolicy.Automated.SelfHeal
}

type SyncStatus struct {
	Status     string `json:"status,omitempty"`
	ComparedTo struct {
		Source  any   `json:"source,omitempty"`
		Sources []any `json:"sources,omitempty"`
	} `json:"comparedTo"`
	Revision  string   `json:"revision,omitempty"`
	Revisions []string `json:"revisions,omitempty"`
}

type HealthStatus struct {
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
}

type SyncOperation struct {
	Revision  string               `json:"revision,omitempty"`
	Revisions []string             `json:"revisions,omitempty"`
	Manifests []string             `json:"manifests,omitempty"`
	DryRun    bool                 `json:"dryRun,omitempty"`
	Prune     bool                 `json:"prune,omitempty"`
	Resources []SyncResourceTarget `json:"resources,omitempty"`
}

type OperationInitiator struct {
	Username  string `json:"username,omitempty"`
	Automated bool   `json:"automated,omitempty"`
}

type Operation struct {
	Sync        *SyncOperation     `json:"sync,omitempty"`
	InitiatedBy OperationInitiator `json:"initiatedBy,omitempty"`
}

type ResourceResult struct {
	Group     string `json:"group,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
	Status    string `json:"status,omitempty"`
	Message   string `json:"message,omitempty"`
	HookType  string `json:"hookType,omitempty"`
	HookPhase string `json:"hookPhase,omitempty"`
}

type SyncOperationResult struct {
	Revision  string           `json:"revision,omitempty"`
	Revisions []string         `json:"revisions,omitempty"`
	Source    any              `json:"source,omitempty"`
	Sources   []any            `json:"sources,omitempty"`
	Resources []ResourceResult `json:"resources,omitempty"`
}

type OperationState struct {
	Phase      string               `json:"phase,omitempty"`
	Message    string               `json:"message,omitempty"`
	StartedAt  time.Time            `json:"startedAt,omitempty"`
	FinishedAt time.Time            `json:"finishedAt,omitempty"`
	Operation  Operation            `json:"operation,omitempty"`
	SyncResult *SyncOperationResult `json:"syncResult,omitempty"`
}

func (o OperationState) resolvedRevision() string {
	if o.SyncResult != nil && o.SyncResult.Revision != "" {
		return o.SyncResult.Revision
	}
	if o.Operation.Sync != nil {
		return o.Operation.Sync.Revision
	}
	return ""
}

type ApplicationStatus struct {
	Sync           SyncStatus          `json:"sync"`
	Health         HealthStatus        `json:"health"`
	OperationState OperationState      `json:"operationState,omitempty"`
	History        []DeploymentHistory `json:"history,omitempty"`
	Resources      []ResourceStatus    `json:"resources,omitempty"`
}

type ArgoApplication struct {
	Metadata ApplicationMetadata `json:"metadata"`
	Spec     ApplicationSpec     `json:"spec"`
	Status   ApplicationStatus   `json:"status"`
}

type ApplicationWatchEvent struct {
	Type        string          `json:"type"`
	Application ArgoApplication `json:"application"`
}

type WatchEventResult struct {
	Result ApplicationWatchEvent `json:"result"`
}

type ListApplicationsResult struct {
	Apps            []model.App
	ResourceVersion string
}

var AppListFields = []string{
	"metadata.resourceVersion",
	"items.metadata.name",
	"items.metadata.namespace",
	"items.metadata.ownerReferences",
	"items.spec",
	"items.status.sync.status",
	"items.status.health",
	"items.status.operationState.phase",
	"items.status.operationState.finishedAt",
	"items.status.operationState.startedAt",
}

var AppWatchFields []string

type DeploymentHistory struct {
	ID              int                `json:"id"`
	Revision        string             `json:"revision"`
	DeployedAt      time.Time          `json:"deployedAt"`
	DeployStartedAt *time.Time         `json:"deployStartedAt,omitempty"`
	InitiatedBy     OperationInitiator `json:"initiatedBy,omitempty"`
	Source          *ApplicationSource `json:"source,omitempty"`
}

type RevisionMetadataResponse struct {
	Author  string    `json:"author"`
	Date    time.Time `json:"date"`
	Message string    `json:"message"`
	Tags    []string  `json:"tags,omitempty"`
}

type ManagedResourceDiff struct {
	Group               string `json:"group,omitempty"`
	Kind                string `json:"kind,omitempty"`
	Namespace           string `json:"namespace,omitempty"`
	Name                string `json:"name,omitempty"`
	TargetState         string `json:"targetState,omitempty"`
	LiveState           string `json:"liveState,omitempty"`
	Diff                string `json:"diff,omitempty"`
	Hook                bool   `json:"hook,omitempty"`
	NormalizedLiveState string `json:"normalizedLiveState,omitempty"`
	PredictedLiveState  string `json:"predictedLiveState,omitempty"`
}

type ManagedResourcesResponse struct {
	Items []ManagedResourceDiff `json:"items"`
}

type ApplicationService struct {
	client *Client
}

func NewApplicationService(server *model.Server) *ApplicationService {
	return &ApplicationService{
		client: NewClient(server),
	}
}

func (s *ApplicationService) ListApplications(ctx context.Context) ([]model.App, error) {
	result, err := s.ListApplicationsWithMeta(ctx)
	if err != nil {
		return nil, err
	}
	return result.Apps, nil
}

func (s *ApplicationService) ListApplicationsWithMeta(ctx context.Context) (*ListApplicationsResult, error) {
	data, err := s.client.Get(ctx, appListEndpoint())
	if err != nil {
		return nil, fmt.Errorf("failed to list applications: %w", err)
	}

	var withItems struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &withItems); err != nil {
		return nil, fmt.Errorf("failed to parse applications response: %w", err)
	}

	rawItems, err := appListItems(data, withItems.Items)
	if err != nil {
		return nil, err
	}

	return &ListApplicationsResult{
		Apps:            s.convertAppListItems(rawItems),
		ResourceVersion: withItems.Metadata.ResourceVersion,
	}, nil
}

func appListEndpoint() string {
	endpoint := "/api/v1/applications"
	if len(AppListFields) > 0 {
		endpoint += "?fields=" + url.QueryEscape(strings.Join(AppListFields, ","))
	}
	return endpoint
}

func appListItems(data []byte, items []json.RawMessage) ([]json.RawMessage, error) {
	if len(items) > 0 {
		return items, nil
	}
	var rawItems []json.RawMessage
	if err := json.Unmarshal(data, &rawItems); err != nil {
		return nil, fmt.Errorf("failed to parse applications array: %w", err)
	}
	return rawItems, nil
}

func (s *ApplicationService) convertAppListItems(rawItems []json.RawMessage) []model.App {
	apps := make([]model.App, 0, len(rawItems))
	for _, raw := range rawItems {
		var argoApp ArgoApplication
		if err := json.Unmarshal(raw, &argoApp); err != nil {
			continue
		}

		app := s.ConvertToApp(argoApp)
		fillAppStatusFromRaw(&app, raw)
		apps = append(apps, app)
	}
	return apps
}

func fillAppStatusFromRaw(app *model.App, raw json.RawMessage) {
	if !isUnknownAppStatus(app.Sync) && !isUnknownAppStatus(app.Health) {
		return
	}
	if sMap, ok := rawAppStatusMap(raw); ok {
		if v, ok := rawAppStatus(sMap, "sync"); ok && isUnknownAppStatus(app.Sync) {
			app.Sync = v
		}
		if v, ok := rawAppStatus(sMap, "health"); ok && isUnknownAppStatus(app.Health) {
			app.Health = v
		}
	}
	if app.Sync == "" {
		app.Sync = "Unknown"
	}
	if app.Health == "" {
		app.Health = "Unknown"
	}
}

func isUnknownAppStatus(status string) bool {
	return status == "" || status == "Unknown"
}

func rawAppStatusMap(raw json.RawMessage) (map[string]interface{}, bool) {
	var root map[string]interface{}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, false
	}
	sMap, ok := root["status"].(map[string]interface{})
	return sMap, ok
}

func rawAppStatus(sMap map[string]interface{}, key string) (string, bool) {
	m, ok := sMap[key].(map[string]interface{})
	if !ok {
		return "", false
	}
	v, ok := m["status"].(string)
	return v, ok && v != ""
}

func (s *ApplicationService) GetManagedResourceDiffs(ctx context.Context, appName string, appNamespace string) ([]ManagedResourceDiff, error) {
	if appName == "" {
		return nil, fmt.Errorf("application name is required")
	}
	path := fmt.Sprintf("/api/v1/applications/%s/managed-resources", url.PathEscape(appName))
	if appNamespace != "" {
		path += "?appNamespace=" + url.QueryEscape(appNamespace)
	}
	data, err := s.client.Get(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("failed to get managed resources: %w", err)
	}

	var withItems ManagedResourcesResponse
	if err := json.Unmarshal(data, &withItems); err == nil && len(withItems.Items) > 0 {
		return withItems.Items, nil
	}
	var arr []ManagedResourceDiff
	if err := json.Unmarshal(data, &arr); err == nil {
		return arr, nil
	}
	return []ManagedResourceDiff{}, nil
}

func (s *ApplicationService) SyncApplication(ctx context.Context, appName string, opts *SyncOptions) error {
	if opts == nil {
		opts = &SyncOptions{}
	}

	reqBody := syncRequestBody(opts)

	path := fmt.Sprintf("/api/v1/applications/%s/sync", url.PathEscape(appName))
	if opts.AppNamespace != "" {
		path += "?appNamespace=" + url.QueryEscape(opts.AppNamespace)
	}

	_, err := s.client.Post(ctx, path, reqBody)
	if err != nil {
		return fmt.Errorf("failed to sync application %s: %w", appName, err)
	}

	return nil
}

func syncRequestBody(opts *SyncOptions) map[string]interface{} {
	reqBody := map[string]interface{}{
		"prune":        opts.Prune,
		"dryRun":       opts.DryRun,
		"appNamespace": opts.AppNamespace,
	}

	if len(opts.Resources) > 0 {
		reqBody["resources"] = opts.Resources
	}

	if opts.Force {
		reqBody["strategy"] = map[string]interface{}{
			"hook": map[string]interface{}{
				"force": true,
			},
		}
	}
	return reqBody
}

func isStreamClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

type WatchOptions struct {
	ResourceVersion string
	Fields          []string
	Projects        []string
}

func (s *ApplicationService) WatchApplications(ctx context.Context, eventChan chan<- ApplicationWatchEvent) error {
	return s.WatchApplicationsWithOptions(ctx, eventChan, nil)
}

func (s *ApplicationService) WatchApplicationsWithOptions(ctx context.Context, eventChan chan<- ApplicationWatchEvent, opts *WatchOptions) error {
	endpoint := appWatchEndpoint(opts)

	cblog.With("component", "api").Info("WatchApplications: attempting to establish stream", "endpoint", endpoint)
	streamResp, err := s.client.Stream(ctx, endpoint)
	if err != nil {
		cblog.With("component", "api").Error("WatchApplications: failed to establish stream", "error", err)
		return fmt.Errorf("failed to start watch stream: %w", err)
	}
	cblog.With("component", "api").Info("WatchApplications: stream established successfully")

	sseReader := newAppWatchReader(streamResp.Body)
	defer sseReader.Close()

	cblog.With("component", "api").Info("WatchApplications: starting to read from stream")

	w := &appWatchLoop{sseReader: sseReader, events: eventChan}
	for {
		if stop, err := w.step(ctx); stop {
			return err
		}
	}
}

func appWatchEndpoint(opts *WatchOptions) string {
	endpoint := "/api/v1/stream/applications"
	params := url.Values{}

	if opts != nil {
		if opts.ResourceVersion != "" {
			params.Set("resourceVersion", opts.ResourceVersion)
		}
		if len(opts.Fields) > 0 {
			params.Set("fields", strings.Join(opts.Fields, ","))
		}
		for _, p := range opts.Projects {
			params.Add("projects", p)
		}
	}

	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	return endpoint
}

func newAppWatchReader(body io.ReadCloser) *AccumulatingSSEReader {
	sseConfig := DefaultSSEConfig()
	sseReader := NewAccumulatingSSEReader(body, sseConfig)

	cblog.With("component", "api").Info("WatchApplications: configured AccumulatingSSEReader",
		"initialBuffer", sseConfig.InitialBuffer,
		"maxBuffer", sseConfig.MaxBuffer,
		"maxAccumulated", sseConfig.MaxAccumulated)
	return sseReader
}

type appWatchLoop struct {
	sseReader *AccumulatingSSEReader
	events    chan<- ApplicationWatchEvent
}

func (w *appWatchLoop) step(ctx context.Context) (stop bool, err error) {
	if ctx.Err() != nil {
		cblog.With("component", "api").Debug("WatchApplications: context cancelled")
		return true, ctx.Err()
	}

	eventData, err := w.sseReader.ReadEvent()
	if err != nil {
		return true, w.readError(err)
	}

	if len(eventData) == 0 {
		return false, nil
	}

	err = w.handleEvent(ctx, eventData)
	return err != nil, err
}

func (w *appWatchLoop) readError(err error) error {
	if isStreamClosed(err) {
		cblog.With("component", "api").Debug("WatchApplications: stream ended normally")
		return nil
	}

	if errors.Is(err, ErrEventTooLarge) {
		metrics := w.sseReader.Metrics()
		cblog.With("component", "api").Error("WatchApplications: SSE event too large",
			"maxEventSize", metrics.MaxEventSize,
			"bufferResizes", metrics.BufferResizes,
			"error", err)
		return fmt.Errorf("SSE event exceeds maximum size: %w", err)
	}

	return fmt.Errorf("error reading SSE event: %w", err)
}

func (w *appWatchLoop) handleEvent(ctx context.Context, eventData []byte) error {
	for _, line := range strings.Split(string(eventData), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == ":" {
			continue
		}

		cblog.With("component", "api").Debug("WatchApplications: processing line from event", "line", line)
		if err := w.handleLine(ctx, line); err != nil {
			return err
		}
	}
	return nil
}

func (w *appWatchLoop) handleLine(ctx context.Context, line string) error {
	if !strings.HasPrefix(line, "data: ") {
		if !strings.HasPrefix(line, ":") {
			cblog.With("component", "api").Debug("WatchApplications: skipping non-data line", "line", line)
		}
		return nil
	}

	dataLine := strings.TrimPrefix(line, "data: ")
	var eventResult WatchEventResult
	if err := json.Unmarshal([]byte(dataLine), &eventResult); err != nil {
		cblog.With("component", "api").Warn("WatchApplications: failed to unmarshal event", "error", err, "line", dataLine)
		return nil
	}
	cblog.With("component", "api").Debug("WatchApplications: parsed event", "type", eventResult.Result.Type, "app", eventResult.Result.Application.Metadata.Name)

	select {
	case w.events <- eventResult.Result:
		cblog.With("component", "api").Debug("WatchApplications: sent event to channel")
		return nil
	case <-ctx.Done():
		cblog.With("component", "api").Debug("WatchApplications: context cancelled during send")
		return ctx.Err()
	}
}

type SyncResourceTarget struct {
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

type SyncOptions struct {
	Prune        bool                 `json:"prune,omitempty"`
	DryRun       bool                 `json:"dryRun,omitempty"`
	Force        bool                 `json:"force,omitempty"`
	AppNamespace string               `json:"appNamespace,omitempty"`
	Resources    []SyncResourceTarget `json:"resources,omitempty"`
}

func (s *ApplicationService) ConvertToApp(argoApp ArgoApplication) model.App {
	app := model.App{
		Name:             argoApp.Metadata.Name,
		Sync:             argoApp.Status.Sync.Status,
		Health:           argoApp.Status.Health.Status,
		AutoSyncEnabled:  argoApp.Spec.AutoSyncEnabled(),
		AutoSyncPrune:    automatedPrune(argoApp.Spec),
		AutoSyncSelfHeal: automatedSelfHeal(argoApp.Spec),
	}

	if argoApp.Spec.Project != "" {
		app.Project = &argoApp.Spec.Project
	}

	if argoApp.Metadata.Namespace != "" {
		app.AppNamespace = &argoApp.Metadata.Namespace
	}

	if argoApp.Spec.Destination.Namespace != "" {
		app.Namespace = &argoApp.Spec.Destination.Namespace
	}

	app.ClusterID, app.ClusterLabel = destinationCluster(argoApp.Spec.Destination)
	app.SyncOp = syncOpSummary(argoApp)
	app.ApplicationSet = applicationSetOwner(argoApp.Metadata.OwnerReferences)
	normalizeAppStatus(&app)

	return app
}

func destinationCluster(dest ApplicationDestination) (id, label *string) {
	if dest.Name == "" && dest.Server == "" {
		return nil, nil
	}
	clusterID := destinationClusterID(dest)
	clusterLabel := clusterID
	return &clusterID, &clusterLabel
}

func destinationClusterID(dest ApplicationDestination) string {
	if dest.Name != "" {
		return dest.Name
	}
	if dest.Server == "https://kubernetes.default.svc" {
		return "in-cluster"
	}
	if u, err := url.Parse(dest.Server); err == nil && u.Host != "" {
		return u.Host
	}
	return dest.Server
}

func syncOpSummary(argoApp ArgoApplication) *model.SyncOpSummary {
	opState := argoApp.Status.OperationState
	if opState.Phase == "" {
		return nil
	}
	return &model.SyncOpSummary{
		Phase:                     opState.Phase,
		StartedAt:                 opState.StartedAt,
		FinishedAt:                opState.FinishedAt,
		Revision:                  opState.resolvedRevision(),
		InitiatedBy:               opState.Operation.InitiatedBy.Username,
		Automated:                 opState.Operation.InitiatedBy.Automated,
		AwaitingPruneConfirmation: awaitingPruneConfirmation(argoApp),
	}
}

func applicationSetOwner(refs []OwnerReference) *string {
	for _, ref := range refs {
		if ref.Kind == "ApplicationSet" {
			return &ref.Name
		}
	}
	return nil
}

func normalizeAppStatus(app *model.App) {
	if app.Sync == "" {
		app.Sync = "Unknown"
	}
	if app.Health == "" {
		app.Health = "Unknown"
	}
}

func ConvertOperationState(argoApp ArgoApplication) *model.SyncStatusDetails {
	opState := argoApp.Status.OperationState
	if opState.Phase == "" {
		return nil
	}

	resources := syncResourceResults(opState.SyncResult)
	operation, note := describeOperation(argoApp)
	return &model.SyncStatusDetails{
		AwaitingPruneConfirmation: awaitingPruneConfirmation(argoApp),
		Operation:                 operation,
		OperationNote:             note,
		Phase:                     opState.Phase,
		Message:                   shortenShas(flattenWhitespace(opState.Message)),
		StartedAt:                 opState.StartedAt,
		FinishedAt:                opState.FinishedAt,
		Revision:                  opState.resolvedRevision(),
		InitiatedBy:               opState.Operation.InitiatedBy.Username,
		Automated:                 opState.Operation.InitiatedBy.Automated,
		Resources:                 resources,
	}
}

func syncResourceResults(result *SyncOperationResult) []model.SyncResourceResult {
	if result == nil {
		return nil
	}
	var resources []model.SyncResourceResult
	for _, r := range result.Resources {
		resources = append(resources, model.SyncResourceResult{
			Kind:      r.Kind,
			Namespace: r.Namespace,
			Name:      r.Name,
			Status:    syncResourceStatus(r),
			Message:   shortenShas(flattenWhitespace(r.Message)),
		})
	}
	return resources
}

func syncResourceStatus(r ResourceResult) string {
	if r.HookType != "" && r.HookPhase != "" {
		return r.HookPhase
	}
	return r.Status
}

func describeOperation(argoApp ArgoApplication) (operation, note string) {
	if argoApp.Metadata.DeletionTimestamp != "" {
		return "Deleting", ""
	}

	sync := argoApp.Status.OperationState.Operation.Sync
	if sync == nil {
		return "Sync", ""
	}

	var qualifiers []string
	if sync.DryRun {
		qualifiers = append(qualifiers, "dry run")
	}
	if len(sync.Resources) > 0 {
		qualifiers = append(qualifiers, "partial")
	}
	return "Sync", strings.Join(qualifiers, ", ")
}

func (app *ArgoApplication) HasMultipleSources() bool {
	return len(app.Spec.Sources) > 0
}

func (app *ArgoApplication) GetPrimarySource() *ApplicationSource {
	if app.Spec.Source != nil {
		return app.Spec.Source
	}
	if len(app.Spec.Sources) > 0 {
		return &app.Spec.Sources[0]
	}
	return nil
}

type ResourceNode struct {
	Kind           string          `json:"kind"`
	Name           string          `json:"name"`
	Namespace      *string         `json:"namespace,omitempty"`
	Version        string          `json:"version"`
	Group          string          `json:"group"`
	UID            string          `json:"uid"`
	Health         *ResourceHealth `json:"health,omitempty"`
	Status         string          `json:"status"`
	NetworkingInfo *NetworkingInfo `json:"networkingInfo,omitempty"`
	ResourceRef    ResourceRef     `json:"resourceRef"`
	ParentRefs     []ResourceRef   `json:"parentRefs,omitempty"`
	Info           []ResourceInfo  `json:"info,omitempty"`
	CreatedAt      *time.Time      `json:"createdAt,omitempty"`
}

type ResourceHealth struct {
	Status  *string `json:"status,omitempty"`
	Message *string `json:"message,omitempty"`
}

type NetworkingInfo struct {
	TargetLabels map[string]string `json:"targetLabels,omitempty"`
	TargetRefs   []ResourceRef     `json:"targetRefs,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	Ingress      []IngressInfo     `json:"ingress,omitempty"`
}

type IngressInfo struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
}

type ResourceRef struct {
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Namespace *string `json:"namespace,omitempty"`
	Group     string  `json:"group"`
	Version   string  `json:"version"`
	UID       string  `json:"uid"`
}

type ResourceInfo struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type ResourceTree struct {
	Nodes []ResourceNode `json:"nodes"`
}

type ResourceStatus struct {
	Group                        string          `json:"group"`
	Kind                         string          `json:"kind"`
	Name                         string          `json:"name"`
	Namespace                    string          `json:"namespace,omitempty"`
	Status                       string          `json:"status"`
	Version                      string          `json:"version"`
	Health                       *ResourceHealth `json:"health,omitempty"`
	RequiresPruning              bool            `json:"requiresPruning,omitempty"`
	RequiresDeletionConfirmation bool            `json:"requiresDeletionConfirmation,omitempty"`
}

func (s *ApplicationService) GetResourceTree(ctx context.Context, appName, appNamespace string) (*ResourceTree, error) {
	path := fmt.Sprintf("/api/v1/applications/%s/resource-tree", url.PathEscape(appName))
	if appNamespace != "" {
		path += "?appNamespace=" + url.QueryEscape(appNamespace)
	}

	resp, err := s.client.Get(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("failed to get resource tree for application %s: %w", appName, err)
	}

	var tree ResourceTree
	if err := json.Unmarshal(resp, &tree); err != nil {
		return nil, fmt.Errorf("failed to decode resource tree response: %w", err)
	}

	return &tree, nil
}

type ResourceTreeStreamResult struct {
	Result ResourceTree `json:"result"`
}

func (s *ApplicationService) WatchResourceTree(ctx context.Context, appName, appNamespace string, out chan<- ResourceTree) error {
	if appName == "" {
		return fmt.Errorf("application name is required")
	}
	path := resourceTreeStreamPath(appName, appNamespace)
	cblog.With("component", "api").Debug("Starting resource tree watch", "app", appName, "path", path)
	streamResp, err := s.client.Stream(ctx, path)
	if err != nil {
		cblog.With("component", "api").Error("Failed to start resource tree watch", "err", err, "app", appName)
		return fmt.Errorf("failed to start resource tree watch: %w", err)
	}

	sseReader := newTreeWatchReader(streamResp.Body, appName)
	defer sseReader.Close()

	w := &treeWatchLoop{appName: appName, sseReader: sseReader, out: out}
	for {
		if stop, err := w.step(ctx); stop {
			return err
		}
	}
}

func resourceTreeStreamPath(appName, appNamespace string) string {
	path := fmt.Sprintf("/api/v1/stream/applications/%s/resource-tree", url.PathEscape(appName))
	if appNamespace != "" {
		path += "?appNamespace=" + url.QueryEscape(appNamespace)
	}
	return path
}

func newTreeWatchReader(body io.ReadCloser, appName string) *AccumulatingSSEReader {
	sseConfig := DefaultSSEConfig()
	sseReader := NewAccumulatingSSEReader(body, sseConfig)
	cblog.With("component", "api").Debug("Resource tree stream established", "app", appName)

	cblog.With("component", "api").Debug("WatchResourceTree: configured AccumulatingSSEReader",
		"app", appName,
		"initialBuffer", sseConfig.InitialBuffer,
		"maxBuffer", sseConfig.MaxBuffer,
		"maxAccumulated", sseConfig.MaxAccumulated)
	return sseReader
}

type treeWatchLoop struct {
	appName     string
	sseReader   *AccumulatingSSEReader
	out         chan<- ResourceTree
	treesParsed int
}

func (w *treeWatchLoop) step(ctx context.Context) (stop bool, err error) {
	if ctx.Err() != nil {
		cblog.With("component", "api").Debug("Context cancelled, stopping tree watch", "app", w.appName)
		return true, ctx.Err()
	}

	eventData, err := w.sseReader.ReadEvent()
	if err != nil {
		return true, w.readError(err)
	}

	if len(eventData) == 0 {
		return false, nil
	}

	err = w.handleEvent(ctx, eventData)
	return err != nil, err
}

func (w *treeWatchLoop) readError(err error) error {
	if isStreamClosed(err) {
		cblog.With("component", "api").Debug("WatchResourceTree: stream ended normally", "app", w.appName)
		return nil
	}

	if errors.Is(err, ErrEventTooLarge) {
		metrics := w.sseReader.Metrics()
		cblog.With("component", "api").Error("WatchResourceTree: SSE event too large",
			"app", w.appName,
			"maxEventSize", metrics.MaxEventSize,
			"bufferResizes", metrics.BufferResizes,
			"error", err)
		return fmt.Errorf("resource tree SSE event exceeds maximum size: %w", err)
	}

	return fmt.Errorf("error reading SSE event: %w", err)
}

func (w *treeWatchLoop) handleEvent(ctx context.Context, eventData []byte) error {
	for _, line := range strings.Split(string(eventData), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == ":" {
			continue
		}

		if err := w.handleLine(ctx, line); err != nil {
			return err
		}
	}
	return nil
}

func (w *treeWatchLoop) handleLine(ctx context.Context, line string) error {
	if !strings.HasPrefix(line, "data: ") {
		cblog.With("component", "api").Debug("Skipping non-data SSE line", "line", line)
		return nil
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	cblog.With("component", "api").Debug("Received tree stream event", "app", w.appName, "data", jsonData)

	var res ResourceTreeStreamResult
	if err := json.Unmarshal([]byte(jsonData), &res); err != nil {
		cblog.With("component", "api").Warn("Failed to parse tree stream event", "err", err, "data", jsonData)
		return nil
	}
	w.treesParsed++
	cblog.With("component", "api").Debug("Sending tree update", "app", w.appName, "event", w.treesParsed)
	select {
	case w.out <- res.Result:
		cblog.With("component", "api").Debug("Tree update sent", "app", w.appName, "event", w.treesParsed)
		return nil
	case <-ctx.Done():
		cblog.With("component", "api").Debug("Context done while sending, stopping", "app", w.appName)
		return ctx.Err()
	}
}

func (s *ApplicationService) GetUserInfo(ctx context.Context) (string, error) {
	data, err := s.client.Get(ctx, "/api/v1/session/userinfo")
	if err != nil {
		return "", fmt.Errorf("failed to get user info: %w", err)
	}
	var info struct {
		Username string `json:"username"`
	}
	_ = json.Unmarshal(data, &info)
	return info.Username, nil
}

func (s *ApplicationService) GetApplication(ctx context.Context, name string, appNamespace *string) (*ArgoApplication, error) {
	endpoint := fmt.Sprintf("/api/v1/applications/%s", name)
	if appNamespace != nil && *appNamespace != "" {
		endpoint += "?appNamespace=" + url.QueryEscape(*appNamespace)
	}

	resp, err := s.client.Get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to get application %s: %w", name, err)
	}

	var app ArgoApplication
	if err := json.Unmarshal(resp, &app); err != nil {
		return nil, fmt.Errorf("failed to decode application response: %w", err)
	}

	return &app, nil
}

type RefreshOptions struct {
	Hard         bool
	AppNamespace *string
}

func (s *ApplicationService) RefreshApplication(ctx context.Context, name string, opts *RefreshOptions) error {
	if name == "" {
		return fmt.Errorf("application name is required")
	}

	params := url.Values{}
	if opts != nil && opts.Hard {
		params.Set("refresh", "hard")
	} else {
		params.Set("refresh", "true")
	}
	if opts != nil && opts.AppNamespace != nil && *opts.AppNamespace != "" {
		params.Set("appNamespace", *opts.AppNamespace)
	}

	endpoint := fmt.Sprintf("/api/v1/applications/%s?%s", url.PathEscape(name), params.Encode())

	_, err := s.client.Get(ctx, endpoint)
	if err != nil {
		return fmt.Errorf("failed to refresh application %s: %w", name, err)
	}

	return nil
}

func (s *ApplicationService) GetRevisionMetadata(ctx context.Context, name string, revision string, appNamespace *string) (*model.RevisionMetadata, error) {
	endpoint := fmt.Sprintf("/api/v1/applications/%s/revisions/%s/metadata", url.PathEscape(name), url.PathEscape(revision))
	if appNamespace != nil && *appNamespace != "" {
		endpoint += "?appNamespace=" + url.QueryEscape(*appNamespace)
	}

	resp, err := s.client.Get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to get revision metadata for %s@%s: %w", name, revision, err)
	}

	var metadata RevisionMetadataResponse
	if err := json.Unmarshal(resp, &metadata); err != nil {
		return nil, fmt.Errorf("failed to decode revision metadata response: %w", err)
	}

	return &model.RevisionMetadata{
		Author:  metadata.Author,
		Date:    metadata.Date,
		Message: metadata.Message,
		Tags:    metadata.Tags,
	}, nil
}

func (s *ApplicationService) DisableAutoSync(ctx context.Context, name string, appNamespace *string) error {
	endpoint := "/api/v1/applications/" + url.PathEscape(name)

	body := map[string]interface{}{
		"name":      name,
		"patch":     `{"spec":{"syncPolicy":{"automated":null}}}`,
		"patchType": "merge",
	}
	if appNamespace != nil && *appNamespace != "" {
		body["appNamespace"] = *appNamespace
	}

	if _, err := s.client.Patch(ctx, endpoint, body); err != nil {
		return fmt.Errorf("failed to disable auto-sync for %s: %w", name, err)
	}

	return nil
}

func (s *ApplicationService) SetAutomatedSyncPolicy(ctx context.Context, name string, appNamespace *string, enabled, prune, selfHeal bool, serverVersion string) (storedEnabled, storedPrune, storedSelfHeal bool, err error) {
	endpoint := "/api/v1/applications/" + url.PathEscape(name)

	patch, err := automatedSyncPolicyPatch(serverVersion, enabled, prune, selfHeal)
	if err != nil {
		return false, false, false, fmt.Errorf("failed to set automated sync policy for %s: %w", name, err)
	}
	body := map[string]interface{}{
		"name":      name,
		"patch":     patch,
		"patchType": "merge",
	}
	if appNamespace != nil && *appNamespace != "" {
		body["appNamespace"] = *appNamespace
	}

	if _, err := s.client.Patch(ctx, endpoint, body); err != nil {
		return false, false, false, fmt.Errorf("failed to set automated sync policy for %s: %w", name, err)
	}
	storedEnabled, storedPrune, storedSelfHeal = storedAutomatedPolicy(serverVersion, enabled, prune, selfHeal)
	return storedEnabled, storedPrune, storedSelfHeal, nil
}

func (s *ApplicationService) TerminateOperation(ctx context.Context, name string, appNamespace *string) error {
	endpoint := fmt.Sprintf("/api/v1/applications/%s/operation", url.PathEscape(name))
	if appNamespace != nil && *appNamespace != "" {
		endpoint += "?appNamespace=" + url.QueryEscape(*appNamespace)
	}

	if _, err := s.client.Delete(ctx, endpoint); err != nil {
		return fmt.Errorf("failed to terminate operation for %s: %w", name, err)
	}

	return nil
}

func IsNoOperationInProgress(err error) bool {
	return err != nil && strings.Contains(err.Error(), "No operation is in progress")
}

func IsAnotherOperationInProgress(err error) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		if strings.Contains(err.Error(), "another operation is already in progress") {
			return true
		}
	}
	return false
}

func (s *ApplicationService) GetApplicationManifests(ctx context.Context, name string, revision string, appNamespace *string) ([]string, error) {
	endpoint := fmt.Sprintf("/api/v1/applications/%s/manifests?revision=%s", url.PathEscape(name), url.QueryEscape(revision))
	if appNamespace != nil && *appNamespace != "" {
		endpoint += "&appNamespace=" + url.QueryEscape(*appNamespace)
	}

	resp, err := s.client.Get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to get manifests for %s@%s: %w", name, revision, err)
	}

	var response struct {
		Manifests []string `json:"manifests"`
	}
	if err := json.Unmarshal(resp, &response); err != nil {
		return nil, fmt.Errorf("failed to decode manifests response: %w", err)
	}

	return response.Manifests, nil
}

func (s *ApplicationService) RollbackApplication(ctx context.Context, request model.RollbackRequest) error {
	endpoint := fmt.Sprintf("/api/v1/applications/%s/rollback", request.Name)
	if request.AppNamespace != nil && *request.AppNamespace != "" {
		endpoint += "?appNamespace=" + url.QueryEscape(*request.AppNamespace)
	}

	body := map[string]interface{}{
		"id":   request.ID,
		"name": request.Name,
	}

	if request.DryRun {
		body["dryRun"] = true
	}
	if request.Prune {
		body["prune"] = true
	}
	if request.AppNamespace != nil {
		body["appNamespace"] = *request.AppNamespace
	}

	_, err := s.client.Post(ctx, endpoint, body)
	if err != nil {
		return fmt.Errorf("failed to rollback application %s to deployment %d: %w", request.Name, request.ID, err)
	}

	return nil
}

type DeleteRequest struct {
	AppName           string
	AppNamespace      *string
	Cascade           bool
	PropagationPolicy string
}

func (s *ApplicationService) DeleteApplication(ctx context.Context, req DeleteRequest) error {
	if req.AppName == "" {
		return fmt.Errorf("application name is required")
	}

	endpoint := fmt.Sprintf("/api/v1/applications/%s", url.PathEscape(req.AppName))
	params := deleteApplicationParams(req)
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}

	_, err := s.client.Delete(ctx, endpoint)
	if err != nil {
		return fmt.Errorf("failed to delete application %s: %w", req.AppName, err)
	}

	return nil
}

func deleteApplicationParams(req DeleteRequest) url.Values {
	params := url.Values{}
	params.Set("cascade", fmt.Sprintf("%t", req.Cascade))
	setQueryIfSet(params, "propagationPolicy", req.PropagationPolicy)
	setQueryIfSet(params, "appNamespace", appNamespaceValue(req.AppNamespace))
	return params
}

func setQueryIfSet(params url.Values, key, value string) {
	if value != "" {
		params.Set(key, value)
	}
}

func appNamespaceValue(appNamespace *string) string {
	if appNamespace == nil {
		return ""
	}
	return *appNamespace
}

type DeleteResourceRequest struct {
	AppName      string
	AppNamespace *string
	ResourceName string
	Kind         string
	Namespace    string
	Version      string
	Group        string
	Orphan       bool
	Force        bool
}

func (s *ApplicationService) DeleteResource(ctx context.Context, req DeleteResourceRequest) error {
	if req.AppName == "" {
		return fmt.Errorf("application name is required")
	}
	if req.Kind == "" || req.ResourceName == "" {
		return fmt.Errorf("resource kind and name are required")
	}

	endpoint := fmt.Sprintf("/api/v1/applications/%s/resource", url.PathEscape(req.AppName))
	endpoint += "?" + deleteResourceParams(req).Encode()

	_, err := s.client.Delete(ctx, endpoint)
	if err != nil {
		return fmt.Errorf("failed to delete resource %s/%s: %w", req.Kind, req.ResourceName, err)
	}

	return nil
}

func deleteResourceParams(req DeleteResourceRequest) url.Values {
	params := url.Values{}
	params.Set("resourceName", req.ResourceName)
	params.Set("kind", req.Kind)
	setQueryIfSet(params, "namespace", req.Namespace)
	setQueryIfSet(params, "version", req.Version)
	setQueryIfSet(params, "group", req.Group)
	if req.Orphan {
		params.Set("orphan", "true")
	}
	if req.Force {
		params.Set("force", "true")
	}
	setQueryIfSet(params, "appNamespace", appNamespaceValue(req.AppNamespace))
	return params
}

func ConvertDeploymentHistoryToRollbackRows(history []DeploymentHistory) []model.RollbackRow {
	rows := make([]model.RollbackRow, 0, len(history))

	for _, deployment := range history {
		row := model.RollbackRow{
			ID:              deployment.ID,
			Revision:        deployment.Revision,
			DeployedAt:      &deployment.DeployedAt,
			DeployStartedAt: deployment.DeployStartedAt,
			InitiatedBy:     deployment.InitiatedBy.Username,
			Automated:       deployment.InitiatedBy.Automated,
		}
		if deployment.Source != nil {
			row.Source = &model.RollbackSource{
				RepoURL:        deployment.Source.RepoURL,
				Path:           deployment.Source.Path,
				TargetRevision: deployment.Source.TargetRevision,
			}
		}
		rows = append(rows, row)
	}

	return rows
}

func (s *ApplicationService) RunResourceAction(ctx context.Context, req ResourceActionRequest) error {
	if req.AppName == "" {
		return fmt.Errorf("application name is required")
	}
	if req.ResourceName == "" {
		return fmt.Errorf("resource name is required")
	}
	if req.Kind == "" {
		return fmt.Errorf("resource kind is required")
	}
	if req.Action == "" {
		return fmt.Errorf("action is required")
	}

	endpoint := fmt.Sprintf("/api/v1/applications/%s/resource/actions/v2", url.PathEscape(req.AppName))

	_, err := s.client.Post(ctx, endpoint, resourceActionBody(req))
	if err != nil {
		return fmt.Errorf("failed to run action %s on %s/%s: %w", req.Action, req.Kind, req.ResourceName, err)
	}

	return nil
}

func resourceActionBody(req ResourceActionRequest) map[string]interface{} {
	body := map[string]interface{}{
		"name":         req.AppName,
		"resourceName": req.ResourceName,
		"kind":         req.Kind,
		"action":       req.Action,
	}
	setFieldIfSet(body, "namespace", req.Namespace)
	setFieldIfSet(body, "group", req.Group)
	setFieldIfSet(body, "version", req.Version)
	setFieldIfSet(body, "appNamespace", appNamespaceValue(req.AppNamespace))
	return body
}

func setFieldIfSet(body map[string]interface{}, key, value string) {
	if value != "" {
		body[key] = value
	}
}

func (s *ApplicationService) ListResourceActions(ctx context.Context, params ListResourceActionsParams) ([]string, error) {
	if params.AppName == "" {
		return nil, fmt.Errorf("application name is required")
	}
	if params.ResourceName == "" {
		return nil, fmt.Errorf("resource name is required")
	}
	if params.Kind == "" {
		return nil, fmt.Errorf("resource kind is required")
	}

	endpoint := fmt.Sprintf("/api/v1/applications/%s/resource/actions", url.PathEscape(params.AppName))
	endpoint += "?" + resourceActionsQuery(params).Encode()

	resp, err := s.client.Get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to list actions for %s/%s: %w", params.Kind, params.ResourceName, err)
	}

	return enabledActionNames(resp)
}

func resourceActionsQuery(params ListResourceActionsParams) url.Values {
	queryParams := url.Values{}
	queryParams.Set("resourceName", params.ResourceName)
	queryParams.Set("kind", params.Kind)
	setQueryIfSet(queryParams, "namespace", params.Namespace)
	setQueryIfSet(queryParams, "group", params.Group)
	setQueryIfSet(queryParams, "version", params.Version)
	setQueryIfSet(queryParams, "appNamespace", appNamespaceValue(params.AppNamespace))
	return queryParams
}

func enabledActionNames(resp []byte) ([]string, error) {
	var result struct {
		Actions []struct {
			Name     string `json:"name"`
			Disabled bool   `json:"disabled"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, fmt.Errorf("failed to parse actions response: %w", err)
	}

	var actions []string
	for _, action := range result.Actions {
		if !action.Disabled {
			actions = append(actions, action.Name)
		}
	}

	return actions, nil
}

type ListResourceActionsParams struct {
	AppName      string
	AppNamespace *string
	ResourceName string
	Namespace    string
	Kind         string
	Group        string
	Version      string
}
