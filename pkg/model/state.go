package model

import (
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

type TreeAppInfo struct {
	Name          string  `json:"name"`
	AppNamespace  *string `json:"appNamespace,omitempty"`
	DestNamespace *string `json:"destNamespace,omitempty"`
	Project       *string `json:"project,omitempty"`
}

type NavigationState struct {
	View              View         `json:"view"`
	SelectedIdx       int          `json:"selectedIdx"`
	LastGPressed      int64        `json:"lastGPressed"`
	LastEscPressed    int64        `json:"lastEscPressed"`
	LastZPressed      int64        `json:"lastZPressed"`
	TreeApp           *TreeAppInfo `json:"treeApp,omitempty"`
	SavedSearchQuery  string       `json:"savedSearchQuery,omitempty"`
	SavedActiveFilter string       `json:"savedActiveFilter,omitempty"`
}

type SelectionState struct {
	ScopeClusters        map[string]bool `json:"scopeClusters"`
	ScopeNamespaces      map[string]bool `json:"scopeNamespaces"`
	ScopeProjects        map[string]bool `json:"scopeProjects"`
	ScopeApplicationSets map[string]bool `json:"scopeApplicationSets"`
	SelectedApps         map[string]bool `json:"selectedApps"`
}

func NewSelectionState() *SelectionState {
	return &SelectionState{
		ScopeClusters:        NewStringSet(),
		ScopeNamespaces:      NewStringSet(),
		ScopeProjects:        NewStringSet(),
		ScopeApplicationSets: NewStringSet(),
		SelectedApps:         NewStringSet(),
	}
}

func (s *SelectionState) AddCluster(cluster string) {
	s.ScopeClusters = AddToStringSet(s.ScopeClusters, cluster)
}

func (s *SelectionState) HasCluster(cluster string) bool {
	return HasInStringSet(s.ScopeClusters, cluster)
}

func (s *SelectionState) AddNamespace(namespace string) {
	s.ScopeNamespaces = AddToStringSet(s.ScopeNamespaces, namespace)
}

func (s *SelectionState) HasNamespace(namespace string) bool {
	return HasInStringSet(s.ScopeNamespaces, namespace)
}

func (s *SelectionState) AddProject(project string) {
	s.ScopeProjects = AddToStringSet(s.ScopeProjects, project)
}

func (s *SelectionState) HasProject(project string) bool {
	return HasInStringSet(s.ScopeProjects, project)
}

func (s *SelectionState) AddApplicationSet(appset string) {
	s.ScopeApplicationSets = AddToStringSet(s.ScopeApplicationSets, appset)
}

func (s *SelectionState) HasApplicationSet(appset string) bool {
	return HasInStringSet(s.ScopeApplicationSets, appset)
}

func (s *SelectionState) AddSelectedApp(app string) {
	s.SelectedApps = AddToStringSet(s.SelectedApps, app)
}

func (s *SelectionState) HasSelectedApp(app string) bool {
	return HasInStringSet(s.SelectedApps, app)
}

func (s *SelectionState) ToggleSelectedApp(app string) {
	if s.HasSelectedApp(app) {
		s.SelectedApps = RemoveFromStringSet(s.SelectedApps, app)
	} else {
		s.AddSelectedApp(app)
	}
}

type UIState struct {
	SearchQuery        string          `json:"searchQuery"`
	ActiveFilter       string          `json:"activeFilter"`
	Command            string          `json:"command"`
	IsVersionOutdated  bool            `json:"isVersionOutdated"`
	LatestVersion      *string         `json:"latestVersion,omitempty"`
	UpdateInfo         *UpdateInfo     `json:"updateInfo,omitempty"`
	CommandInputKey    int             `json:"commandInputKey"`
	TreeApp            *TreeAppInfo    `json:"treeApp,omitempty"`
	ThemeSelectedIndex int             `json:"themeSelectedIndex"`
	ThemeScrollOffset  int             `json:"themeScrollOffset"`
	ThemeOriginalName  string          `json:"themeOriginalName,omitempty"`
	CommandInvalid     bool            `json:"commandInvalid"`
	Sort               SortConfig      `json:"sort"`
	ShowWhatsNew       bool            `json:"showWhatsNew"`
	WhatsNewShownAt    *time.Time      `json:"whatsNewShownAt,omitempty"`
	RefreshFlashApps   map[string]bool `json:"-"`
	RefreshFlashTree   bool            `json:"-"`
	SelectionCopied    bool            `json:"-"`
	FooterNotice       string          `json:"-"`
}

type ModalState struct {
	ConfirmTarget                   *string                `json:"confirmTarget,omitempty"`
	ConfirmTargetNamespace          *string                `json:"confirmTargetNamespace,omitempty"`
	ConfirmSyncPrune                bool                   `json:"confirmSyncPrune"`
	ConfirmSyncWatch                bool                   `json:"confirmSyncWatch"`
	ConfirmSyncForce                bool                   `json:"confirmSyncForce"`
	ConfirmSyncDryRun               bool                   `json:"confirmSyncDryRun"`
	ConfirmSyncForcePending         bool                   `json:"confirmSyncForcePending"`
	ConfirmSyncSelected             int                    `json:"confirmSyncSelected"`
	ConfirmSyncLoading              bool                   `json:"confirmSyncLoading"`
	InitialLoading                  bool                   `json:"initialLoading"`
	RollbackAppName                 *string                `json:"rollbackAppName,omitempty"`
	SyncViewApp                     *string                `json:"syncViewApp,omitempty"`
	HelpScrollOffset                int                    `json:"helpScrollOffset"`
	UpgradeSelected                 int                    `json:"upgradeSelected"`
	UpgradeLoading                  bool                   `json:"upgradeLoading"`
	UpgradeError                    *string                `json:"upgradeError,omitempty"`
	DeleteAppName                   *string                `json:"deleteAppName,omitempty"`
	DeleteAppNamespace              *string                `json:"deleteAppNamespace,omitempty"`
	DeleteConfirmationKey           string                 `json:"deleteConfirmationKey"`
	DeleteLoading                   bool                   `json:"deleteLoading"`
	DeleteError                     *string                `json:"deleteError,omitempty"`
	DeleteCascade                   bool                   `json:"deleteCascade"`
	DeletePropagationPolicy         string                 `json:"deletePropagationPolicy"`
	ResourceDeleteAppName           *string                `json:"resourceDeleteAppName,omitempty"`
	ResourceDeleteAppNamespace      *string                `json:"resourceDeleteAppNamespace,omitempty"`
	ResourceDeleteTargets           []ResourceDeleteTarget `json:"resourceDeleteTargets,omitempty"`
	ResourceDeleteConfirmationKey   string                 `json:"resourceDeleteConfirmationKey"`
	ResourceDeleteLoading           bool                   `json:"resourceDeleteLoading"`
	ResourceDeleteError             *string                `json:"resourceDeleteError,omitempty"`
	ResourceDeleteCascade           bool                   `json:"resourceDeleteCascade"`
	ResourceDeletePropagationPolicy string                 `json:"resourceDeletePropagationPolicy"`
	ResourceDeleteForce             bool                   `json:"resourceDeleteForce"`
	ResourceSyncAppName             *string                `json:"resourceSyncAppName,omitempty"`
	ResourceSyncTargets             []ResourceSyncTarget   `json:"resourceSyncTargets,omitempty"`
	ResourceSyncConfirmSelected     int                    `json:"resourceSyncConfirmSelected"`
	ResourceSyncLoading             bool                   `json:"resourceSyncLoading"`
	ResourceSyncError               *string                `json:"resourceSyncError,omitempty"`
	ResourceSyncPrune               bool                   `json:"resourceSyncPrune"`
	ResourceSyncForce               bool                   `json:"resourceSyncForce"`
	ResourceAction                  *ResourceActionState   `json:"resourceAction,omitempty"`
	Terminate                       *TerminateState        `json:"terminate,omitempty"`
	SyncPolicy                      *SyncPolicyState       `json:"syncPolicy,omitempty"`
	PruneConfirm                    *PruneConfirmState     `json:"pruneConfirm,omitempty"`
	ChangelogLoading                bool                   `json:"changelogLoading"`
	K9sError                        *string                `json:"k9sError,omitempty"`
	DefaultViewWarning              *string                `json:"defaultViewWarning,omitempty"`
	ConfigLoadWarning               *string                `json:"configLoadWarning,omitempty"`
}

type AppState struct {
	Mode            Mode              `json:"mode"`
	Terminal        TerminalState     `json:"terminal"`
	Navigation      NavigationState   `json:"navigation"`
	Selections      SelectionState    `json:"selections"`
	UI              UIState           `json:"ui"`
	Modals          ModalState        `json:"modals"`
	Server          *Server           `json:"server,omitempty"`
	Apps            []App             `json:"apps"`
	Index           *AppIndex         `json:"-"`
	APIVersion      string            `json:"apiVersion"`
	ContextNames    []string          `json:"contextNames,omitempty"`
	Diff            *DiffState        `json:"diff,omitempty"`
	Rollback        *RollbackState    `json:"rollback,omitempty"`
	Events          *EventsState      `json:"events,omitempty"`
	SavedNavigation []NavigationState `json:"savedNavigation,omitempty"`
	SavedSelections *SelectionState   `json:"savedSelections,omitempty"`
	CurrentError    *ApiError         `json:"currentError,omitempty"`
	ErrorState      *ErrorState       `json:"errorState,omitempty"`
}

type ApiError struct {
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode,omitempty"`
	ErrorCode  int    `json:"errorCode,omitempty"`
	Details    string `json:"details,omitempty"`
	Timestamp  int64  `json:"timestamp"`
}

type ErrorState struct {
	Current          *apperrors.ArgonautError  `json:"current"`
	History          []apperrors.ArgonautError `json:"history"`
	RetryCount       int                       `json:"retryCount"`
	LastRetryAt      *time.Time                `json:"lastRetryAt,omitempty"`
	AutoHideAt       *time.Time                `json:"autoHideAt,omitempty"`
	RecoveryAttempts int                       `json:"recoveryAttempts"`
}

type DiffState struct {
	Title       string   `json:"title"`
	Content     []string `json:"content"`
	Filtered    []int    `json:"filtered"`
	Offset      int      `json:"offset"`
	SearchQuery string   `json:"searchQuery"`
	Loading     bool     `json:"loading"`
}

func (s *AppState) SaveNavigationState() {
	s.SavedNavigation = append(s.SavedNavigation, NavigationState{
		View:              s.Navigation.View,
		SelectedIdx:       s.Navigation.SelectedIdx,
		LastGPressed:      s.Navigation.LastGPressed,
		LastEscPressed:    s.Navigation.LastEscPressed,
		LastZPressed:      s.Navigation.LastZPressed,
		TreeApp:           s.UI.TreeApp,
		SavedSearchQuery:  s.UI.SearchQuery,
		SavedActiveFilter: s.UI.ActiveFilter,
	})
	s.SavedSelections = &SelectionState{
		ScopeClusters:        copyStringSet(s.Selections.ScopeClusters),
		ScopeNamespaces:      copyStringSet(s.Selections.ScopeNamespaces),
		ScopeProjects:        copyStringSet(s.Selections.ScopeProjects),
		ScopeApplicationSets: copyStringSet(s.Selections.ScopeApplicationSets),
		SelectedApps:         copyStringSet(s.Selections.SelectedApps),
	}
}

func (s *AppState) RestoreNavigationState() {
	if len(s.SavedNavigation) > 0 {
		top := s.SavedNavigation[len(s.SavedNavigation)-1]
		s.Navigation.View = top.View
		s.Navigation.SelectedIdx = top.SelectedIdx
		s.Navigation.LastGPressed = top.LastGPressed
		s.Navigation.LastEscPressed = top.LastEscPressed
		s.Navigation.LastZPressed = top.LastZPressed
		s.SavedNavigation = s.SavedNavigation[:len(s.SavedNavigation)-1]
	}
}

func (s *AppState) ClearSelectionsAfterDetailView() {
	s.Selections.SelectedApps = NewStringSet()
	s.SavedSelections = nil
}

func copyStringSet(original map[string]bool) map[string]bool {
	c := make(map[string]bool)
	for k, v := range original {
		c[k] = v
	}
	return c
}

func NewAppState() *AppState {
	return &AppState{
		Mode: ModeNormal,
		Terminal: TerminalState{
			Rows: 24,
			Cols: 80,
		},
		Navigation: NavigationState{
			View:           ViewApps,
			SelectedIdx:    0,
			LastGPressed:   0,
			LastEscPressed: 0,
			LastZPressed:   0,
		},
		Selections:      *NewSelectionState(),
		UI:              newUIState(),
		Modals:          newModalState(),
		Server:          nil,
		Apps:            []App{},
		APIVersion:      "",
		SavedNavigation: nil,
		SavedSelections: nil,
	}
}

func newUIState() UIState {
	return UIState{
		SearchQuery:       "",
		ActiveFilter:      "",
		Command:           "",
		IsVersionOutdated: false,
		LatestVersion:     nil,
		CommandInputKey:   0,
		Sort:              DefaultSortConfig(),
	}
}

func newModalState() ModalState {
	return ModalState{
		ConfirmTarget:       nil,
		ConfirmSyncPrune:    false,
		ConfirmSyncWatch:    true,
		ConfirmSyncSelected: 0,
		ConfirmSyncLoading:  false,
		InitialLoading:      false,
		RollbackAppName:     nil,
		SyncViewApp:         nil,
	}
}
