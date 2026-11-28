package model

import (
	"time"
)

// View represents the current view in the navigation hierarchy
type View string

const (
	ViewClusters        View = "clusters"
	ViewNamespaces      View = "namespaces"
	ViewProjects        View = "projects"
	ViewApps            View = "apps"
	ViewTree            View = "tree"
	ViewApplicationSets View = "applicationsets"
	ViewContexts        View = "contexts"
)

// Mode represents the current application mode
type Mode string

const (
	ModeNormal                Mode = "normal"
	ModeLoading               Mode = "loading"
	ModeSearch                Mode = "search"
	ModeCommand               Mode = "command"
	ModeTheme                 Mode = "theme"
	ModeHelp                  Mode = "help"
	ModeConfirmSync           Mode = "confirm-sync"
	ModeRollback              Mode = "rollback"
	ModeConfirmAppDelete      Mode = "confirm-app-delete"
	ModeConfirmResourceDelete Mode = "confirm-resource-delete"
	ModeExternal              Mode = "external"
	ModeDiff                  Mode = "diff"
	ModeAuthRequired          Mode = "auth-required"
	ModeRulerLine             Mode = "rulerline"
	ModeError                 Mode = "error"
	ModeConnectionError       Mode = "connection-error"
	ModeCoreDetected          Mode = "core-detected"
	ModeUpgrade               Mode = "upgrade"
	ModeUpgradeError          Mode = "upgrade-error"
	ModeUpgradeSuccess        Mode = "upgrade-success"
	ModeNoDiff                Mode = "no-diff"
	ModeK9sContextSelect      Mode = "k9s-context-select"
	ModeK9sError              Mode = "k9s-error"
	ModeConfirmResourceSync   Mode = "confirm-resource-sync"
	ModeDefaultViewWarning    Mode = "default-view-warning"
	ModeResourceAction        Mode = "resource-action"
	ModeConfirmTerminate      Mode = "confirm-terminate"
	ModeConfirmSyncPolicy     Mode = "confirm-sync-policy"
)

// SyncOpSummary summarizes an application's last sync operation for the
// one-line display under the tree root; full per-resource results are
// fetched on demand when the sync-status pane opens.
type SyncOpSummary struct {
	Phase       string    `json:"phase"`
	StartedAt   time.Time `json:"startedAt"`
	FinishedAt  time.Time `json:"finishedAt"` // zero while the operation is running
	Revision    string    `json:"revision"`
	InitiatedBy string    `json:"initiatedBy"`
	Automated   bool      `json:"automated"`
}

// SyncResourceResult is one row of a sync operation's RESULT table.
type SyncResourceResult struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Status    string `json:"status"` // hook phase for hooks, result code otherwise
	Message   string `json:"message"`
}

// SyncStatusDetails is the full last-operation state shown in the
// sync-status pane, including per-resource results.
type SyncStatusDetails struct {
	Phase         string    `json:"phase"`
	Message       string    `json:"message"`
	StartedAt     time.Time `json:"startedAt"`
	FinishedAt    time.Time `json:"finishedAt"` // zero while the operation is running
	Revision      string    `json:"revision"`
	InitiatedBy   string    `json:"initiatedBy"`
	Automated     bool      `json:"automated"`
	Operation     string    `json:"operation"`
	OperationNote string    `json:"operationNote,omitempty"`
	// AwaitingPruneConfirmation explains an operation that would otherwise sit
	// in Running forever with no visible reason.
	AwaitingPruneConfirmation bool                 `json:"awaitingPruneConfirmation,omitempty"`
	Resources                 []SyncResourceResult `json:"resources"`
}

// App represents an ArgoCD application
type App struct {
	Name             string         `json:"name"`
	Sync             string         `json:"sync"`
	Health           string         `json:"health"`
	SyncOp           *SyncOpSummary `json:"syncOp,omitempty"`
	Project          *string        `json:"project,omitempty"`
	ClusterID        *string        `json:"clusterId,omitempty"`
	ClusterLabel     *string        `json:"clusterLabel,omitempty"`
	Namespace        *string        `json:"namespace,omitempty"`
	AppNamespace     *string        `json:"appNamespace,omitempty"`
	ApplicationSet   *string        `json:"applicationSet,omitempty"`
	AutoSyncEnabled  bool           `json:"autoSyncEnabled,omitempty"`
	AutoSyncPrune    bool           `json:"autoSyncPrune,omitempty"`
	AutoSyncSelfHeal bool           `json:"autoSyncSelfHeal,omitempty"`
}

// SortKey returns the values used for semantic ordering of apps.
func (a App) SortKey() SortKey {
	return SortKey{Health: a.Health, Sync: a.Sync, Name: a.Name}
}

// Server represents an ArgoCD server configuration
type Server struct {
	BaseURL         string `json:"baseUrl"`
	Token           string `json:"token"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	Insecure        bool   `json:"insecure,omitempty"`
	GrpcWebRootPath string `json:"grpcWebRootPath,omitempty"`
}

// TerminalState represents terminal dimensions
type TerminalState struct {
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

// Helper methods for set operations using map[string]bool

// NewStringSet creates a new string set
func NewStringSet() map[string]bool {
	return make(map[string]bool)
}

// StringSetFromSlice creates a string set from a slice
func StringSetFromSlice(items []string) map[string]bool {
	set := make(map[string]bool)
	for _, item := range items {
		set[item] = true
	}
	return set
}

// AddToStringSet adds an item to a string set
func AddToStringSet(set map[string]bool, item string) map[string]bool {
	if set == nil {
		set = make(map[string]bool)
	}
	set[item] = true
	return set
}

// RemoveFromStringSet removes an item from a string set
func RemoveFromStringSet(set map[string]bool, item string) map[string]bool {
	if set != nil {
		delete(set, item)
	}
	return set
}

// HasInStringSet checks if an item exists in a string set
func HasInStringSet(set map[string]bool, item string) bool {
	return set != nil && set[item]
}

// ResourceNode represents a Kubernetes resource in the ArgoCD application tree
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

// ResourceHealth represents the health status of a resource
type ResourceHealth struct {
	Status  *string `json:"status,omitempty"`
	Message *string `json:"message,omitempty"`
}

// NetworkingInfo represents networking information for a resource
type NetworkingInfo struct {
	TargetLabels map[string]string `json:"targetLabels,omitempty"`
	TargetRefs   []ResourceRef     `json:"targetRefs,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	Ingress      []IngressInfo     `json:"ingress,omitempty"`
}

// IngressInfo represents ingress information
type IngressInfo struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
}

// ResourceRef represents a reference to a Kubernetes resource
type ResourceRef struct {
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Namespace *string `json:"namespace,omitempty"`
	Group     string  `json:"group"`
	Version   string  `json:"version"`
	UID       string  `json:"uid"`
}

// ResourceInfo represents additional information about a resource
type ResourceInfo struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// RollbackSource identifies where a historical deployment came from
type RollbackSource struct {
	RepoURL        string `json:"repoURL"`
	Path           string `json:"path"`
	TargetRevision string `json:"targetRevision"`
}

// RollbackRow represents a deployment history entry for rollback selection
type RollbackRow struct {
	ID              int             `json:"id"`              // Deployment ID
	Revision        string          `json:"revision"`        // Git SHA/revision
	DeployedAt      *time.Time      `json:"deployedAt"`      // Deployment timestamp
	DeployStartedAt *time.Time      `json:"deployStartedAt"` // When the sync began
	InitiatedBy     string          `json:"initiatedBy"`     // Username, empty when automated
	Automated       bool            `json:"automated"`       // Deployed by automated sync policy
	Source          *RollbackSource `json:"source"`          // Repo/path/target at deploy time
	Author          *string         `json:"author"`          // Git author (loaded async)
	Date            *time.Time      `json:"date"`            // Git commit date
	Message         *string         `json:"message"`         // Git commit message
	MetaError       *string         `json:"metaError"`       // Error loading metadata
}

// RollbackState holds the state for rollback operations
type RollbackState struct {
	AppName         string        `json:"appName"`         // App being rolled back
	AppNamespace    *string       `json:"appNamespace"`    // App namespace
	Rows            []RollbackRow `json:"rows"`            // Deployment history
	SelectedIdx     int           `json:"selectedIdx"`     // Currently selected row
	CurrentRevision string        `json:"currentRevision"` // Current deployment revision
	Loading         bool          `json:"loading"`         // Loading state
	Error           string        `json:"error"`           // Error message
	Mode            string        `json:"mode"`            // "list" or "confirm"
	Prune           bool          `json:"prune"`           // Prune option
	Watch           bool          `json:"watch"`           // Watch option after rollback
	AutoSyncEnabled bool          `json:"autoSyncEnabled"` // App has an active automated sync policy
	LoadSeq         int           `json:"loadSeq"`         // Debounce seq for metadata fetches
	DetailOffset    int           `json:"detailOffset"`    // Detail pane scroll offset
	Notice          string        `json:"notice"`          // Transient notice shown in the detail pane
	ConfirmSelected int           `json:"confirmSelected"` // 0 = Yes, 1 = No/Cancel
}

// IsRedeploy reports whether the selected row is the current deployment —
// rolling back to it is really a redeploy.
func (r *RollbackState) IsRedeploy() bool {
	return r.SelectedIdx == 0
}

// SelectedRow returns the row under the cursor, or nil when out of range.
func (r *RollbackState) SelectedRow() *RollbackRow {
	if r.SelectedIdx < 0 || r.SelectedIdx >= len(r.Rows) {
		return nil
	}
	return &r.Rows[r.SelectedIdx]
}

// RevisionMetadata represents git commit metadata for a revision
type RevisionMetadata struct {
	Author  string    `json:"author"`
	Date    time.Time `json:"date"`
	Message string    `json:"message"`
	Tags    []string  `json:"tags,omitempty"`
}

// RollbackRequest represents a rollback API request
type RollbackRequest struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	DryRun       bool    `json:"dryRun,omitempty"`
	Prune        bool    `json:"prune,omitempty"`
	AppNamespace *string `json:"appNamespace,omitempty"`
}

// InstallMethod represents how argonaut was installed
type InstallMethod string

const (
	InstallMethodUnknown InstallMethod = "unknown"
	InstallMethodBrew    InstallMethod = "brew"
	InstallMethodAUR     InstallMethod = "aur"
	InstallMethodDocker  InstallMethod = "docker"
	InstallMethodManual  InstallMethod = "manual"
)

// UpdateInfo contains information about available updates
type UpdateInfo struct {
	Available           bool          `json:"available"`
	CurrentVersion      string        `json:"current_version"`
	LatestVersion       string        `json:"latest_version"`
	PublishedAt         time.Time     `json:"published_at"`
	InstallMethod       InstallMethod `json:"install_method"`
	DownloadURL         string        `json:"download_url,omitempty"`
	ChecksumURL         string        `json:"checksum_url,omitempty"`
	ChecksumSHA256      string        `json:"checksum_sha256,omitempty"`
	LastChecked         time.Time     `json:"last_checked"`
	CheckIntervalMin    int           `json:"check_interval_min"`
	NotificationShownAt *time.Time    `json:"notification_shown_at,omitempty"`
}

// ResourceDeleteTarget represents a resource to be deleted
type ResourceDeleteTarget struct {
	AppName   string `json:"appName"`
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Version   string `json:"version"`
}

// ResourceSyncTarget represents a resource to be synced
type ResourceSyncTarget struct {
	AppName   string `json:"appName"`
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// ResourceActionTarget identifies a resource on which a custom action is to be performed
type ResourceActionTarget struct {
	AppName      string  `json:"appName"`
	AppNamespace *string `json:"appNamespace,omitempty"`
	Group        string  `json:"group"`
	Version      string  `json:"version"`
	Kind         string  `json:"kind"`
	Namespace    string  `json:"namespace"`
	Name         string  `json:"name"`
}

// AppActionTarget identifies an Argo CD app by name and namespace
type AppActionTarget struct {
	AppName      string  `json:"appName"`
	AppNamespace *string `json:"appNamespace,omitempty"`
}

// SyncPolicyState holds the state for the sync-policy-operation confirmation
// A mixed flag means the selected apps disagree, so the control shows mixed
type SyncPolicyState struct {
	Targets       []AppActionTarget `json:"targets"`
	Enabled       bool              `json:"enabled"`
	Prune         bool              `json:"prune"`
	SelfHeal      bool              `json:"selfHeal"`
	EnabledMixed  bool              `json:"enabledMixed,omitempty"`
	PruneMixed    bool              `json:"pruneMixed,omitempty"`
	SelfHealMixed bool              `json:"selfHealMixed,omitempty"`
	// SaveSeq is the save this dialog started. A late completion from an
	// earlier save must not close this one
	SaveSeq         int    `json:"saveSeq,omitempty"`
	ConfirmSelected int    `json:"confirmSelected"` // 0 = Save, 1 = Cancel
	Loading         bool   `json:"loading"`
	Error           string `json:"error"`
}

// TerminateState holds the state for the terminate-operation confirmation.
// Clearing the modal means nil-ing the whole struct, so no field can outlive
// the modal that owns it.
type TerminateState struct {
	AppName         string  `json:"appName"`
	AppNamespace    *string `json:"appNamespace,omitempty"`
	ConfirmSelected int     `json:"confirmSelected"` // 0 = Terminate, 1 = Cancel
	Loading         bool    `json:"loading"`
	Error           string  `json:"error"`
}

// ResourceActionState holds the state for the resource actions modal
type ResourceActionState struct {
	Target      ResourceActionTarget `json:"target"`
	Actions     []string             `json:"actions"`
	SelectedIdx int                  `json:"selectedIdx"`
	// Filter is the currently-typed type-ahead buffer. It decays after a
	// short idle period via FilterSeq-tagged tick messages. Always lower-case.
	Filter    string `json:"filter,omitempty"`
	FilterSeq int    `json:"-"`
	Loading   bool   `json:"loading"`
	Executing bool   `json:"executing"`
	Error     string `json:"error"`
}
