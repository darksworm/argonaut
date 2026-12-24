package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
	"github.com/darksworm/argonaut/pkg/tui/selection"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

var u6Now = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

type u6UnhandledMsg struct{ tag string }

type u6DispatchRow struct {
	caseType string
	setup    func(m *Model)
	msg      func(m *Model) tea.Msg
	cleanup  func(t *testing.T, m *Model)
}

func u6Model(t *testing.T) (*Model, string) {
	t.Helper()
	srv, _ := charAPI(t)
	m := u2Model()
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	m.now = func() time.Time { return u6Now }
	t.Cleanup(func() { m.cleanupTreeWatchers() })
	return m, srv.URL
}

func u6ViewPtr(v model.View) *model.View { return &v }

func u6DispatchRows() []u6DispatchRow {
	return []u6DispatchRow{
		{
			caseType: "tea.WindowSizeMsg",
			msg:      func(m *Model) tea.Msg { return tea.WindowSizeMsg{Width: 120, Height: 40} },
		},
		{
			caseType: "tea.KeyMsg",
			msg:      func(m *Model) tea.Msg { return charKey("j") },
		},
		{
			caseType: "tea.PasteMsg",
			setup:    func(m *Model) { m.state.Mode = model.ModeSearch },
			msg:      func(m *Model) tea.Msg { return tea.PasteMsg{Content: "web"} },
		},
		{
			caseType: "tea.MouseClickMsg",
			msg:      func(m *Model) tea.Msg { return tea.MouseClickMsg{X: 5, Y: 3, Button: tea.MouseLeft} },
		},
		{
			caseType: "tea.MouseMotionMsg",
			setup:    func(m *Model) { m.selection.SetStart(selection.Position{Row: 1, Col: 1}) },
			msg:      func(m *Model) tea.Msg { return tea.MouseMotionMsg{X: 8, Y: 2, Button: tea.MouseLeft} },
		},
		{
			caseType: "tea.MouseReleaseMsg",
			setup:    func(m *Model) { m.selection.SetStart(selection.Position{Row: 1, Col: 1}) },
			msg:      func(m *Model) tea.Msg { return tea.MouseReleaseMsg{X: 8, Y: 2, Button: tea.MouseLeft} },
		},
		{
			caseType: "clearCopiedStatusMsg",
			setup:    func(m *Model) { m.state.UI.SelectionCopied = true },
			msg:      func(m *Model) tea.Msg { return clearCopiedStatusMsg{} },
		},
		{
			caseType: "clearFooterNoticeMsg",
			setup:    func(m *Model) { m.state.UI.FooterNotice = "notice" },
			msg:      func(m *Model) tea.Msg { return clearFooterNoticeMsg{notice: "notice"} },
		},
		{
			caseType: "clipboard.CopyMsg",
			msg:      func(m *Model) tea.Msg { return clipboard.CopyMsg{Success: true, Text: "web"} },
		},
		{
			caseType: "model.ResourceTreeStreamMsg",
			setup:    func(m *Model) { m.treeLoading = true },
			msg:      func(m *Model) tea.Msg { return model.ResourceTreeStreamMsg{AppName: "web"} },
		},
		{
			caseType: "treeWatchStartedMsg",
			msg:      func(m *Model) tea.Msg { return treeWatchStartedMsg{cleanup: func() {}} },
		},
		{
			caseType: "spinner.TickMsg",
			msg:      func(m *Model) tea.Msg { return spinner.TickMsg{} },
		},
		{
			caseType: "model.SetViewMsg",
			msg:      func(m *Model) tea.Msg { return model.SetViewMsg{View: model.ViewClusters} },
		},
		{
			caseType: "model.SetSelectedIdxMsg",
			msg:      func(m *Model) tea.Msg { return model.SetSelectedIdxMsg{SelectedIdx: 2} },
		},
		{
			caseType: "model.ResetNavigationMsg",
			setup:    func(m *Model) { m.state.Navigation.SelectedIdx = 2 },
			msg:      func(m *Model) tea.Msg { return model.ResetNavigationMsg{} },
		},
		{
			caseType: "model.SetSelectedAppsMsg",
			msg: func(m *Model) tea.Msg {
				return model.SetSelectedAppsMsg{Apps: charCheckSet("web")}
			},
		},
		{
			caseType: "model.ClearAllSelectionsMsg",
			setup:    func(m *Model) { m.state.Selections.SelectedApps[charCheckKey("web")] = true },
			msg:      func(m *Model) tea.Msg { return model.ClearAllSelectionsMsg{} },
		},
		{
			caseType: "model.SetSearchQueryMsg",
			msg:      func(m *Model) tea.Msg { return model.SetSearchQueryMsg{Query: "api"} },
		},
		{
			caseType: "model.SetActiveFilterMsg",
			msg:      func(m *Model) tea.Msg { return model.SetActiveFilterMsg{Filter: "shop"} },
		},
		{
			caseType: "model.SetCommandMsg",
			msg:      func(m *Model) tea.Msg { return model.SetCommandMsg{Command: "sync"} },
		},
		{
			caseType: "model.ClearFiltersMsg",
			setup: func(m *Model) {
				m.state.UI.SearchQuery = "x"
				m.state.UI.ActiveFilter = "y"
			},
			msg: func(m *Model) tea.Msg { return model.ClearFiltersMsg{} },
		},
		{
			caseType: "model.SetAPIVersionMsg",
			msg: func(m *Model) tea.Msg {
				return model.SetAPIVersionMsg{Version: "v2.13.0", SwitchEpoch: 2, Server: m.state.Server}
			},
		},
		{
			caseType: "model.SetModeMsg",
			msg:      func(m *Model) tea.Msg { return model.SetModeMsg{Mode: model.ModeHelp} },
		},
		{
			caseType: "model.SetAppsMsg",
			msg:      func(m *Model) tea.Msg { return model.SetAppsMsg{Apps: []model.App{{Name: "one"}}} },
		},
		{
			caseType: "model.SetServerMsg",
			msg: func(m *Model) tea.Msg {
				return model.SetServerMsg{Server: &model.Server{BaseURL: "http://127.0.0.1:2"}}
			},
		},
		{
			caseType: "watchStartedMsg",
			msg: func(m *Model) tea.Msg {
				return watchStartedMsg{
					eventChan:        make(chan services.ArgoApiEvent),
					generation:       5,
					scopeProjects:    []string{"shop"},
					startSequenceNum: 3,
				}
			},
			cleanup: func(t *testing.T, m *Model) { u2StopOnCleanup(t, m) },
		},
		{
			caseType: "watchEndedMsg",
			msg:      func(m *Model) tea.Msg { return watchEndedMsg{switchEpoch: 2, startSequenceNum: 3} },
		},
		{
			caseType: "watchReconnectMsg",
			msg:      func(m *Model) tea.Msg { return watchReconnectMsg{switchEpoch: 2, startSequenceNum: 3} },
		},
		{
			caseType: "model.AppsLoadedMsg",
			msg: func(m *Model) tea.Msg {
				return model.AppsLoadedMsg{Apps: []model.App{{Name: "loaded"}}, ResourceVersion: "42", SwitchEpoch: 2}
			},
		},
		{
			caseType: "runningSyncReadMsg",
			msg: func(m *Model) tea.Msg {
				syncOp := &model.SyncOpSummary{Phase: "Running", AwaitingPruneConfirmation: true}
				return runningSyncReadMsg{listed: m.state.Apps[0], syncOp: syncOp, switchEpoch: 2}
			},
		},
		{
			caseType: "model.AppsBatchUpdateMsg",
			msg: func(m *Model) tea.Msg {
				return model.AppsBatchUpdateMsg{
					Updates:     []model.AppUpdatedMsg{{App: model.App{Name: "batch"}}},
					SwitchEpoch: 2,
					Generation:  4,
				}
			},
		},
		{
			caseType: "model.StatusChangeMsg",
			setup:    func(m *Model) { m.state.Diff = &model.DiffState{Loading: true} },
			msg:      func(m *Model) tea.Msg { return model.StatusChangeMsg{Status: "No diffs"} },
		},
		{
			caseType: "model.ResourceTreeLoadedMsg",
			setup:    func(m *Model) { m.treeLoading = true },
			msg:      func(m *Model) tea.Msg { return model.ResourceTreeLoadedMsg{AppName: "web", SwitchEpoch: 2} },
		},
		{
			caseType: "model.StructuredErrorMsg",
			msg: func(m *Model) tea.Msg {
				return model.StructuredErrorMsg{Error: apperrors.New(apperrors.ErrorAPI, "E1", "boom"), SwitchEpoch: 2}
			},
		},
		{
			caseType: "model.ApiErrorMsg",
			msg:      func(m *Model) tea.Msg { return model.ApiErrorMsg{Message: "boom", StatusCode: 500, SwitchEpoch: 2} },
		},
		{
			caseType: "pauseRenderingMsg",
			msg:      func(m *Model) tea.Msg { return pauseRenderingMsg{} },
		},
		{
			caseType: "resumeRenderingMsg",
			setup:    func(m *Model) { m.inPager = true },
			msg:      func(m *Model) tea.Msg { return resumeRenderingMsg{} },
		},
		{
			caseType: "pagerDoneMsg",
			setup: func(m *Model) {
				m.inPager = true
				m.state.Mode = model.ModeDiff
			},
			msg: func(m *Model) tea.Msg { return pagerDoneMsg{} },
		},
		{
			caseType: "deltaHintExpiredMsg",
			msg:      func(m *Model) tea.Msg { return deltaHintExpiredMsg{} },
		},
		{
			caseType: "k9sDoneMsg",
			setup:    func(m *Model) { m.inPager = true },
			msg:      func(m *Model) tea.Msg { return k9sDoneMsg{} },
		},
		{
			caseType: "model.AuthErrorMsg",
			msg:      func(m *Model) tea.Msg { return model.AuthErrorMsg{Error: errors.New("unauth"), SwitchEpoch: 2} },
		},
		{
			caseType: "model.NavigationUpdateMsg",
			msg:      func(m *Model) tea.Msg { return model.NavigationUpdateMsg{NewView: u6ViewPtr(model.ViewProjects)} },
		},
		{
			caseType: "watchScopeDebounceMsg",
			msg:      func(m *Model) tea.Msg { return watchScopeDebounceMsg{version: 0} },
		},
		{
			caseType: "model.SyncCompletedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeConfirmSync
				m.state.Modals.ConfirmSyncLoading = true
			},
			msg: func(m *Model) tea.Msg { return model.SyncCompletedMsg{AppName: "web", Success: true, SwitchEpoch: 2} },
		},
		{
			caseType: "model.AppDeleteRequestMsg",
			msg:      func(m *Model) tea.Msg { return model.AppDeleteRequestMsg{AppName: "web"} },
		},
		{
			caseType: "model.AppDeleteSuccessMsg",
			msg: func(m *Model) tea.Msg {
				return model.AppDeleteSuccessMsg{AppName: "api", AppNamespace: charStr("argocd"), SwitchEpoch: 2}
			},
		},
		{
			caseType: "model.AppDeleteErrorMsg",
			msg:      func(m *Model) tea.Msg { return model.AppDeleteErrorMsg{AppName: "api", Error: "denied"} },
		},
		{
			caseType: "model.ResourceDeleteSuccessMsg",
			setup:    func(m *Model) { m.state.Modals.ResourceDeleteLoading = true },
			msg:      func(m *Model) tea.Msg { return model.ResourceDeleteSuccessMsg{Count: 1} },
		},
		{
			caseType: "model.ResourceDeleteErrorMsg",
			msg:      func(m *Model) tea.Msg { return model.ResourceDeleteErrorMsg{Error: "denied"} },
		},
		{
			caseType: "model.ResourceSyncSuccessMsg",
			setup:    func(m *Model) { m.state.Modals.ResourceSyncLoading = true },
			msg:      func(m *Model) tea.Msg { return model.ResourceSyncSuccessMsg{Count: 1, SwitchEpoch: 2} },
		},
		{
			caseType: "model.SyncPolicyCompletedMsg",
			msg: func(m *Model) tea.Msg {
				return model.SyncPolicyCompletedMsg{
					Version:     "v2.14.0",
					Targets:     []model.AppActionTarget{{AppName: "web"}},
					SwitchEpoch: 2,
				}
			},
		},
		{
			caseType: "model.SyncPolicyErrorMsg",
			msg:      func(m *Model) tea.Msg { return model.SyncPolicyErrorMsg{Error: "failed", SwitchEpoch: 2} },
		},
		{
			caseType: "model.PruneReviewedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeConfirmPrune
				m.state.Modals.PruneConfirm = &model.PruneConfirmState{Target: model.AppActionTarget{AppName: "web"}, Step: model.PruneDialogLoading}
			},
			msg: func(m *Model) tea.Msg {
				return model.PruneReviewedMsg{Target: model.AppActionTarget{AppName: "web"}, SwitchEpoch: 2, Review: model.PruneReview{Wait: model.PruneWaitOpen}}
			},
		},
		{
			caseType: "model.PruneConfirmCompletedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeConfirmPrune
				m.state.Modals.PruneConfirm = &model.PruneConfirmState{Target: model.AppActionTarget{AppName: "web"}, Step: model.PruneDialogConfirming}
			},
			msg: func(m *Model) tea.Msg {
				return model.PruneConfirmCompletedMsg{Target: model.AppActionTarget{AppName: "web"}, SwitchEpoch: 2, Failure: model.PruneFailure{Reason: "fail"}}
			},
		},
		{
			caseType: "model.TerminateCompletedMsg",
			setup: func(m *Model) {
				m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "web"}}, Loading: true}
			},
			msg: func(m *Model) tea.Msg {
				target := model.AppActionTarget{AppName: "web"}
				return model.TerminateCompletedMsg{Targets: []model.AppActionTarget{target}, SwitchEpoch: 2,
					Failed: []model.TerminateFailure{{Target: target, Reason: "fail"}}}
			},
		},
		{
			caseType: "model.ResourceSyncErrorMsg",
			msg:      func(m *Model) tea.Msg { return model.ResourceSyncErrorMsg{Error: "denied"} },
		},
		{
			caseType: "model.PaneFetchDueMsg",
			setup: func(m *Model) {
				m.state.Events = &model.EventsState{
					Target:  model.EventsTarget{AppName: "web", AppNamespace: "team-b"},
					LoadSeq: 1,
					Loading: true,
				}
			},
			msg: func(m *Model) tea.Msg { return model.PaneFetchDueMsg{LoadSeq: 1, SwitchEpoch: 2} },
		},
		{
			caseType: "paneAgeTickMsg",
			setup:    func(m *Model) { m.state.Events = &model.EventsState{LoadSeq: 1} },
			msg:      func(m *Model) tea.Msg { return paneAgeTickMsg{loadSeq: 1, switchEpoch: 2} },
		},
		{
			caseType: "paneWatchRefreshDueMsg",
			setup:    func(m *Model) { m.paneWatchRefreshArmedSeq = 1 },
			msg:      func(m *Model) tea.Msg { return paneWatchRefreshDueMsg{loadSeq: 1, switchEpoch: 2} },
		},
		{
			caseType: "model.PaneRefreshDueMsg",
			setup:    func(m *Model) { m.state.Events = &model.EventsState{LoadSeq: 1} },
			msg:      func(m *Model) tea.Msg { return model.PaneRefreshDueMsg{LoadSeq: 1, SwitchEpoch: 2} },
		},
		{
			caseType: "model.EventsLoadedMsg",
			setup:    func(m *Model) { m.state.Events = &model.EventsState{LoadSeq: 1, Loading: true} },
			msg:      func(m *Model) tea.Msg { return model.EventsLoadedMsg{LoadSeq: 1, SwitchEpoch: 2} },
		},
		{
			caseType: "model.EventsErrorMsg",
			setup:    func(m *Model) { m.state.Events = &model.EventsState{LoadSeq: 1, Loading: true} },
			msg:      func(m *Model) tea.Msg { return model.EventsErrorMsg{LoadSeq: 1, Error: "err", SwitchEpoch: 2} },
		},
		{
			caseType: "model.SyncStatusLoadedMsg",
			setup:    func(m *Model) { m.state.Events = &model.EventsState{LoadSeq: 1, DetailsLoading: true} },
			msg:      func(m *Model) tea.Msg { return model.SyncStatusLoadedMsg{LoadSeq: 1, SwitchEpoch: 2} },
		},
		{
			caseType: "model.SyncStatusErrorMsg",
			setup:    func(m *Model) { m.state.Events = &model.EventsState{LoadSeq: 1, DetailsLoading: true} },
			msg:      func(m *Model) tea.Msg { return model.SyncStatusErrorMsg{LoadSeq: 1, Error: "err", SwitchEpoch: 2} },
		},
		{
			caseType: "model.ResourceActionsLoadedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeResourceAction
				m.state.Modals.ResourceAction = &model.ResourceActionState{Loading: true}
			},
			msg: func(m *Model) tea.Msg {
				return model.ResourceActionsLoadedMsg{Actions: []string{"restart"}, SwitchEpoch: 2}
			},
		},
		{
			caseType: "model.ResourceActionFilterDecayMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeResourceAction
				m.state.Modals.ResourceAction = &model.ResourceActionState{Filter: "re", FilterSeq: 1}
			},
			msg: func(m *Model) tea.Msg { return model.ResourceActionFilterDecayMsg{Seq: 1, SwitchEpoch: 2} },
		},
		{
			caseType: "model.ResourceActionsErrorMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeResourceAction
				m.state.Modals.ResourceAction = &model.ResourceActionState{Loading: true}
			},
			msg: func(m *Model) tea.Msg { return model.ResourceActionsErrorMsg{Error: "err", SwitchEpoch: 2} },
		},
		{
			caseType: "model.ResourceActionExecutedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeResourceAction
				m.state.Modals.ResourceAction = &model.ResourceActionState{}
			},
			msg: func(m *Model) tea.Msg { return model.ResourceActionExecutedMsg{Action: "restart", SwitchEpoch: 2} },
		},
		{
			caseType: "model.ResourceActionExecuteErrorMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeResourceAction
				m.state.Modals.ResourceAction = &model.ResourceActionState{Executing: true}
			},
			msg: func(m *Model) tea.Msg { return model.ResourceActionExecuteErrorMsg{Error: "err", SwitchEpoch: 2} },
		},
		{
			caseType: "model.MultiSyncCompletedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeConfirmSync
				m.state.Modals.ConfirmSyncLoading = true
			},
			msg: func(m *Model) tea.Msg { return model.MultiSyncCompletedMsg{AppCount: 2, Success: true, SwitchEpoch: 2} },
		},
		{
			caseType: "model.RefreshCompletedMsg",
			msg:      func(m *Model) tea.Msg { return model.RefreshCompletedMsg{AppName: "web", Success: true} },
		},
		{
			caseType: "model.MultiRefreshCompletedMsg",
			setup:    func(m *Model) { m.state.Selections.SelectedApps[charCheckKey("web")] = true },
			msg:      func(m *Model) tea.Msg { return model.MultiRefreshCompletedMsg{AppCount: 1, Success: true} },
		},
		{
			caseType: "model.ClearRefreshFlashMsg",
			setup:    func(m *Model) { m.state.UI.RefreshFlashTree = true },
			msg:      func(m *Model) tea.Msg { return model.ClearRefreshFlashMsg{} },
		},
		{
			caseType: "model.MultiDeleteCompletedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeConfirmAppDelete
				m.state.Modals.DeleteLoading = true
			},
			msg: func(m *Model) tea.Msg { return model.MultiDeleteCompletedMsg{AppCount: 2, Success: true} },
		},
		{
			caseType: "model.RollbackHistoryLoadedMsg",
			msg:      func(m *Model) tea.Msg { return model.RollbackHistoryLoadedMsg{AppName: "web", SwitchEpoch: 2} },
		},
		{
			caseType: "model.RollbackMetadataLoadedMsg",
			setup: func(m *Model) {
				m.state.Rollback = &model.RollbackState{AppName: "web", Rows: []model.RollbackRow{{Revision: "r1"}}}
			},
			msg: func(m *Model) tea.Msg {
				return model.RollbackMetadataLoadedMsg{
					AppName:     "web",
					Revision:    "r1",
					RowIndex:    0,
					Metadata:    model.RevisionMetadata{Author: "alice"},
					SwitchEpoch: 2,
				}
			},
		},
		{
			caseType: "model.RollbackMetadataErrorMsg",
			setup: func(m *Model) {
				m.state.Rollback = &model.RollbackState{AppName: "web", Rows: []model.RollbackRow{{Revision: "r1"}}}
			},
			msg: func(m *Model) tea.Msg {
				return model.RollbackMetadataErrorMsg{
					AppName:     "web",
					Revision:    "r1",
					RowIndex:    0,
					Error:       "err",
					SwitchEpoch: 2,
				}
			},
		},
		{
			caseType: "model.RollbackExecutedMsg",
			setup: func(m *Model) {
				m.state.Mode = model.ModeRollback
				m.state.Rollback = &model.RollbackState{AppName: "web"}
			},
			msg: func(m *Model) tea.Msg { return model.RollbackExecutedMsg{AppName: "web", Success: true} },
		},
		{
			caseType: "rollbackMetaDueMsg",
			setup: func(m *Model) {
				m.state.Rollback = &model.RollbackState{
					AppName: "web",
					LoadSeq: 1,
					Rows:    []model.RollbackRow{{Revision: "r1"}},
				}
			},
			msg: func(m *Model) tea.Msg { return rollbackMetaDueMsg{switchEpoch: 2, loadSeq: 1} },
		},
		{
			caseType: "rollbackDiffNoChangesMsg",
			setup:    func(m *Model) { m.state.Rollback = &model.RollbackState{AppName: "web"} },
			msg:      func(m *Model) tea.Msg { return rollbackDiffNoChangesMsg{switchEpoch: 2, revision: "r1"} },
		},
		{
			caseType: "model.AuthValidationResultMsg",
			msg: func(m *Model) tea.Msg {
				return model.AuthValidationResultMsg{Username: "alice", Mode: model.ModeNormal, SwitchEpoch: 2}
			},
		},
		{
			caseType: "model.ContextSwitchResultMsg",
			msg: func(m *Model) tea.Msg {
				return model.ContextSwitchResultMsg{
					ContextName:  "prod",
					Server:       &model.Server{BaseURL: "http://127.0.0.1:3"},
					ContextNames: []string{"prod"},
				}
			},
		},
		{
			caseType: "loginOfferMsg",
			msg: func(m *Model) tea.Msg {
				return loginOfferMsg{offer: &loginOffer{identity: tokenIdentity{method: loginMethodSSO}}, switchEpoch: 2}
			},
		},
		{
			caseType: "loginRecheckedMsg",
			setup:    func(m *Model) { m.login.running = true },
			msg:      func(m *Model) tea.Msg { return loginRecheckedMsg{method: loginMethodSSO, switchEpoch: 2} },
		},
		{
			caseType: "loginFinishedMsg",
			setup:    func(m *Model) { m.login.running = true },
			msg:      func(m *Model) tea.Msg { return loginFinishedMsg{err: errors.New("exit status 1"), switchEpoch: 2} },
		},
		{
			caseType: "loginLinkMsg",
			setup:    func(m *Model) { m.login.browser = &browserLogin{} },
			msg:      func(m *Model) tea.Msg { return loginLinkMsg{link: "https://login.example.com/auth", switchEpoch: 2} },
		},
		{
			caseType: "loginLinkCopiedMsg",
			setup:    func(m *Model) { m.login.browser = &browserLogin{} },
			msg:      func(m *Model) tea.Msg { return loginLinkCopiedMsg{success: true, switchEpoch: 2} },
		},
		{
			caseType: "loginReloadMsg",
			msg: func(m *Model) tea.Msg {
				server := &model.Server{BaseURL: "http://127.0.0.1:3"}
				return loginReloadMsg{result: model.ContextSwitchResultMsg{ContextName: "prod", Server: server}, switchEpoch: 2}
			},
		},
		{
			caseType: "loginRenewalCheckedMsg",
			setup:    func(m *Model) { m.login.renewal = renewalChecking },
			msg:      func(m *Model) tea.Msg { return loginRenewalCheckedMsg{switchEpoch: 2} },
		},
		{
			caseType: "loginRenewedMsg",
			setup:    func(m *Model) { m.login.renewal = renewalRunning },
			msg:      func(m *Model) tea.Msg { return loginRenewedMsg{switchEpoch: 2} },
		},
		{
			caseType: "tunnelMovedMsg",
			setup: func(m *Model) {
				m.state.Server = &model.Server{BaseURL: "http://127.0.0.1:4"}
				m.login.tunnelURL = m.state.Server.BaseURL
			},
			msg: func(m *Model) tea.Msg { return tunnelMovedMsg{url: "http://127.0.0.1:5"} },
		},
		{
			caseType: "model.QuitMsg",
			msg:      func(m *Model) tea.Msg { return model.QuitMsg{} },
		},
		{
			caseType: "model.SetInitialLoadingMsg",
			msg:      func(m *Model) tea.Msg { return model.SetInitialLoadingMsg{Loading: true} },
		},
		{
			caseType: "model.UpdateCheckCompletedMsg",
			msg: func(m *Model) tea.Msg {
				return model.UpdateCheckCompletedMsg{
					UpdateInfo: &model.UpdateInfo{Available: true, LatestVersion: "v9.0.0"},
				}
			},
		},
		{
			caseType: "model.UpgradeRequestedMsg",
			setup: func(m *Model) {
				m.state.UI.UpdateInfo = &model.UpdateInfo{Available: true, LatestVersion: "v9.0.0"}
			},
			msg: func(m *Model) tea.Msg { return model.UpgradeRequestedMsg{} },
		},
		{
			caseType: "model.UpgradeProgressMsg",
			msg:      func(m *Model) tea.Msg { return model.UpgradeProgressMsg{Message: "downloading"} },
		},
		{
			caseType: "model.UpgradeCompletedMsg",
			msg:      func(m *Model) tea.Msg { return model.UpgradeCompletedMsg{Success: true} },
		},
		{
			caseType: "model.ChangelogLoadedMsg",
			setup:    func(m *Model) { m.state.Modals.ChangelogLoading = true },
			msg:      func(m *Model) tea.Msg { return model.ChangelogLoadedMsg{Error: errors.New("boom")} },
		},
		{
			caseType: "nil",
			msg:      func(m *Model) tea.Msg { return nil },
		},
		{
			caseType: "unhandled",
			msg:      func(m *Model) tea.Msg { return u6UnhandledMsg{tag: "ignored"} },
		},
	}
}

func u6RuntimeCaseType(msg tea.Msg) string {
	if msg == nil {
		return "nil"
	}
	if _, ok := msg.(tea.KeyMsg); ok {
		return "tea.KeyMsg"
	}
	name := reflect.TypeOf(msg).String()
	return strings.TrimPrefix(name, "main.")
}

func TestChar_U6_Dispatch(t *testing.T) {
	withRealPalette(t)
	var b strings.Builder
	for _, row := range u6DispatchRows() {
		m, srvURL := u6Model(t)
		if row.setup != nil {
			row.setup(m)
		}
		msg := row.msg(m)
		if row.caseType != "nil" && row.caseType != "unhandled" {
			if got := u6RuntimeCaseType(msg); got != row.caseType {
				t.Fatalf("row %q produced message of type %q", row.caseType, got)
			}
		}
		fmt.Fprintf(&b, "### %s\n", row.caseType)
		step := charStep(t, m, msg)
		if row.cleanup != nil {
			row.cleanup(t, m)
		}
		b.WriteString(strings.ReplaceAll(step, srvURL, "http://char-api"))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_u6_dispatch", b.String())
}

func u6IsModelPtrRecv(recv *ast.FieldList) bool {
	if recv == nil || len(recv.List) != 1 {
		return false
	}
	star, ok := recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && id.Name == "Model"
}

func u6FieldTypes(fl *ast.FieldList) []string {
	if fl == nil {
		return nil
	}
	var out []string
	for _, f := range fl.List {
		ts := types.ExprString(f.Type)
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for i := 0; i < n; i++ {
			out = append(out, ts)
		}
	}
	return out
}

func u6IsDispatchFunc(fd *ast.FuncDecl) bool {
	if fd.Body == nil || !u6IsModelPtrRecv(fd.Recv) {
		return false
	}
	params := u6FieldTypes(fd.Type.Params)
	results := u6FieldTypes(fd.Type.Results)
	if fd.Name.Name == "Update" {
		return reflect.DeepEqual(params, []string{"tea.Msg"}) &&
			reflect.DeepEqual(results, []string{"tea.Model", "tea.Cmd"})
	}
	return strings.HasPrefix(fd.Name.Name, "update") &&
		reflect.DeepEqual(params, []string{"tea.Msg"}) &&
		reflect.DeepEqual(results, []string{"tea.Model", "tea.Cmd", "bool"})
}

func u6CollectASTArms(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	fset := token.NewFileSet()
	seen := map[string]string{}
	var arms []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || !u6IsDispatchFunc(fd) {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				sw, ok := n.(*ast.TypeSwitchStmt)
				if !ok {
					return true
				}
				for _, stmt := range sw.Body.List {
					cc := stmt.(*ast.CaseClause)
					for _, expr := range cc.List {
						typ := types.ExprString(expr)
						if prev, dup := seen[typ]; dup {
							t.Fatalf("duplicate arm %q in %s and %s", typ, prev, fd.Name.Name)
						}
						seen[typ] = fd.Name.Name
						arms = append(arms, typ)
					}
				}
				return false
			})
		}
	}
	sort.Strings(arms)
	return arms
}

func TestChar_U6_ArmSet(t *testing.T) {
	astArms := u6CollectASTArms(t)
	tableSeen := map[string]bool{}
	var tableArms []string
	for _, row := range u6DispatchRows() {
		if row.caseType == "nil" || row.caseType == "unhandled" {
			continue
		}
		if tableSeen[row.caseType] {
			t.Fatalf("duplicate dispatch row %q", row.caseType)
		}
		tableSeen[row.caseType] = true
		tableArms = append(tableArms, row.caseType)
	}
	sort.Strings(tableArms)
	if !reflect.DeepEqual(astArms, tableArms) {
		astSet := map[string]bool{}
		for _, a := range astArms {
			astSet[a] = true
		}
		for _, a := range astArms {
			if !tableSeen[a] {
				t.Errorf("arm %q in code has no dispatch row", a)
			}
		}
		for _, a := range tableArms {
			if !astSet[a] {
				t.Errorf("dispatch row %q has no arm in code", a)
			}
		}
	}
	compareWithGolden(t, "char_u6_arm_set", strings.Join(astArms, "\n")+"\n")
}

func TestChar_U6_KeyRelease(t *testing.T) {
	withRealPalette(t)
	var b strings.Builder
	for _, msg := range []tea.KeyReleaseMsg{
		{Code: 'j', Text: "j"},
		{Code: ':', Text: ":"},
	} {
		m, srvURL := u6Model(t)
		fmt.Fprintf(&b, "### release %q\n", msg.String())
		b.WriteString(strings.ReplaceAll(charStep(t, m, msg), srvURL, "http://char-api"))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_u6_key_release", b.String())
}

func u6DirtyTreeModel(t *testing.T) *Model {
	t.Helper()
	m, _ := u6Model(t)
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-a")}
	m.treeView = treeview.NewTreeView(100, 30)
	var tree api.ResourceTree
	if err := json.Unmarshal([]byte(u2TreeJSON), &tree); err != nil {
		t.Fatalf("unmarshal tree: %v", err)
	}
	m.treeView.SetAppNamespace("web", "team-a")
	m.treeView.UpsertAppTree("web", &tree)
	m.treeView.SetResourceStatuses("web", []api.ResourceStatus{
		{Kind: "Service", Name: "web-svc", Namespace: "web", Version: "v1", Status: "Synced"},
	})
	m.treeView.SetAppSyncSummary("web", &model.SyncOpSummary{Phase: "Running", Revision: "old111"})
	return m
}

func TestChar_U6_ApplyBatchAppUpdate(t *testing.T) {
	withRealPalette(t)
	webA := charApps()[0]
	webB := charApps()[3]
	webAUpdatedSamePolicy := webA
	webAUpdatedSamePolicy.Health = "Progressing"
	webAUpdatedSamePolicy.SyncOp = &model.SyncOpSummary{Phase: "Succeeded", Revision: "new222"}

	webAChangedPolicy := webA
	webAChangedPolicy.AutoSyncEnabled = true
	webAChangedPolicy.SyncOp = &model.SyncOpSummary{Phase: "Succeeded", Revision: "new333"}

	webAClearSummary := webA
	webAClearSummary.Health = "Degraded"
	webAClearSummary.SyncOp = nil

	webBUpdated := webB
	webBUpdated.Health = "Healthy"
	webBUpdated.SyncOp = &model.SyncOpSummary{Phase: "Failed", Revision: "other999"}

	newApp := model.App{
		Name:         "billing",
		Sync:         "Synced",
		Health:       "Healthy",
		AppNamespace: charStr("team-a"),
		SyncOp:       &model.SyncOpSummary{Phase: "Succeeded", Revision: "bil111"},
	}

	cases := []struct {
		name  string
		setup func(m *Model)
		upd   model.AppUpdatedMsg
	}{
		{
			name: "new app appended, sync policy watch noted, tree unchanged",
			upd:  model.AppUpdatedMsg{App: newApp, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name: "existing app with unchanged auto-sync, valid resources and summary update tree",
			upd:  model.AppUpdatedMsg{App: webAUpdatedSamePolicy, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name: "existing app with changed auto-sync notes sync policy watch and updates tree",
			upd:  model.AppUpdatedMsg{App: webAChangedPolicy, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name: "tree shows web in team-a, update for web in team-b leaves tree unchanged",
			upd:  model.AppUpdatedMsg{App: webBUpdated, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name: "invalid ResourcesJSON keeps dirty statuses and updates summary",
			upd:  model.AppUpdatedMsg{App: webAUpdatedSamePolicy, ResourcesJSON: []byte("{not json")},
		},
		{
			name: "empty ResourcesJSON keeps dirty statuses and clears dirty summary when SyncOp nil",
			upd:  model.AppUpdatedMsg{App: webAClearSummary},
		},
		{
			name:  "another view (apps) updates list only and leaves dirty tree unchanged",
			setup: func(m *Model) { m.state.Navigation.View = model.ViewApps },
			upd:   model.AppUpdatedMsg{App: webAUpdatedSamePolicy, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name:  "no tree view model updates list without panic",
			setup: func(m *Model) { m.treeView = nil },
			upd:   model.AppUpdatedMsg{App: webAUpdatedSamePolicy, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name:  "multi-app tree (UI.TreeApp nil) matches team-a by tree namespace",
			setup: func(m *Model) { m.state.UI.TreeApp = nil },
			upd:   model.AppUpdatedMsg{App: webAUpdatedSamePolicy, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
		{
			name:  "multi-app tree (UI.TreeApp nil) ignores same-name web in team-b",
			setup: func(m *Model) { m.state.UI.TreeApp = nil },
			upd:   model.AppUpdatedMsg{App: webBUpdated, ResourcesJSON: []byte(u2ResourcesJSON)},
		},
	}

	var b strings.Builder
	for _, c := range cases {
		m := u6DirtyTreeModel(t)
		if c.setup != nil {
			c.setup(m)
		}
		before := charDump(m)
		m.applyBatchAppUpdate(c.upd)
		diff := charDiff(before, charDump(m))
		fmt.Fprintf(&b, "### %s\n", c.name)
		if diff == "" {
			b.WriteString("state: unchanged\n\n")
		} else {
			b.WriteString("state:\n" + charIndent(diff+"\n") + "\n")
		}
	}
	compareWithGolden(t, "char_u6_apply_batch_app_update", b.String())
}
