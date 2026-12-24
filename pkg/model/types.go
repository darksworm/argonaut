package model

import (
	"strings"
	"time"
)

const checkKeySeparator = "/"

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
	ModeConfirmPrune          Mode = "confirm-prune"
)

type SyncOpSummary struct {
	Phase                     string    `json:"phase"`
	StartedAt                 time.Time `json:"startedAt"`
	FinishedAt                time.Time `json:"finishedAt"`
	Revision                  string    `json:"revision"`
	InitiatedBy               string    `json:"initiatedBy"`
	Automated                 bool      `json:"automated"`
	AwaitingPruneConfirmation bool      `json:"awaitingPruneConfirmation,omitempty"`
}

type SyncResourceResult struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Message   string `json:"message"`
}

type SyncStatusDetails struct {
	Phase                     string               `json:"phase"`
	Message                   string               `json:"message"`
	StartedAt                 time.Time            `json:"startedAt"`
	FinishedAt                time.Time            `json:"finishedAt"`
	Revision                  string               `json:"revision"`
	InitiatedBy               string               `json:"initiatedBy"`
	Automated                 bool                 `json:"automated"`
	Operation                 string               `json:"operation"`
	OperationNote             string               `json:"operationNote,omitempty"`
	AwaitingPruneConfirmation bool                 `json:"awaitingPruneConfirmation,omitempty"`
	Resources                 []SyncResourceResult `json:"resources"`
}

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

func (a App) CheckKey() string {
	if a.AppNamespace == nil || *a.AppNamespace == "" {
		return a.Name
	}
	return *a.AppNamespace + checkKeySeparator + a.Name
}

func CheckedAppTarget(checkKey string) AppActionTarget {
	appNamespace, name, qualified := strings.Cut(checkKey, checkKeySeparator)
	if !qualified {
		return AppActionTarget{AppName: checkKey}
	}
	return AppActionTarget{AppName: name, AppNamespace: &appNamespace}
}

func (a App) SortKey() SortKey {
	return SortKey{Health: a.Health, Sync: a.Sync, Name: a.Name}
}

type Server struct {
	BaseURL         string `json:"baseUrl"`
	Token           string `json:"token"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	Insecure        bool   `json:"insecure,omitempty"`
	GrpcWebRootPath string `json:"grpcWebRootPath,omitempty"`
}

type TerminalState struct {
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

func NewStringSet() map[string]bool {
	return make(map[string]bool)
}

func StringSetFromSlice(items []string) map[string]bool {
	set := make(map[string]bool)
	for _, item := range items {
		set[item] = true
	}
	return set
}

func AddToStringSet(set map[string]bool, item string) map[string]bool {
	if set == nil {
		set = make(map[string]bool)
	}
	set[item] = true
	return set
}

func RemoveFromStringSet(set map[string]bool, item string) map[string]bool {
	if set != nil {
		delete(set, item)
	}
	return set
}

func HasInStringSet(set map[string]bool, item string) bool {
	return set != nil && set[item]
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

type RollbackSource struct {
	RepoURL        string `json:"repoURL"`
	Path           string `json:"path"`
	TargetRevision string `json:"targetRevision"`
}

type RollbackRow struct {
	ID              int             `json:"id"`
	Revision        string          `json:"revision"`
	DeployedAt      *time.Time      `json:"deployedAt"`
	DeployStartedAt *time.Time      `json:"deployStartedAt"`
	InitiatedBy     string          `json:"initiatedBy"`
	Automated       bool            `json:"automated"`
	Source          *RollbackSource `json:"source"`
	Author          *string         `json:"author"`
	Date            *time.Time      `json:"date"`
	Message         *string         `json:"message"`
	MetaError       *string         `json:"metaError"`
}

type RollbackState struct {
	AppName         string        `json:"appName"`
	AppNamespace    *string       `json:"appNamespace"`
	Rows            []RollbackRow `json:"rows"`
	SelectedIdx     int           `json:"selectedIdx"`
	CurrentRevision string        `json:"currentRevision"`
	Loading         bool          `json:"loading"`
	Error           string        `json:"error"`
	Mode            string        `json:"mode"`
	Prune           bool          `json:"prune"`
	Watch           bool          `json:"watch"`
	AutoSyncEnabled bool          `json:"autoSyncEnabled"`
	LoadSeq         int           `json:"loadSeq"`
	DetailOffset    int           `json:"detailOffset"`
	Notice          string        `json:"notice"`
	ConfirmSelected int           `json:"confirmSelected"`
}

func (r *RollbackState) IsRedeploy() bool {
	return r.SelectedIdx == 0
}

func (r *RollbackState) SelectedRow() *RollbackRow {
	if r.SelectedIdx < 0 || r.SelectedIdx >= len(r.Rows) {
		return nil
	}
	return &r.Rows[r.SelectedIdx]
}

type RevisionMetadata struct {
	Author  string    `json:"author"`
	Date    time.Time `json:"date"`
	Message string    `json:"message"`
	Tags    []string  `json:"tags,omitempty"`
}

type RollbackRequest struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	DryRun       bool    `json:"dryRun,omitempty"`
	Prune        bool    `json:"prune,omitempty"`
	AppNamespace *string `json:"appNamespace,omitempty"`
}

type InstallMethod string

const (
	InstallMethodUnknown InstallMethod = "unknown"
	InstallMethodBrew    InstallMethod = "brew"
	InstallMethodAUR     InstallMethod = "aur"
	InstallMethodDocker  InstallMethod = "docker"
	InstallMethodManual  InstallMethod = "manual"
)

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

type ResourceDeleteTarget struct {
	AppName      string  `json:"appName"`
	AppNamespace *string `json:"appNamespace,omitempty"`
	Group        string  `json:"group"`
	Kind         string  `json:"kind"`
	Namespace    string  `json:"namespace"`
	Name         string  `json:"name"`
	Version      string  `json:"version"`
}

type ResourceSyncTarget struct {
	AppName   string `json:"appName"`
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type ResourceActionTarget struct {
	AppName      string  `json:"appName"`
	AppNamespace *string `json:"appNamespace,omitempty"`
	Group        string  `json:"group"`
	Version      string  `json:"version"`
	Kind         string  `json:"kind"`
	Namespace    string  `json:"namespace"`
	Name         string  `json:"name"`
}

type AppActionTarget struct {
	AppName      string  `json:"appName"`
	AppNamespace *string `json:"appNamespace,omitempty"`
}

type SyncPolicyState struct {
	Targets         []AppActionTarget `json:"targets"`
	Enabled         bool              `json:"enabled"`
	Prune           bool              `json:"prune"`
	SelfHeal        bool              `json:"selfHeal"`
	EnabledMixed    bool              `json:"enabledMixed,omitempty"`
	PruneMixed      bool              `json:"pruneMixed,omitempty"`
	SelfHealMixed   bool              `json:"selfHealMixed,omitempty"`
	SaveSeq         int               `json:"saveSeq,omitempty"`
	ConfirmSelected int               `json:"confirmSelected"`
	Loading         bool              `json:"loading"`
	Error           string            `json:"error"`
}

type TerminateState struct {
	Targets         []AppActionTarget `json:"targets"`
	CheckedCount    int               `json:"checkedCount,omitempty"`
	RequestSeq      int               `json:"requestSeq,omitempty"`
	ConfirmSelected int               `json:"confirmSelected"`
	Loading         bool              `json:"loading"`
	Error           string            `json:"error"`
}

type PruneWait string

const (
	PruneWaitOpen     PruneWait = "open"
	PruneWaitApproved PruneWait = "approved"
	PruneWaitOver     PruneWait = "over"
)

type PrunedResource struct {
	Group                string `json:"group"`
	Kind                 string `json:"kind"`
	Namespace            string `json:"namespace"`
	Name                 string `json:"name"`
	AskedForConfirmation bool   `json:"askedForConfirmation"`
}

func (r PrunedResource) IsNamespace() bool {
	return r.Group == "" && r.Kind == "Namespace"
}

type PruneReview struct {
	Wait            PruneWait        `json:"wait"`
	SyncStartedAt   time.Time        `json:"syncStartedAt"`
	InitiatedBy     string           `json:"initiatedBy"`
	Automated       bool             `json:"automated"`
	Message         string           `json:"message"`
	SyncedRevisions []string         `json:"syncedRevisions,omitempty"`
	Resources       []PrunedResource `json:"resources,omitempty"`
}

type PruneApproval struct {
	Target AppActionTarget `json:"target"`
	Review PruneReview     `json:"review"`
}

type PruneOutcome string

const (
	PruneConfirmed   PruneOutcome = "confirmed"
	PruneSyncChanged PruneOutcome = "sync-changed"
)

type PruneDialogStep string

const (
	PruneDialogLoading    PruneDialogStep = "loading"
	PruneDialogReady      PruneDialogStep = "ready"
	PruneDialogConfirming PruneDialogStep = "confirming"
	PruneDialogStopped    PruneDialogStep = "stopped"
)

type PruneFailure struct {
	Reason string `json:"reason"`
	Advice string `json:"advice,omitempty"`
}

type PruneConfirmState struct {
	Target        AppActionTarget `json:"target"`
	RequestSeq    int             `json:"requestSeq,omitempty"`
	Step          PruneDialogStep `json:"step"`
	Review        PruneReview     `json:"review"`
	DeleteFocused bool            `json:"deleteFocused"`
	Scroll        int             `json:"scroll"`
	Failure       PruneFailure    `json:"failure"`
}

type ResourceActionState struct {
	Target      ResourceActionTarget `json:"target"`
	Actions     []string             `json:"actions"`
	SelectedIdx int                  `json:"selectedIdx"`
	Filter      string               `json:"filter,omitempty"`
	FilterSeq   int                  `json:"-"`
	Loading     bool                 `json:"loading"`
	Executing   bool                 `json:"executing"`
	Error       string               `json:"error"`
}
