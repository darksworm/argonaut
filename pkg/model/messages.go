package model

import (
	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

// Navigation Messages - correspond to TypeScript navigation actions

// SetViewMsg sets the current view
type SetViewMsg struct {
	View View
}

// SetSelectedIdxMsg sets the selected index
type SetSelectedIdxMsg struct {
	SelectedIdx int
}

// ResetNavigationMsg resets navigation state
type ResetNavigationMsg struct {
	View *View
}

// UpdateLastGPressedMsg updates the last G press timestamp
type UpdateLastGPressedMsg struct {
	Timestamp int64
}

// UpdateLastEscPressedMsg updates the last Esc press timestamp
type UpdateLastEscPressedMsg struct {
	Timestamp int64
}

// Selection Messages - correspond to TypeScript selection actions

// SetScopeClustersMsg sets the cluster scope
type SetScopeClustersMsg struct {
	Clusters map[string]bool
}

// SetScopeNamespacesMsg sets the namespace scope
type SetScopeNamespacesMsg struct {
	Namespaces map[string]bool
}

// SetScopeProjectsMsg sets the project scope
type SetScopeProjectsMsg struct {
	Projects map[string]bool
}

// SetSelectedAppsMsg sets the selected apps
type SetSelectedAppsMsg struct {
	Apps map[string]bool
}

// ClearAllSelectionsMsg clears all selections
type ClearAllSelectionsMsg struct{}

// ClearLowerLevelSelectionsMsg clears lower level selections based on view
type ClearLowerLevelSelectionsMsg struct {
	View View
}

// UI Messages - correspond to TypeScript UI actions

// SetSearchQueryMsg sets the search query
type SetSearchQueryMsg struct {
	Query string
}

// SetActiveFilterMsg sets the active filter
type SetActiveFilterMsg struct {
	Filter string
}

// SetCommandMsg sets the command
type SetCommandMsg struct {
	Command string
}

// BumpCommandInputKeyMsg bumps the command input key
type BumpCommandInputKeyMsg struct{}

// SetVersionOutdatedMsg sets the version outdated flag
type SetVersionOutdatedMsg struct {
	IsOutdated bool
}

// SetLatestVersionMsg sets the latest version
type SetLatestVersionMsg struct {
	Version *string
}

// ClearFiltersMsg clears all filters
type ClearFiltersMsg struct{}

// Modal Messages - correspond to TypeScript modal actions

// SetConfirmTargetMsg sets the confirm target
type SetConfirmTargetMsg struct {
	Target *string
}

// SetConfirmSyncPruneMsg sets the confirm sync prune flag
type SetConfirmSyncPruneMsg struct {
	SyncPrune bool
}

// SetConfirmSyncWatchMsg sets the confirm sync watch flag
type SetConfirmSyncWatchMsg struct {
	SyncWatch bool
}

// SetRollbackAppNameMsg sets the rollback app name
type SetRollbackAppNameMsg struct {
	AppName *string
}

// SetSyncViewAppMsg sets the sync view app
type SetSyncViewAppMsg struct {
	AppName *string
}

// ClearModalsMsg clears all modal state
type ClearModalsMsg struct{}

// Server/Data Messages - correspond to TypeScript data actions

// SetAppsMsg sets the applications list
type SetAppsMsg struct {
	Apps []App
}

// SetServerMsg sets the server configuration
type SetServerMsg struct {
	Server *Server
}

// SetModeMsg sets the application mode
type SetModeMsg struct {
	Mode Mode
}

// SetTerminalSizeMsg sets the terminal size
type SetTerminalSizeMsg struct {
	Rows int
	Cols int
}

// SetAPIVersionMsg sets the API version for the server it was fetched from
type SetAPIVersionMsg struct {
	Version     string
	Server      *Server
	SwitchEpoch int // Context switch epoch for stale message gating
}

// API Event Messages - correspond to ArgoApiService events

// AppsLoadedMsg is sent when apps are loaded
type AppsLoadedMsg struct {
	Apps            []App
	ResourceVersion string // For coordinating with watch stream
	SwitchEpoch     int    // Context switch epoch for stale message gating
}

// AppUpdatedMsg is sent when an app is updated
type AppUpdatedMsg struct {
	App           App
	ResourcesJSON []byte // JSON encoded []api.ResourceStatus for sync status updates
}

// AppDeletedMsg is sent when an app is deleted (from watch stream).
// The app is identified by (AppName, AppNamespace) per ADR-0004.
type AppDeletedMsg struct {
	AppName      string
	AppNamespace *string
}

// AppsBatchUpdateMsg is sent when multiple app updates/deletes are batched together
// to reduce render cycles during high-activity periods (e.g., cluster-wide sync).
// Matches ArgoCD web UI's 500ms event batching strategy.
type AppsBatchUpdateMsg struct {
	Updates     []AppUpdatedMsg
	Deletes     []AppDeletedMsg
	Operations  []AppBatchOperation // Ordered stream operations (preserves update/delete ordering)
	Immediate   tea.Msg             // Non-batchable event encountered during batching (auth-error, api-error, etc.)
	Generation  int                 // Watch generation that produced this batch (for safe watch restarts)
	SwitchEpoch int                 // Context switch epoch for stale message gating
}

// AppBatchOperationType identifies the operation kind in an ordered batch.
type AppBatchOperationType string

const (
	AppBatchOperationUpdate AppBatchOperationType = "update"
	AppBatchOperationDelete AppBatchOperationType = "delete"
)

// AppBatchOperation represents one ordered stream operation.
type AppBatchOperation struct {
	Type   AppBatchOperationType
	Update *AppUpdatedMsg
	Delete *AppDeletedMsg
}

// AppDeleteRequestMsg represents a request to delete an application
type AppDeleteRequestMsg struct {
	AppName           string
	AppNamespace      *string
	Cascade           bool
	PropagationPolicy string
}

// AppDeleteSuccessMsg represents a successful application deletion
type AppDeleteSuccessMsg struct {
	AppName     string
	SwitchEpoch int // Context switch epoch for stale message gating
}

// AppDeleteErrorMsg represents an application deletion error
type AppDeleteErrorMsg struct {
	AppName string
	Error   string
}

// ResourceDeleteRequestMsg represents a request to delete resources
type ResourceDeleteRequestMsg struct {
	AppName           string
	AppNamespace      *string
	Targets           []ResourceDeleteTarget
	Cascade           bool
	PropagationPolicy string
	Force             bool
}

// ResourceDeleteSuccessMsg represents successful resource deletion
type ResourceDeleteSuccessMsg struct {
	Count    int
	AppNames []string // Names of apps whose resources were deleted (for refresh)
}

// ResourceDeleteErrorMsg represents a resource deletion error
type ResourceDeleteErrorMsg struct {
	Error string
}

// ResourceSyncSuccessMsg represents successful resource sync
type ResourceSyncSuccessMsg struct {
	Count       int
	AppNames    []string // Names of apps whose resources were synced (for refresh)
	SwitchEpoch int      // Context switch epoch for stale message gating
}

// ResourceSyncErrorMsg represents a resource sync error
type ResourceSyncErrorMsg struct {
	Error string
}

// TerminateCompletedMsg reports the outcome of terminating an operation;
// Error is empty when the termination was accepted.
type TerminateCompletedMsg struct {
	AppName     string
	Error       string
	SwitchEpoch int
}

// SyncPolicyApplied is the auto-sync, prune, and self heal written for an app
type SyncPolicyApplied struct {
	Target   AppActionTarget
	Enabled  bool
	Prune    bool
	SelfHeal bool
}

// SyncPolicyCompletedMsg is sent when the save patched all AppActionTargets
type SyncPolicyCompletedMsg struct {
	Targets     []AppActionTarget
	Applied     []SyncPolicyApplied
	Version     string
	SaveSeq     int
	SwitchEpoch int
}

// SyncPolicyErrorMsg is sent when the save did not patch every target
type SyncPolicyErrorMsg struct {
	Targets     []AppActionTarget
	Applied     []SyncPolicyApplied
	Error       string
	Version     string
	SaveSeq     int
	SwitchEpoch int
}

// ResourceActionsLoadedMsg is sent when available resource actions have loaded
type ResourceActionsLoadedMsg struct {
	Target      ResourceActionTarget
	Actions     []string
	SwitchEpoch int
}

// ResourceActionsErrorMsg is sent when listing resource actions fails
type ResourceActionsErrorMsg struct {
	Target      ResourceActionTarget
	Error       string
	SwitchEpoch int
}

// ResourceActionFilterDecayMsg fires after the type-ahead idle window. The
// handler clears the filter only if Seq still matches the current state, so
// stale ticks scheduled before more recent typing are ignored. Target and
// SwitchEpoch additionally protect against a tick from a previous modal/
// context whose Seq happens to collide with the active modal's FilterSeq.
type ResourceActionFilterDecayMsg struct {
	Target      ResourceActionTarget
	SwitchEpoch int
	Seq         int
}

// ResourceActionExecutedMsg is sent after a resource action runs successfully
type ResourceActionExecutedMsg struct {
	Target      ResourceActionTarget
	Action      string
	AppName     string
	SwitchEpoch int
}

// ResourceActionExecuteErrorMsg is sent when running a resource action fails
type ResourceActionExecuteErrorMsg struct {
	Target      ResourceActionTarget
	Error       string
	SwitchEpoch int
}

// AuthErrorMsg is sent when authentication is required
type AuthErrorMsg struct {
	Error       error
	SwitchEpoch int // Context switch epoch for stale message gating
}

// ApiErrorMsg is sent when there's an API error - DEPRECATED: Use StructuredErrorMsg
type ApiErrorMsg struct {
	Message     string
	StatusCode  int    `json:"statusCode,omitempty"` // HTTP status code if available
	ErrorCode   int    `json:"errorCode,omitempty"`  // API error code if available
	Details     string `json:"details,omitempty"`    // Additional error details
	SwitchEpoch int    // Context switch epoch for stale message gating
}

// StructuredErrorMsg represents a structured error message for the TUI
type StructuredErrorMsg struct {
	Error       *apperrors.ArgonautError `json:"error"`
	Context     map[string]interface{}   `json:"context,omitempty"`
	Retry       bool                     `json:"retry,omitempty"`
	AutoHide    bool                     `json:"autoHide,omitempty"`
	SwitchEpoch int                      // Context switch epoch for stale message gating
}

// ErrorRecoveredMsg indicates that an error has been automatically recovered
type ErrorRecoveredMsg struct {
	OriginalError *apperrors.ArgonautError `json:"originalError"`
	RecoveryInfo  string                   `json:"recoveryInfo"`
}

// RetryOperationMsg triggers a retry of a failed operation
type RetryOperationMsg struct {
	Operation string                 `json:"operation"`
	Context   map[string]interface{} `json:"context"`
	Attempt   int                    `json:"attempt"`
}

// StatusChangeMsg is sent when status changes
type StatusChangeMsg struct {
	Status string
}

// Navigation Event Messages - correspond to navigation service results

// NavigationUpdateMsg is sent when navigation should be updated
type NavigationUpdateMsg struct {
	NewView                         *View
	ScopeClusters                   map[string]bool
	ScopeNamespaces                 map[string]bool
	ScopeProjects                   map[string]bool
	SelectedApps                    map[string]bool
	ShouldResetNavigation           bool
	ShouldClearLowerLevelSelections bool
}

// SelectionUpdateMsg is sent when selections should be updated
type SelectionUpdateMsg struct {
	SelectedApps map[string]bool
}

// Terminal/System Messages

// WindowSizeMsg is sent when the terminal window is resized
type WindowSizeMsg tea.WindowSizeMsg

// KeyMsg wraps Bubbletea's KeyMsg
type KeyMsg tea.KeyMsg

// QuitMsg is sent to quit the application
type QuitMsg struct{}

// SetInitialLoadingMsg controls the initial loading modal display
type SetInitialLoadingMsg struct {
	Loading bool `json:"loading"`
}

// TickMsg is sent on timer ticks
type TickMsg struct{}

// Command Messages - for handling async operations

// LoadAppsCmd represents a command to load applications
type LoadAppsCmd struct {
	Server *Server
}

// SyncAppCmd represents a command to sync an application
type SyncAppCmd struct {
	Server  *Server
	AppName string
	Prune   bool
}

// WatchAppsCmd represents a command to start watching applications
type WatchAppsCmd struct {
	Server *Server
}

// Generic result messages for async operations

// ResultMsg wraps the result of an operation
type ResultMsg struct {
	Success bool
	Error   error
	Data    interface{}
}

// LoadingMsg indicates a loading state change
type LoadingMsg struct {
	IsLoading bool
	Message   string
}

// Sync completion messages

// SyncCompletedMsg indicates a single app sync has completed
type SyncCompletedMsg struct {
	AppName      string
	AppNamespace *string
	Success      bool
	SwitchEpoch  int // Context switch epoch for stale message gating
}

// MultiSyncCompletedMsg indicates multiple app sync has completed
type MultiSyncCompletedMsg struct {
	AppCount    int
	Success     bool
	SwitchEpoch int // Context switch epoch for stale message gating
}

// MultiDeleteCompletedMsg indicates multiple app delete has completed
type MultiDeleteCompletedMsg struct {
	AppCount int
	Success  bool
}

// RefreshCompletedMsg indicates a single app refresh has completed
type RefreshCompletedMsg struct {
	AppName string
	Success bool
	Hard    bool // Indicates if it was a hard refresh
	Error   error
}

// MultiRefreshCompletedMsg indicates multiple app refresh has completed
type MultiRefreshCompletedMsg struct {
	AppCount int
	Success  bool
	Hard     bool
}

// ClearRefreshFlashMsg clears the refresh flash highlight after timeout
type ClearRefreshFlashMsg struct{}

// Rollback Messages - for rollback functionality

// RollbackHistoryLoadedMsg is sent when rollback history is loaded
type RollbackHistoryLoadedMsg struct {
	AppName         string
	AppNamespace    *string
	Rows            []RollbackRow // newest-first
	CurrentRevision string
	AutoSyncEnabled bool
	SwitchEpoch     int
}

// RollbackMetadataLoadedMsg is sent when git metadata is loaded for a
// revision. AppName/Revision/SwitchEpoch identify the session and row the
// fetch was for, so replies landing after a session change are dropped.
type RollbackMetadataLoadedMsg struct {
	RowIndex    int
	Metadata    RevisionMetadata
	AppName     string
	Revision    string
	SwitchEpoch int
}

// RollbackMetadataErrorMsg is sent when metadata loading fails
type RollbackMetadataErrorMsg struct {
	RowIndex    int
	Error       string
	AppName     string
	Revision    string
	SwitchEpoch int
}

// RollbackExecutedMsg is sent when rollback is executed
type RollbackExecutedMsg struct {
	AppName      string
	AppNamespace *string
	Success      bool
	Watch        bool // Whether to start watching after rollback
}

// ResourceTreeLoadedMsg is sent when a resource tree is loaded for an app
type ResourceTreeLoadedMsg struct {
	AppName       string
	AppNamespace  string
	Health        string
	Sync          string
	TreeJSON      []byte
	ResourcesJSON []byte // JSON encoded []api.ResourceStatus for sync status
	SwitchEpoch   int    // Context switch epoch for stale message gating
}

// ResourceTreeStreamMsg represents a streamed resource tree update
type ResourceTreeStreamMsg struct {
	AppName      string
	AppNamespace string
	TreeJSON     []byte
}

// Update Messages - for version checking and updates

// UpdateCheckCompletedMsg is sent when update check is completed
type UpdateCheckCompletedMsg struct {
	UpdateInfo *UpdateInfo
	Error      error
}

// SetUpdateInfoMsg sets the update information in UI state
type SetUpdateInfoMsg struct {
	UpdateInfo *UpdateInfo
}

// UpgradeRequestedMsg is sent when user requests an upgrade
type UpgradeRequestedMsg struct{}

// UpgradeProgressMsg indicates upgrade progress
type UpgradeProgressMsg struct {
	Stage   string // "downloading", "replacing", "restarting"
	Message string
}

// UpgradeCompletedMsg is sent when upgrade is completed
type UpgradeCompletedMsg struct {
	Success bool
	Error   error
}

// ChangelogLoadedMsg is sent when changelog has been fetched
type ChangelogLoadedMsg struct {
	Content string
	Error   error
}

// ContextSwitchResultMsg is the result of performContextSwitch
type ContextSwitchResultMsg struct {
	Server       *Server
	ContextName  string
	ContextNames []string
	Error        error
}

// Events / Sync-status pane messages

// EventsLoadedMsg is sent when events for the events pane have loaded
type EventsLoadedMsg struct {
	Target      EventsTarget
	Items       []ResourceEvent
	SwitchEpoch int
	LoadSeq     int
}

// EventsErrorMsg is sent when loading events for the events pane fails
type EventsErrorMsg struct {
	Target      EventsTarget
	Error       string
	SwitchEpoch int
	LoadSeq     int
}

// PaneFetchDueMsg fires after the pane-retarget debounce window: the fetch
// runs only if LoadSeq still matches the pane, so scrolling quickly through
// rows fetches once for the row the user settles on.
type PaneFetchDueMsg struct {
	SwitchEpoch int
	LoadSeq     int
}

// PaneRefreshDueMsg fires on the pane's auto-refresh interval: the open pane
// refetches in the background as long as LoadSeq still matches.
type PaneRefreshDueMsg struct {
	SwitchEpoch int
	LoadSeq     int
}

// SyncStatusLoadedMsg is sent when the sync-status pane's details have loaded
type SyncStatusLoadedMsg struct {
	Target      SyncStatusTarget
	Details     *SyncStatusDetails
	SwitchEpoch int
	LoadSeq     int
}

// SyncStatusErrorMsg is sent when loading the sync-status pane fails
type SyncStatusErrorMsg struct {
	Target      SyncStatusTarget
	Error       string
	SwitchEpoch int
	LoadSeq     int
}

// AuthValidationResultMsg is the result of validateAuthentication,
// replacing SetModeMsg for auth validation to allow epoch gating
// without globally gating SetModeMsg which is used by many flows.
type AuthValidationResultMsg struct {
	Mode        Mode
	Username    string // the session's user, for "you" in event displays
	SwitchEpoch int
}
