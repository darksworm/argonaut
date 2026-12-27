package model

import (
	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

type SetViewMsg struct {
	View View
}

type SetSelectedIdxMsg struct {
	SelectedIdx int
}

type ResetNavigationMsg struct {
	View *View
}

type UpdateLastGPressedMsg struct {
	Timestamp int64
}

type UpdateLastEscPressedMsg struct {
	Timestamp int64
}

type SetScopeClustersMsg struct {
	Clusters map[string]bool
}

type SetScopeNamespacesMsg struct {
	Namespaces map[string]bool
}

type SetScopeProjectsMsg struct {
	Projects map[string]bool
}

type SetSelectedAppsMsg struct {
	Apps map[string]bool
}

type ClearAllSelectionsMsg struct{}

type ClearLowerLevelSelectionsMsg struct {
	View View
}

type SetSearchQueryMsg struct {
	Query string
}

type SetActiveFilterMsg struct {
	Filter string
}

type SetCommandMsg struct {
	Command string
}

type BumpCommandInputKeyMsg struct{}

type SetVersionOutdatedMsg struct {
	IsOutdated bool
}

type SetLatestVersionMsg struct {
	Version *string
}

type ClearFiltersMsg struct{}

type SetConfirmTargetMsg struct {
	Target *string
}

type SetConfirmSyncPruneMsg struct {
	SyncPrune bool
}

type SetConfirmSyncWatchMsg struct {
	SyncWatch bool
}

type SetRollbackAppNameMsg struct {
	AppName *string
}

type SetSyncViewAppMsg struct {
	AppName *string
}

type ClearModalsMsg struct{}

type SetAppsMsg struct {
	Apps []App
}

type SetServerMsg struct {
	Server *Server
}

type SetModeMsg struct {
	Mode Mode
}

type SetTerminalSizeMsg struct {
	Rows int
	Cols int
}

type SetAPIVersionMsg struct {
	Version     string
	Server      *Server
	SwitchEpoch int
}

type AppsLoadedMsg struct {
	Apps            []App
	ResourceVersion string
	SwitchEpoch     int
}

type AppUpdatedMsg struct {
	App           App
	ResourcesJSON []byte
}

type AppDeletedMsg struct {
	AppName      string
	AppNamespace *string
}

type AppsBatchUpdateMsg struct {
	Updates     []AppUpdatedMsg
	Deletes     []AppDeletedMsg
	Operations  []AppBatchOperation
	Immediate   tea.Msg
	Generation  int
	SwitchEpoch int
}

type AppBatchOperationType string

const (
	AppBatchOperationUpdate AppBatchOperationType = "update"
	AppBatchOperationDelete AppBatchOperationType = "delete"
)

type AppBatchOperation struct {
	Type   AppBatchOperationType
	Update *AppUpdatedMsg
	Delete *AppDeletedMsg
}

type AppDeleteRequestMsg struct {
	AppName           string
	AppNamespace      *string
	Cascade           bool
	PropagationPolicy string
}

type AppDeleteSuccessMsg struct {
	AppName      string
	AppNamespace *string
	SwitchEpoch  int
}

type AppDeleteErrorMsg struct {
	AppName string
	Error   string
}

type ResourceDeleteRequestMsg struct {
	AppName           string
	AppNamespace      *string
	Targets           []ResourceDeleteTarget
	Cascade           bool
	PropagationPolicy string
	Force             bool
}

type ResourceDeleteSuccessMsg struct {
	Count    int
	AppNames []string
}

type ResourceDeleteErrorMsg struct {
	Error string
}

type ResourceSyncSuccessMsg struct {
	Count       int
	AppNames    []string
	SwitchEpoch int
}

type ResourceSyncErrorMsg struct {
	Error string
}

type TerminateFailure struct {
	Target AppActionTarget
	Reason string
}

type TerminateCompletedMsg struct {
	Targets         []AppActionTarget
	AlreadyFinished int
	Failed          []TerminateFailure
	FromChecks      bool
	RequestSeq      int
	SwitchEpoch     int
}

type PruneReviewedMsg struct {
	Target      AppActionTarget
	Review      PruneReview
	Failure     PruneFailure
	RequestSeq  int
	SwitchEpoch int
}

type PruneConfirmCompletedMsg struct {
	Target      AppActionTarget
	Outcome     PruneOutcome
	Failure     PruneFailure
	RequestSeq  int
	SwitchEpoch int
}

type SyncPolicyApplied struct {
	Target   AppActionTarget
	Enabled  bool
	Prune    bool
	SelfHeal bool
}

type SyncPolicyCompletedMsg struct {
	Targets     []AppActionTarget
	Applied     []SyncPolicyApplied
	Version     string
	SaveSeq     int
	SwitchEpoch int
}

type SyncPolicyErrorMsg struct {
	Targets     []AppActionTarget
	Applied     []SyncPolicyApplied
	Error       string
	Version     string
	SaveSeq     int
	SwitchEpoch int
}

type ResourceActionsLoadedMsg struct {
	Target      ResourceActionTarget
	Actions     []string
	SwitchEpoch int
}

type ResourceActionsErrorMsg struct {
	Target      ResourceActionTarget
	Error       string
	SwitchEpoch int
}

type ResourceActionFilterDecayMsg struct {
	Target      ResourceActionTarget
	SwitchEpoch int
	Seq         int
}

type ResourceActionExecutedMsg struct {
	Target      ResourceActionTarget
	Action      string
	AppName     string
	SwitchEpoch int
}

type ResourceActionExecuteErrorMsg struct {
	Target      ResourceActionTarget
	Error       string
	SwitchEpoch int
}

type AuthErrorMsg struct {
	Error         error
	SwitchEpoch   int
	AskedRollback *RollbackState
	SentRollback  *RollbackState

	EffectOnAutoSync string
}

type ApiErrorMsg struct {
	Message     string
	StatusCode  int    `json:"statusCode,omitempty"`
	ErrorCode   int    `json:"errorCode,omitempty"`
	Details     string `json:"details,omitempty"`
	SwitchEpoch int

	RollbackHistoryOf *RollbackState
	SentRollback      *RollbackState
	EffectOnAutoSync  string
}

type StructuredErrorMsg struct {
	Error       *apperrors.ArgonautError `json:"error"`
	Context     map[string]interface{}   `json:"context,omitempty"`
	Retry       bool                     `json:"retry,omitempty"`
	AutoHide    bool                     `json:"autoHide,omitempty"`
	SwitchEpoch int
}

type ErrorRecoveredMsg struct {
	OriginalError *apperrors.ArgonautError `json:"originalError"`
	RecoveryInfo  string                   `json:"recoveryInfo"`
}

type RetryOperationMsg struct {
	Operation string                 `json:"operation"`
	Context   map[string]interface{} `json:"context"`
	Attempt   int                    `json:"attempt"`
}

type StatusChangeMsg struct {
	Status string
}

type NavigationUpdateMsg struct {
	NewView                         *View
	ScopeClusters                   map[string]bool
	ScopeNamespaces                 map[string]bool
	ScopeProjects                   map[string]bool
	SelectedApps                    map[string]bool
	ShouldResetNavigation           bool
	ShouldClearLowerLevelSelections bool
}

type SelectionUpdateMsg struct {
	SelectedApps map[string]bool
}

type WindowSizeMsg tea.WindowSizeMsg

type KeyMsg tea.KeyMsg

type QuitMsg struct{}

type SetInitialLoadingMsg struct {
	Loading bool `json:"loading"`
}

type TickMsg struct{}

type LoadAppsCmd struct {
	Server *Server
}

type SyncAppCmd struct {
	Server  *Server
	AppName string
	Prune   bool
}

type WatchAppsCmd struct {
	Server *Server
}

type ResultMsg struct {
	Success bool
	Error   error
	Data    interface{}
}

type LoadingMsg struct {
	IsLoading bool
	Message   string
}

type SyncCompletedMsg struct {
	AppName      string
	AppNamespace *string
	Success      bool
	SwitchEpoch  int
}

type MultiSyncCompletedMsg struct {
	AppCount         int
	StartedCheckKeys map[string]bool
	BusyApps         []AppActionTarget
	Success          bool
	SwitchEpoch      int
}

type MultiDeleteCompletedMsg struct {
	AppCount int
	Success  bool
}

type RefreshCompletedMsg struct {
	AppName      string
	AppNamespace *string
	Success      bool
	Hard         bool
	Error        error
}

type MultiRefreshCompletedMsg struct {
	AppCount int
	Success  bool
	Hard     bool
}

type ClearRefreshFlashMsg struct{}

type RollbackHistoryLoadedMsg struct {
	AppName         string
	AppNamespace    *string
	Rows            []RollbackRow
	CurrentRevision string
	AutoSyncEnabled bool
	SwitchEpoch     int
	AskedRollback   *RollbackState
}

type RollbackMetadataLoadedMsg struct {
	RowIndex    int
	Metadata    RevisionMetadata
	AppName     string
	Revision    string
	SwitchEpoch int
}

type RollbackMetadataErrorMsg struct {
	RowIndex    int
	Error       string
	AppName     string
	Revision    string
	SwitchEpoch int
}

type RollbackExecutedMsg struct {
	AppName      string
	AppNamespace *string
	Success      bool
	Watch        bool
	SentRollback *RollbackState
}

type ResourceTreeLoadedMsg struct {
	AppName       string
	AppNamespace  string
	Health        string
	Sync          string
	TreeJSON      []byte
	ResourcesJSON []byte
	SwitchEpoch   int
}

type ResourceTreeStreamMsg struct {
	AppName      string
	AppNamespace string
	TreeJSON     []byte
}

type UpdateCheckCompletedMsg struct {
	UpdateInfo *UpdateInfo
	Error      error
}

type SetUpdateInfoMsg struct {
	UpdateInfo *UpdateInfo
}

type UpgradeRequestedMsg struct{}

type UpgradeProgressMsg struct {
	Stage   string
	Message string
}

type UpgradeCompletedMsg struct {
	Success bool
	Error   error
}

type ChangelogLoadedMsg struct {
	Content string
	Error   error
}

type ContextSwitchResultMsg struct {
	Server       *Server
	ContextName  string
	ContextNames []string
	Error        error
}

type EventsLoadedMsg struct {
	Target      EventsTarget
	Items       []ResourceEvent
	SwitchEpoch int
	LoadSeq     int
}

type EventsErrorMsg struct {
	Target      EventsTarget
	Error       string
	SwitchEpoch int
	LoadSeq     int
}

type PaneFetchDueMsg struct {
	SwitchEpoch int
	LoadSeq     int
}

type PaneRefreshDueMsg struct {
	SwitchEpoch int
	LoadSeq     int
}

type SyncStatusLoadedMsg struct {
	Target      SyncStatusTarget
	Details     *SyncStatusDetails
	SwitchEpoch int
	LoadSeq     int
}

type SyncStatusErrorMsg struct {
	Target      SyncStatusTarget
	Error       string
	SwitchEpoch int
	LoadSeq     int
}

type AuthValidationResultMsg struct {
	Mode        Mode
	Rejected    bool
	Username    string
	SwitchEpoch int
}
