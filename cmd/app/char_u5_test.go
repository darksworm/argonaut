package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

var (
	u5Now      = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	u5Before   = time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	u5ActionNs = charStr("team-b")
)

type u5Case struct {
	name  string
	setup func(m *Model)
	msg   tea.Msg
	exec  bool
	run   []int
	check func(m *Model) string
}

func u5API(t *testing.T) (*model.Server, *charAPILog) {
	t.Helper()
	server, apiLog := u4API(t)
	apiLog.answer("GET /api/v1/applications/web", http.StatusOK,
		`{"metadata":{"name":"web"},"status":{"operationState":{"phase":"Succeeded","message":"sync done"}}}`)
	apiLog.answer("GET /api/v1/applications/web/events", http.StatusOK,
		`{"items":[{"type":"Normal","reason":"Synced","message":"fresh event","count":2,"lastTimestamp":"2026-12-18T11:30:00Z"}]}`)
	apiLog.answer("GET /api/v1/applications/web/revisions/aaa111/metadata", http.StatusOK,
		`{"author":"ann","date":"2026-12-01T10:00:00Z","message":"first change"}`)
	apiLog.answer("GET /api/v1/applications/web/revisions/ccc333/metadata", http.StatusOK,
		`{"author":"cid","date":"2026-11-01T10:00:00Z","message":"third change"}`)
	return server, apiLog
}

func u5Start(t *testing.T) (*Model, *u3Watchers, *charAPILog) {
	t.Helper()
	server, apiLog := u5API(t)
	w := &u3Watchers{}
	m := u2Model()
	m.state.Server = server
	m.now = func() time.Time { return u5Now }
	w.install(m)
	t.Cleanup(func() { m.cleanupTreeWatchers() })
	return m, w, apiLog
}

func u5Run(t *testing.T, cases []u5Case) string {
	t.Helper()
	withRealPalette(t)
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range cases {
		m, w, apiLog := u5Start(t)
		if c.setup != nil {
			c.setup(m)
		}
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		r := charStepResult{head: charMsgHead(c.msg), before: charDump(m), m: m}
		r.next, r.cmd = m.Update(c.msg)
		b.WriteString(charBlock(t, r, u4CmdResult(t, r.cmd, u4Case{name: c.name, exec: c.exec, run: c.run})))
		if c.check != nil {
			b.WriteString(c.check(m))
		}
		b.WriteString(w.String())
		b.WriteString(u4Requests(apiLog))
		b.WriteString(u2LogLines(logs, "model", "update", "events", "sync-status", "status"))
		b.WriteString("\n")
	}
	return b.String()
}

func u5PaneTarget() model.EventsTarget {
	return model.EventsTarget{AppName: "web", AppNamespace: "team-b",
		Resource: model.EventsResource{Kind: "Deployment", Namespace: "web", Name: "web", UID: "dep-uid"}}
}

func u5Pane(m *Model) {
	m.paneLoadSeq = 7
	m.state.Events = &model.EventsState{Target: u5PaneTarget(), LoadSeq: 7,
		Items:         []model.ResourceEvent{{Type: "Warning", Reason: "Old", Message: "old event", Count: 1, LastSeen: u5Before}},
		Error:         "old error",
		Details:       &model.SyncStatusDetails{Phase: "Running", Message: "old details"},
		DetailsError:  "old details error",
		LastRefreshed: u5Before,
	}
}

func u5Loading(m *Model) { m.state.Events.Loading = true }

func u5DetailsLoading(m *Model) { m.state.Events.DetailsLoading = true }

func u5RefreshOff(m *Model) {
	m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: "0"}}
}

func u5Armed(seq int) func(m *Model) {
	return func(m *Model) { m.paneWatchRefreshArmedSeq = seq }
}

func TestChar_U5_PaneFetchDue(t *testing.T) {
	due := func(epoch, seq int) tea.Msg { return model.PaneFetchDueMsg{SwitchEpoch: epoch, LoadSeq: seq} }
	both := u4All(u5Pane, u5Loading, u5DetailsLoading)
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: both, msg: due(1, 7)},
		{name: "another load: dropped", setup: both, msg: due(2, 6)},
		{name: "no pane: dropped", msg: due(2, 7)},
		{name: "events loading: the events fetch runs", setup: u4All(u5Pane, u5Loading), msg: due(2, 7), exec: true},
		{name: "details loading: the sync status fetch runs", setup: u4All(u5Pane, u5DetailsLoading), msg: due(2, 7), exec: true},
		{name: "both loading: both fetches run", setup: both, msg: due(2, 7), exec: true},
		{name: "neither loading: nothing", setup: u5Pane, msg: due(2, 7)},
	}
	compareWithGolden(t, "char_u5_pane_fetch_due", u5Run(t, cases))
}

func TestChar_U5_PaneAgeTick(t *testing.T) {
	tick := func(epoch, seq int) tea.Msg { return paneAgeTickMsg{switchEpoch: epoch, loadSeq: seq} }
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: u5Pane, msg: tick(1, 7)},
		{name: "same load: the next tick is armed (not run)", setup: u5Pane, msg: tick(2, 7)},
		{name: "same load, refresh off: no tick", setup: u4All(u5Pane, u5RefreshOff), msg: tick(2, 7)},
		{name: "another load: dropped", setup: u5Pane, msg: tick(2, 6)},
		{name: "no pane: dropped", msg: tick(2, 7)},
	}
	compareWithGolden(t, "char_u5_pane_age_tick", u5Run(t, cases))
}

func TestChar_U5_PaneWatchRefreshDue(t *testing.T) {
	due := func(epoch, seq int) tea.Msg { return paneWatchRefreshDueMsg{switchEpoch: epoch, loadSeq: seq} }
	cases := []u5Case{
		{name: "armed for this load: disarmed, the refresh runs", setup: u4All(u5Pane, u5Armed(7)), msg: due(2, 7), exec: true},
		{name: "armed for another load: stays armed, the refresh runs", setup: u4All(u5Pane, u5Armed(9)), msg: due(2, 7), exec: true},
		{name: "stale epoch, armed for this load: disarmed, nothing else", setup: u4All(u5Pane, u5Armed(7)), msg: due(1, 7)},
		{name: "stale epoch, armed for another load: nothing", setup: u4All(u5Pane, u5Armed(9)), msg: due(1, 7)},
		{name: "events loading: disarmed, no refresh", setup: u4All(u5Pane, u5Loading, u5Armed(7)), msg: due(2, 7)},
		{name: "details loading: disarmed, no refresh", setup: u4All(u5Pane, u5DetailsLoading, u5Armed(7)), msg: due(2, 7)},
		{name: "the pane moved to another load: disarmed, no refresh", setup: u4All(u5Pane, u5Armed(6)), msg: due(2, 6)},
		{name: "no pane: disarmed, no refresh", setup: u5Armed(7), msg: due(2, 7)},
	}
	compareWithGolden(t, "char_u5_pane_watch_refresh_due", u5Run(t, cases))
}

func TestChar_U5_PaneRefreshDue(t *testing.T) {
	due := func(epoch, seq int) tea.Msg { return model.PaneRefreshDueMsg{SwitchEpoch: epoch, LoadSeq: seq} }
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: u5Pane, msg: due(1, 7)},
		{name: "another load: dropped", setup: u5Pane, msg: due(2, 6)},
		{name: "no pane: dropped", msg: due(2, 7)},
		{name: "events loading: only the interval tick (not run)", setup: u4All(u5Pane, u5Loading), msg: due(2, 7)},
		{name: "details loading: only the interval tick (not run)", setup: u4All(u5Pane, u5DetailsLoading), msg: due(2, 7)},
		{name: "both loading, refresh off: nothing", setup: u4All(u5Pane, u5Loading, u5DetailsLoading, u5RefreshOff), msg: due(2, 7)},
		{name: "idle: the refresh and the tick, the refresh runs", setup: u5Pane, msg: due(2, 7), run: []int{0}},
		{name: "idle, refresh off: only the refresh, it runs", setup: u4All(u5Pane, u5RefreshOff), msg: due(2, 7), exec: true},
	}
	compareWithGolden(t, "char_u5_pane_refresh_due", u5Run(t, cases))
}

func u5OtherResource() model.EventsTarget {
	target := u5PaneTarget()
	target.Resource.Name = "web-canary"
	target.Resource.UID = "canary-uid"
	return target
}

func u5OtherNamespace() model.EventsTarget {
	target := u5PaneTarget()
	target.AppNamespace = "team-a"
	return target
}

func TestChar_U5_EventsLoaded(t *testing.T) {
	items := []model.ResourceEvent{{Type: "Normal", Reason: "Synced", Message: "fresh event", Count: 2, LastSeen: u5Now}}
	loaded := func(epoch, seq int, target model.EventsTarget) tea.Msg {
		return model.EventsLoadedMsg{Target: target, Items: items, SwitchEpoch: epoch, LoadSeq: seq}
	}
	pane := u4All(u5Pane, u5Loading, u5DetailsLoading)
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: pane, msg: loaded(1, 7, u5PaneTarget())},
		{name: "another load: dropped", setup: pane, msg: loaded(2, 6, u5PaneTarget())},
		{name: "no pane: dropped", msg: loaded(2, 7, u5PaneTarget())},
		{name: "another resource of the same app: dropped (whole target compared)", setup: pane, msg: loaded(2, 7, u5OtherResource())},
		{name: "same app name in team-a: dropped", setup: pane, msg: loaded(2, 7, u5OtherNamespace())},
		{name: "applied: items, loading off, refreshed now; details untouched", setup: pane, msg: loaded(2, 7, u5PaneTarget())},
	}
	compareWithGolden(t, "char_u5_events_loaded", u5Run(t, cases))
}

func TestChar_U5_EventsError(t *testing.T) {
	failed := func(epoch, seq int, target model.EventsTarget) tea.Msg {
		return model.EventsErrorMsg{Target: target, Error: "events forbidden", SwitchEpoch: epoch, LoadSeq: seq}
	}
	pane := u4All(u5Pane, u5Loading, u5DetailsLoading)
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: pane, msg: failed(1, 7, u5PaneTarget())},
		{name: "another load: dropped", setup: pane, msg: failed(2, 6, u5PaneTarget())},
		{name: "no pane: dropped", msg: failed(2, 7, u5PaneTarget())},
		{name: "another resource of the same app: dropped (whole target compared)", setup: pane, msg: failed(2, 7, u5OtherResource())},
		{name: "same app name in team-a: dropped", setup: pane, msg: failed(2, 7, u5OtherNamespace())},
		{name: "applied: error, loading off, refresh time kept", setup: pane, msg: failed(2, 7, u5PaneTarget())},
	}
	compareWithGolden(t, "char_u5_events_error", u5Run(t, cases))
}

func u5SyncTarget(app, ns string) model.SyncStatusTarget {
	return model.SyncStatusTarget{AppName: app, AppNamespace: ns}
}

func TestChar_U5_SyncStatusLoaded(t *testing.T) {
	details := &model.SyncStatusDetails{Phase: "Succeeded", Message: "fresh details", Revision: "aaa111"}
	loaded := func(epoch, seq int, target model.SyncStatusTarget) tea.Msg {
		return model.SyncStatusLoadedMsg{Target: target, Details: details, SwitchEpoch: epoch, LoadSeq: seq}
	}
	pane := u4All(u5Pane, u5Loading, u5DetailsLoading)
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: pane, msg: loaded(1, 7, u5SyncTarget("web", "team-b"))},
		{name: "another load: dropped", setup: pane, msg: loaded(2, 6, u5SyncTarget("web", "team-b"))},
		{name: "no pane: dropped", msg: loaded(2, 7, u5SyncTarget("web", "team-b"))},
		{name: "same app name in team-a: dropped", setup: pane, msg: loaded(2, 7, u5SyncTarget("web", "team-a"))},
		{name: "another app in team-b: dropped", setup: pane, msg: loaded(2, 7, u5SyncTarget("api", "team-b"))},
		{name: "pane on a resource of web: applied (only name and namespace compared)", setup: pane, msg: loaded(2, 7, u5SyncTarget("web", "team-b"))},
	}
	compareWithGolden(t, "char_u5_sync_status_loaded", u5Run(t, cases))
}

func TestChar_U5_SyncStatusError(t *testing.T) {
	failed := func(epoch, seq int, target model.SyncStatusTarget) tea.Msg {
		return model.SyncStatusErrorMsg{Target: target, Error: "app forbidden", SwitchEpoch: epoch, LoadSeq: seq}
	}
	pane := u4All(u5Pane, u5Loading, u5DetailsLoading)
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: pane, msg: failed(1, 7, u5SyncTarget("web", "team-b"))},
		{name: "another load: dropped", setup: pane, msg: failed(2, 6, u5SyncTarget("web", "team-b"))},
		{name: "no pane: dropped", msg: failed(2, 7, u5SyncTarget("web", "team-b"))},
		{name: "same app name in team-a: dropped", setup: pane, msg: failed(2, 7, u5SyncTarget("web", "team-a"))},
		{name: "another app in team-b: dropped", setup: pane, msg: failed(2, 7, u5SyncTarget("api", "team-b"))},
		{name: "pane on a resource of web: applied, refresh time kept", setup: pane, msg: failed(2, 7, u5SyncTarget("web", "team-b"))},
	}
	compareWithGolden(t, "char_u5_sync_status_error", u5Run(t, cases))
}

func u5ActionTarget(name string) model.ResourceActionTarget {
	return model.ResourceActionTarget{AppName: "web", AppNamespace: u5ActionNs, Group: "apps", Version: "v1",
		Kind: "Deployment", Namespace: "web", Name: name}
}

func u5CopiedNamespace() model.ResourceActionTarget {
	target := u5ActionTarget("web")
	target.AppNamespace = charStr("team-b")
	return target
}

func u5ActionModal(m *Model) {
	m.state.Mode = model.ModeResourceAction
	m.state.Modals.ResourceAction = &model.ResourceActionState{Target: u5ActionTarget("web"),
		Actions: []string{"old-action", "other"}, SelectedIdx: 1, Filter: "ot", FilterSeq: 4,
		Loading: true, Executing: true, Error: "old error"}
}

func u5NoActionModal(m *Model) {
	m.state.Mode = model.ModeResourceAction
	m.state.Modals.ResourceAction = nil
}

func u5ActionGuardCases(msg func(epoch int, target model.ResourceActionTarget) tea.Msg) []u5Case {
	return []u5Case{
		{name: "stale epoch: dropped", setup: u5ActionModal, msg: msg(1, u5ActionTarget("web"))},
		{name: "no modal: dropped", setup: u5NoActionModal, msg: msg(2, u5ActionTarget("web"))},
		{name: "modal kept but normal mode: dropped", setup: u4All(u5ActionModal, u4Mode(model.ModeNormal)), msg: msg(2, u5ActionTarget("web"))},
		{name: "another resource: dropped", setup: u5ActionModal, msg: msg(2, u5ActionTarget("api"))},
		{name: "same namespace text in another pointer: dropped (the target compares pointers)", setup: u5ActionModal, msg: msg(2, u5CopiedNamespace())},
	}
}

func TestChar_U5_ResourceActionsLoaded(t *testing.T) {
	unsorted := []string{"restart", "Retry", "abort", "Pause", "retry", "resume"}
	loaded := func(epoch int, target model.ResourceActionTarget) tea.Msg {
		return model.ResourceActionsLoadedMsg{Target: target, Actions: unsorted, SwitchEpoch: epoch}
	}
	keepsOrder := func(m *Model) string { return fmt.Sprintf("message actions after the step: %q\n", unsorted) }
	cases := append(u5ActionGuardCases(loaded),
		u5Case{name: "applied: sorted case-insensitively and stably, selection and filter reset, old error and executing kept",
			setup: u5ActionModal, msg: loaded(2, u5ActionTarget("web")), check: keepsOrder},
		u5Case{name: "empty list: no actions error", setup: u5ActionModal,
			msg: model.ResourceActionsLoadedMsg{Target: u5ActionTarget("web"), Actions: []string{}, SwitchEpoch: 2}},
	)
	compareWithGolden(t, "char_u5_resource_actions_loaded", u5Run(t, cases))
}

func TestChar_U5_ResourceActionFilterDecay(t *testing.T) {
	decay := func(epoch int, target model.ResourceActionTarget) tea.Msg {
		return model.ResourceActionFilterDecayMsg{Target: target, SwitchEpoch: epoch, Seq: 4}
	}
	cases := append(u5ActionGuardCases(decay),
		u5Case{name: "same seq: filter cleared", setup: u5ActionModal, msg: decay(2, u5ActionTarget("web"))},
		u5Case{name: "older seq: filter kept", setup: u5ActionModal,
			msg: model.ResourceActionFilterDecayMsg{Target: u5ActionTarget("web"), SwitchEpoch: 2, Seq: 3}},
	)
	compareWithGolden(t, "char_u5_resource_action_filter_decay", u5Run(t, cases))
}

func TestChar_U5_ResourceActionsError(t *testing.T) {
	failed := func(epoch int, target model.ResourceActionTarget) tea.Msg {
		return model.ResourceActionsErrorMsg{Target: target, Error: "actions forbidden", SwitchEpoch: epoch}
	}
	cases := append(u5ActionGuardCases(failed),
		u5Case{name: "applied: loading off, error set", setup: u5ActionModal, msg: failed(2, u5ActionTarget("web"))})
	compareWithGolden(t, "char_u5_resource_actions_error", u5Run(t, cases))
}

func TestChar_U5_ResourceActionExecuteError(t *testing.T) {
	failed := func(epoch int, target model.ResourceActionTarget) tea.Msg {
		return model.ResourceActionExecuteErrorMsg{Target: target, Error: "action failed", SwitchEpoch: epoch}
	}
	cases := append(u5ActionGuardCases(failed),
		u5Case{name: "applied: executing off, error set", setup: u5ActionModal, msg: failed(2, u5ActionTarget("web"))})
	compareWithGolden(t, "char_u5_resource_action_execute_error", u5Run(t, cases))
}

func u5Executed(epoch int, target model.ResourceActionTarget, app string) tea.Msg {
	return model.ResourceActionExecutedMsg{Target: target, Action: "restart", AppName: app, SwitchEpoch: epoch}
}

func u5TeamA() model.ResourceActionTarget {
	target := u5ActionTarget("web")
	target.AppNamespace = charStr("team-a")
	return target
}

func u5NoNamespace() model.ResourceActionTarget {
	target := u5ActionTarget("web")
	target.AppNamespace = nil
	return target
}

func TestChar_U5_ResourceActionExecuted(t *testing.T) {
	tree := u4All(u5ActionModal, u4TreeView)
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: tree, msg: u5Executed(1, u5ActionTarget("web"), "web")},
		{name: "same target, apps view: status, modal closed, no reload", setup: u5ActionModal, msg: u5Executed(2, u5ActionTarget("web"), "web")},
		{name: "another target, apps view: status only, modal kept", setup: u5ActionModal, msg: u5Executed(2, u5ActionTarget("api"), "web")},
		{name: "same target, search mode: modal closed, mode normal all the same", setup: u4All(u5ActionModal, u4Mode(model.ModeSearch)), msg: u5Executed(2, u5ActionTarget("web"), "web")},
		{name: "no modal: status only", setup: u4All(u5NoActionModal, u4Mode(model.ModeNormal)), msg: u5Executed(2, u5ActionTarget("web"), "web")},
		{name: "tree view, web in team-b: modal closed, web in team-b reloads", setup: tree, msg: u5Executed(2, u5ActionTarget("web"), "web"), exec: true},
		{name: "tree view, web in team-a: modal kept, web in team-a reloads", setup: tree, msg: u5Executed(2, u5TeamA(), "web"), exec: true},
		{name: "tree view, no namespace: a bare web reloads", setup: tree, msg: u5Executed(2, u5NoNamespace(), "web"), exec: true},
		{name: "tree view, no app name: no reload", setup: tree, msg: u5Executed(2, u5ActionTarget("web"), "")},
	}
	compareWithGolden(t, "char_u5_resource_action_executed", u5Run(t, cases))
}

func u5RollbackRows() []model.RollbackRow {
	return []model.RollbackRow{
		{ID: 3, Revision: "aaa111"},
		{ID: 2, Revision: "bbb222", Author: charStr("bob")},
		{ID: 1, Revision: "ccc333"},
	}
}

func u5OldRollback() *model.RollbackState {
	return &model.RollbackState{AppName: "api", AppNamespace: charStr("argocd"),
		Rows: []model.RollbackRow{{ID: 9, Revision: "zzz999"}, {ID: 8, Revision: "yyy888"}}, SelectedIdx: 1,
		CurrentRevision: "zzz999", Loading: true, Error: "old error", Mode: "confirm", Prune: true,
		AutoSyncEnabled: true, LoadSeq: 5, DetailOffset: 3, Notice: "old notice", ConfirmSelected: 1}
}

func u5WebRollback(m *Model) {
	m.state.Mode = model.ModeRollback
	m.state.Modals.RollbackAppName = charStr("web")
	m.state.Rollback = &model.RollbackState{AppName: "web", AppNamespace: charStr("team-b"),
		Rows: u5RollbackRows(), CurrentRevision: "aaa111", Mode: "list", Watch: true, LoadSeq: 2}
}

func TestChar_U5_RollbackHistoryLoaded(t *testing.T) {
	asked := u5OldRollback()
	open := func(m *Model) {
		m.state.Mode = model.ModeRollback
		m.state.Modals.RollbackAppName = charStr("api")
		m.state.Rollback = asked
	}
	history := func(epoch int, rows []model.RollbackRow, asked *model.RollbackState) tea.Msg {
		return model.RollbackHistoryLoadedMsg{AppName: "web", AppNamespace: charStr("team-b"), Rows: rows,
			CurrentRevision: "aaa111", SwitchEpoch: epoch, AskedRollback: asked}
	}
	cases := []u5Case{
		{name: "stale epoch: dropped", setup: open, msg: history(1, u5RollbackRows(), asked)},
		{name: "another screen asked: dropped", setup: open, msg: history(2, u5RollbackRows(), u5OldRollback())},
		{name: "applied: the old session replaced, metadata of the visible rows without it loads", setup: open, msg: history(2, u5RollbackRows(), asked), exec: true},
		{name: "applied with no rows: no metadata load", setup: open, msg: history(2, nil, asked)},
		{name: "no session before: applied", msg: model.RollbackHistoryLoadedMsg{AppName: "web", Rows: u5RollbackRows()[1:2], AutoSyncEnabled: true, SwitchEpoch: 2}},
	}
	compareWithGolden(t, "char_u5_rollback_history_loaded", u5Run(t, cases))
}

func u5Metadata(epoch int, app string, index int) model.RollbackMetadataLoadedMsg {
	return model.RollbackMetadataLoadedMsg{RowIndex: index, AppName: app, Revision: "ccc333", SwitchEpoch: epoch,
		Metadata: model.RevisionMetadata{Author: "cid", Date: u5Before, Message: "third change"}}
}

func u5MetaError(epoch int, revision string) model.RollbackMetadataErrorMsg {
	return model.RollbackMetadataErrorMsg{RowIndex: 2, Error: "git unavailable", AppName: "web", Revision: revision, SwitchEpoch: epoch}
}

func TestChar_U5_RollbackMetadata(t *testing.T) {
	cases := []u5Case{
		{name: "loaded, stale epoch: dropped", setup: u5WebRollback, msg: u5Metadata(1, "web", 2)},
		{name: "loaded, no session: dropped", msg: u5Metadata(2, "web", 2)},
		{name: "loaded, another app: dropped", setup: u5WebRollback, msg: u5Metadata(2, "api", 2)},
		{name: "loaded, another revision at the index: dropped", setup: u5WebRollback, msg: u5Metadata(2, "web", 0)},
		{name: "loaded, index out of range: dropped", setup: u5WebRollback, msg: u5Metadata(2, "web", 3)},
		{name: "loaded: author, date and message set", setup: u5WebRollback, msg: u5Metadata(2, "web", 2)},
		{name: "error, stale epoch: dropped", setup: u5WebRollback, msg: u5MetaError(1, "ccc333")},
		{name: "error, another revision at the index: dropped", setup: u5WebRollback, msg: u5MetaError(2, "bbb222")},
		{name: "error: meta error set", setup: u5WebRollback, msg: u5MetaError(2, "ccc333")},
	}
	compareWithGolden(t, "char_u5_rollback_metadata", u5Run(t, cases))
}

func u5WatchingApi(m *Model) {
	m.rollbackWatchApp = &model.TreeAppInfo{Name: "api", AppNamespace: charStr("argocd")}
}

func u5TreeScroll(m *Model) string {
	return fmt.Sprintf("tree cursor %d, scroll offset %d\n", m.treeNav.Cursor(), m.treeNav.ScrollOffset())
}

func u5RollbackDone(ns string, watch func(msg *model.RollbackExecutedMsg)) model.RollbackExecutedMsg {
	msg := model.RollbackExecutedMsg{AppName: "web", AppNamespace: charStr(ns), Success: true}
	if watch != nil {
		watch(&msg)
	}
	return msg
}

func u5Watch(msg *model.RollbackExecutedMsg) { msg.Watch = true }

func u5Failed(msg *model.RollbackExecutedMsg) { msg.Success = false; msg.Watch = true }

func TestChar_U5_RollbackExecuted(t *testing.T) {
	before := u4All(u5WebRollback, u5WatchingApi, u4ScrolledTree)
	cases := []u5Case{
		{name: "failure: error status, session kept", setup: before, msg: u5RollbackDone("team-b", u5Failed), check: u5TreeScroll},
		{name: "success, no watch: session closed, mode normal, tree untouched", setup: before, msg: u5RollbackDone("team-b", nil), check: u5TreeScroll},
		{name: "success, watch, web in team-b: tree of web in team-b, scroll reset, the rollback watch marked", setup: before,
			msg: u5RollbackDone("team-b", u5Watch), run: []int{0}, check: u5TreeScroll},
		{name: "success, watch, web in team-a: tree of web in team-a", setup: before,
			msg: u5RollbackDone("team-a", u5Watch), run: []int{0}, check: u5TreeScroll},
		{name: "success, watch, after a context switch: applied all the same", setup: u4All(before, u4RaisedEpoch),
			msg: u5RollbackDone("team-b", u5Watch), run: []int{0}, check: u5TreeScroll},
	}
	compareWithGolden(t, "char_u5_rollback_executed", u5Run(t, cases))
}

func u5OldUser(m *Model) { m.currentUsername = "old-user" }

func TestChar_U5_AuthValidationResult(t *testing.T) {
	cases := []u5Case{
		{name: "stale epoch: dropped, debug log", setup: u5OldUser,
			msg: model.AuthValidationResultMsg{Mode: model.ModeNormal, Username: "alice", SwitchEpoch: 1}},
		{name: "no username: the old user kept, the mode follows", setup: u5OldUser,
			msg: model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, SwitchEpoch: 2}, exec: true},
		{name: "username: replaced, the mode follows", setup: u5OldUser,
			msg: model.AuthValidationResultMsg{Mode: model.ModeNormal, Username: "alice", SwitchEpoch: 2}, exec: true},
	}
	compareWithGolden(t, "char_u5_auth_validation_result", u5Run(t, cases))
}

func TestChar_U5_SetInitialLoading(t *testing.T) {
	cases := []u5Case{
		{name: "off from on", setup: u3InitialLoading, msg: model.SetInitialLoadingMsg{Loading: false}},
		{name: "on, after a context switch: applied all the same", setup: u4RaisedEpoch, msg: model.SetInitialLoadingMsg{Loading: true}},
	}
	compareWithGolden(t, "char_u5_set_initial_loading", u5Run(t, cases))
}

func u5Info(version string) *model.UpdateInfo {
	return &model.UpdateInfo{Available: true, CurrentVersion: "v1.0.0", LatestVersion: version,
		InstallMethod: model.InstallMethodBrew, LastChecked: u5Before, CheckIntervalMin: 60}
}

func u5Unavailable(version string) *model.UpdateInfo {
	info := u5Info(version)
	info.Available = false
	return info
}

func u5Stored(info *model.UpdateInfo) func(m *Model) {
	return func(m *Model) {
		m.state.UI.UpdateInfo = info
		m.state.UI.IsVersionOutdated = info.Available
		m.state.UI.LatestVersion = charStr(info.LatestVersion)
	}
}

func u5Shown(info *model.UpdateInfo) *model.UpdateInfo {
	shown := u5Before
	info.NotificationShownAt = &shown
	return info
}

func u5UpdateCheck(msg model.UpdateCheckCompletedMsg) u5Case {
	shownBefore := msg.UpdateInfo.NotificationShownAt
	return u5Case{msg: msg, check: func(m *Model) string {
		info := msg.UpdateInfo
		return fmt.Sprintf("stored info is the message's pointer: %t\nlatest version points into the message: %t\n"+
			"message notification stamp: set %t, the one it came with %t\n",
			m.state.UI.UpdateInfo == info, m.state.UI.LatestVersion == &info.LatestVersion,
			info.NotificationShownAt != nil, info.NotificationShownAt == shownBefore && shownBefore != nil)
	}}
}

func u5Named(name string, setup func(m *Model), c u5Case) u5Case {
	c.name = name
	c.setup = setup
	return c
}

func TestChar_U5_UpdateCheckCompleted(t *testing.T) {
	older := u5Stored(u5Shown(u5Info("v1.5.0")))
	completed := func(info *model.UpdateInfo) u5Case {
		return u5UpdateCheck(model.UpdateCheckCompletedMsg{UpdateInfo: info})
	}
	cases := []u5Case{
		{name: "error: logged, nothing else", setup: older, msg: model.UpdateCheckCompletedMsg{UpdateInfo: u5Info("v2.0.0"), Error: errors.New("github down")}},
		{name: "no info: nothing", setup: older, msg: model.UpdateCheckCompletedMsg{}},
		u5Named("not available: stored, not outdated, latest version kept", older, completed(u5Unavailable("v2.0.0"))),
		u5Named("available, no info before: new, stamped", nil, completed(u5Info("v2.0.0"))),
		u5Named("available, an older version before: new, stamped", older, completed(u5Info("v2.0.0"))),
		u5Named("available, same version not available before: new, stamped", u5Stored(u5Unavailable("v2.0.0")), completed(u5Info("v2.0.0"))),
		u5Named("available, same version available before: not new, not stamped", u5Stored(u5Info("v2.0.0")), completed(u5Info("v2.0.0"))),
		u5Named("available, same version available and stamped before: not new, the old stamp dropped", u5Stored(u5Shown(u5Info("v2.0.0"))), completed(u5Info("v2.0.0"))),
		u5Named("available and new, the message already stamped: the stamp kept", older, completed(u5Shown(u5Info("v2.0.0")))),
		u5Named("available, after a context switch: applied all the same", u4RaisedEpoch, completed(u5Info("v2.0.0"))),
	}
	compareWithGolden(t, "char_u5_update_check_completed", u5Run(t, cases))
}

func u5Upgrading(m *Model) {
	m.statusService.Set("old status")
	m.state.Mode = model.ModeUpgrade
	m.state.Modals.UpgradeLoading = true
	m.state.Modals.UpgradeError = charStr("old upgrade error")
}

func TestChar_U5_Upgrade(t *testing.T) {
	progress := model.UpgradeProgressMsg{Stage: "downloading", Message: "Downloading v2.0.0"}
	failed := model.UpgradeCompletedMsg{Error: errors.New("checksum mismatch")}
	cases := []u5Case{
		{name: "progress: status set", setup: u5Upgrading, msg: progress},
		{name: "progress, after a context switch: applied all the same", setup: u4All(u5Upgrading, u4RaisedEpoch), msg: progress},
		{name: "completed: success mode, loading off, old error kept", setup: u5Upgrading, msg: model.UpgradeCompletedMsg{Success: true}},
		{name: "failed: error mode with the error text, loading off", setup: u5Upgrading, msg: failed},
		{name: "failed, after a context switch: applied all the same", setup: u4All(u5Upgrading, u4RaisedEpoch), msg: failed},
	}
	compareWithGolden(t, "char_u5_upgrade", u5Run(t, cases))
}

func u5ChangelogLoading(m *Model) { m.state.Modals.ChangelogLoading = true }

func TestChar_U5_ChangelogLoaded(t *testing.T) {
	failed := model.ChangelogLoadedMsg{Error: errors.New("rate limited")}
	cases := []u5Case{
		{name: "error: loading off, the status message runs", setup: u5ChangelogLoading, msg: failed, exec: true},
		{name: "error, after a context switch: applied all the same", setup: u4All(u5ChangelogLoading, u4RaisedEpoch), msg: failed, exec: true},
		{name: "loaded: loading off, the pager command (not run)", setup: u5ChangelogLoading,
			msg: model.ChangelogLoadedMsg{Content: "## v2.0.0\n\n- new things\n"}},
	}
	compareWithGolden(t, "char_u5_changelog_loaded", u5Run(t, cases))
}

func TestChar_U5_PaneRefreshInFlight(t *testing.T) {
	due := model.PaneRefreshDueMsg{SwitchEpoch: 2, LoadSeq: 7}
	cases := []u5Case{
		{name: "events loading only, refresh off: nothing", setup: u4All(u5Pane, u5Loading, u5RefreshOff), msg: due},
		{name: "details loading only, refresh off: nothing", setup: u4All(u5Pane, u5DetailsLoading, u5RefreshOff), msg: due},
	}
	compareWithGolden(t, "char_u5_pane_refresh_in_flight", u5Run(t, cases))
}

func TestChar_U5_ResourceActionsStableSort(t *testing.T) {
	var actions []string
	for _, name := range []string{"zeta", "eta", "theta", "delta", "gamma", "beta", "alpha", "iota", "kappa", "lambda"} {
		actions = append(actions, strings.ToUpper(name), name, strings.ToUpper(name[:1])+name[1:])
	}
	cases := []u5Case{{name: "30 actions with case-only ties: the input order kept within each tie", setup: u5ActionModal,
		msg: model.ResourceActionsLoadedMsg{Target: u5ActionTarget("web"), Actions: actions, SwitchEpoch: 2}}}
	compareWithGolden(t, "char_u5_resource_actions_stable_sort", u5Run(t, cases))
}
