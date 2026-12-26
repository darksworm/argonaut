package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

type u4Case struct {
	name  string
	setup func(m *Model)
	msg   tea.Msg
	exec  bool
	run   []int
}

func u4API(t *testing.T) (*model.Server, *charAPILog) {
	t.Helper()
	srv, apiLog := charAPI(t)
	for _, name := range []string{"web", "api", "worker", "ghost"} {
		apiLog.answer("GET /api/v1/applications/"+name+"/resource-tree", http.StatusOK, `{"nodes":[]}`)
		apiLog.answer("GET /api/v1/applications/"+name, http.StatusOK, `{"metadata":{"name":"`+name+`"}}`)
	}
	apiLog.answer("DELETE /api/v1/applications/web", http.StatusOK, `{}`)
	return &model.Server{BaseURL: srv.URL, Token: "char-token"}, apiLog
}

func u4Run(t *testing.T, cases []u4Case) string {
	t.Helper()
	withRealPalette(t)
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range cases {
		server, apiLog := u4API(t)
		w := &u3Watchers{}
		m := u2Model()
		m.state.Server = server
		w.install(m)
		t.Cleanup(func() { m.cleanupTreeWatchers() })
		if c.setup != nil {
			c.setup(m)
		}
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		r := charStepResult{head: charMsgHead(c.msg), before: charDump(m), m: m}
		r.next, r.cmd = m.Update(c.msg)
		b.WriteString(charBlock(t, r, u4CmdResult(t, r.cmd, c)))
		b.WriteString(w.String())
		b.WriteString(u4Requests(apiLog))
		b.WriteString(u2LogLines(logs, "app-delete"))
		b.WriteString("\n")
	}
	return b.String()
}

func u4CmdResult(t *testing.T, cmd tea.Cmd, c u4Case) string {
	t.Helper()
	if cmd == nil || (c.run == nil && !c.exec) {
		return charCmd(t, cmd, false)
	}
	if c.run == nil {
		var b strings.Builder
		u4RunCmd(t, cmd, &b)
		return "ran\n" + strings.TrimSuffix(b.String(), "\n")
	}
	batch, ok := charRunWithTimeout(t, cmd).(tea.BatchMsg)
	if !ok {
		t.Fatalf("%s: the command is not a batch", c.name)
	}
	results := make([]string, 0, len(c.run))
	for _, i := range c.run {
		var b strings.Builder
		u4RunCmd(t, batch[i], &b)
		results = append(results, b.String())
	}
	sort.Strings(results)
	head := fmt.Sprintf("batch of %d commands, ran %v, results sorted\n", len(batch), c.run)
	return strings.TrimSuffix(head+strings.Join(results, ""), "\n")
}

func u4RunCmd(t *testing.T, cmd tea.Cmd, b *strings.Builder) {
	t.Helper()
	msg := charRunWithTimeout(t, cmd)
	switch x := msg.(type) {
	case tea.BatchMsg:
		fmt.Fprintf(b, "  -> tea.BatchMsg of %d\n", len(x))
		for _, c := range x {
			u4RunCmd(t, c, b)
		}
	case model.ResourceTreeLoadedMsg:
		fmt.Fprintf(b, "  loaded app=%q namespace=%q health=%q sync=%q tree=%s resources=%q epoch=%d\n",
			x.AppName, x.AppNamespace, x.Health, x.Sync, x.TreeJSON, x.ResourcesJSON, x.SwitchEpoch)
	default:
		b.WriteString(charIndent(strings.TrimPrefix(charMsgHead(msg), "== ")))
	}
}

func u4Requests(apiLog *charAPILog) string {
	lines := strings.Split(strings.TrimSuffix(apiLog.String(), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return "requests: none\n"
	}
	sort.Strings(lines)
	return "requests, sorted:\n" + charIndent(strings.Join(lines, "\n"))
}

func u4Mode(mode model.Mode) func(m *Model) {
	return func(m *Model) { m.state.Mode = mode }
}

func u4All(setups ...func(m *Model)) func(m *Model) {
	return func(m *Model) {
		for _, s := range setups {
			if s != nil {
				s(m)
			}
		}
	}
}

func u4RaisedEpoch(m *Model) { m.switchEpoch = 5 }

func u4Cursor(i int) func(m *Model) {
	return func(m *Model) { m.state.Navigation.SelectedIdx = i }
}

func u4Select(names ...string) func(m *Model) {
	return func(m *Model) {
		m.state.Selections.SelectedApps = model.NewStringSet()
		for _, n := range names {
			m.state.Selections.SelectedApps[charCheckKey(n)] = true
		}
	}
}

func u4Unselect(names ...string) func(m *Model) {
	return func(m *Model) {
		for _, n := range names {
			m.state.Selections.SelectedApps[charCheckKey(n)] = false
		}
	}
}

func u4TreeView(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
	m.treeView = treeview.NewTreeView(100, 30)
	webNs := "web"
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "roll-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Rollout", Name: "web-rollout", Namespace: &webNs},
		{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "web-svc", Namespace: &webNs},
	}})
	m.treeView.SetSelectedIndex(1)
	m.treeView.ToggleSelection()
	m.treeView.SetSelectedIndex(2)
	m.treeView.ToggleSelection()
}

func u4NoTreeView(m *Model) { m.treeView = nil }

func u4ConfirmSync(m *Model) {
	m.state.Mode = model.ModeConfirmSync
	m.state.Modals.ConfirmTarget = charStr("web")
	m.state.Modals.ConfirmTargetNamespace = charStr("team-b")
	m.state.Modals.ConfirmSyncLoading = true
}

func u4WatchOn(m *Model) { m.state.Modals.ConfirmSyncWatch = true }

func u4WatchOff(m *Model) { m.state.Modals.ConfirmSyncWatch = false }

func u4SyncDone(app string, ns *string, success bool, epoch int) model.SyncCompletedMsg {
	return model.SyncCompletedMsg{AppName: app, AppNamespace: ns, Success: success, SwitchEpoch: epoch}
}

func TestChar_U4_SyncCompleted(t *testing.T) {
	teamB, teamA := charStr("team-b"), charStr("team-a")
	inModal := func(watch func(m *Model)) func(m *Model) { return u4All(u4ConfirmSync, watch) }
	outOfModal := func(watch func(m *Model)) func(m *Model) {
		return u4All(u4ConfirmSync, watch, u4Mode(model.ModeSearch))
	}
	cases := []u4Case{
		{name: "stale epoch: dropped", setup: inModal(u4WatchOn), msg: u4SyncDone("web", teamB, true, 1)},
		{name: "failure, watch off, confirm-sync mode: cancelled, modal closed", setup: inModal(u4WatchOff), msg: u4SyncDone("web", teamB, false, 2)},
		{name: "failure, watch on, confirm-sync mode: cancelled, mode kept", setup: inModal(u4WatchOn), msg: u4SyncDone("web", teamB, false, 2)},
		{name: "failure, watch off, search mode: mode kept", setup: outOfModal(u4WatchOff), msg: u4SyncDone("web", teamB, false, 2)},
		{name: "success, watch off, confirm-sync mode: modal closed, namespace kept", setup: inModal(u4WatchOff), msg: u4SyncDone("web", teamB, true, 2)},
		{name: "success, watch off, search mode: mode kept", setup: outOfModal(u4WatchOff), msg: u4SyncDone("web", teamB, true, 2)},
		{name: "success, watch on, confirm-sync mode: modal closed, tree of web in team-b", setup: inModal(u4WatchOn), msg: u4SyncDone("web", teamB, true, 2), run: []int{}},
		{name: "success, watch on, search mode: mode kept, tree opens", setup: outOfModal(u4WatchOn), msg: u4SyncDone("web", teamB, true, 2), run: []int{}},
		{name: "success, watch on: tree of web in team-a (first listed)", setup: inModal(u4WatchOn), msg: u4SyncDone("web", teamA, true, 2), run: []int{}},
	}
	compareWithGolden(t, "char_u4_sync_completed", u4Run(t, cases))
}

func TestChar_U4_AppDeleteRequest(t *testing.T) {
	cases := []u4Case{
		{name: "cascade, foreground, web in team-b: loading, the delete runs", setup: u4DeleteModal,
			msg: model.AppDeleteRequestMsg{AppName: "web", AppNamespace: charStr("team-b"), Cascade: true, PropagationPolicy: "foreground"}, exec: true},
		{name: "no cascade, background, no namespace", setup: u4DeleteModal,
			msg: model.AppDeleteRequestMsg{AppName: "web", PropagationPolicy: "background"}, exec: true},
	}
	compareWithGolden(t, "char_u4_app_delete_request", u4Run(t, cases))
}

func u4DeleteModal(m *Model) {
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = charStr("api")
	m.state.Modals.DeleteAppNamespace = charStr("argocd")
	m.state.Modals.DeleteConfirmationKey = "y"
	m.state.Modals.DeleteError = charStr("old error")
	m.state.Modals.DeleteCascade = true
	m.state.Modals.DeletePropagationPolicy = "foreground"
}

func u4Index(apps []model.App) func(m *Model) {
	return func(m *Model) { m.state.Index = model.BuildAppIndex(apps) }
}

func u4NoIndex(m *Model) { m.state.Index = nil }

func u4Reversed() []model.App {
	apps := charApps()
	for i, j := 0, len(apps)-1; i < j; i, j = i+1, j-1 {
		apps[i], apps[j] = apps[j], apps[i]
	}
	return apps
}

func u4OnlyApi(m *Model) {
	m.state.Apps = charApps()[1:2]
	m.state.Index = model.BuildAppIndex(m.state.Apps)
}

func TestChar_U4_AppDeleteSuccess(t *testing.T) {
	del := func(name, appNamespace string) model.AppDeleteSuccessMsg {
		return model.AppDeleteSuccessMsg{AppName: name, AppNamespace: charStr(appNamespace), SwitchEpoch: 2}
	}
	outOfRange := []model.App{{Name: "x"}, {Name: "x"}, {Name: "x"}, {Name: "x"}, {Name: "api"}}
	cases := []u4Case{
		{name: "stale epoch: dropped", setup: u4All(u4DeleteModal, u4Cursor(1)), msg: model.AppDeleteSuccessMsg{AppName: "api", SwitchEpoch: 1}},
		{name: "index fresh, api, cursor in the middle: removed, cursor kept", setup: u4All(u4DeleteModal, u4Cursor(1)), msg: del("api", "argocd")},
		{name: "index fresh, worker, cursor at the end: removed, cursor clamped", setup: u4All(u4DeleteModal, u4Cursor(3)), msg: del("worker", "argocd")},
		{name: "index stale (points at worker): linear scan removes api", setup: u4All(u4DeleteModal, u4Cursor(1), u4Index(u4Reversed())), msg: del("api", "argocd")},
		{name: "index stale (out of range): linear scan removes api", setup: u4All(u4DeleteModal, u4Cursor(1), u4Index(outOfRange)), msg: del("api", "argocd")},
		{name: "index without the name: linear scan removes worker", setup: u4All(u4DeleteModal, u4Cursor(0), u4Index(charApps()[:2])), msg: del("worker", "argocd")},
		{name: "no index: linear scan removes api", setup: u4All(u4DeleteModal, u4Cursor(1), u4NoIndex), msg: del("api", "argocd")},
		{name: "index fresh, name not in the list: nothing removed, cursor at the end kept", setup: u4All(u4DeleteModal, u4Cursor(3)), msg: del("ghost", "argocd")},
		{name: "no index, name not in the list: nothing removed", setup: u4All(u4DeleteModal, u4NoIndex), msg: del("ghost", "argocd")},
		{name: "same name, index fresh: the last web (team-b) is removed", setup: u4All(u4DeleteModal, u4Cursor(0)), msg: del("web", "team-b")},
		{name: "same name, no index: the first web (team-a) is removed", setup: u4All(u4DeleteModal, u4Cursor(0), u4NoIndex), msg: del("web", "team-a")},
		{name: "last app removed: empty list, cursor not moved below 0", setup: u4All(u4DeleteModal, u4OnlyApi, u4Cursor(0)), msg: del("api", "argocd")},
		{name: "search mode: mode reset to normal all the same", setup: u4All(u4DeleteModal, u4Mode(model.ModeSearch)), msg: del("api", "argocd")},
	}
	compareWithGolden(t, "char_u4_app_delete_success", u4Run(t, cases))
}

func u4ResourceModals(m *Model) {
	m.state.Modals.ResourceDeleteAppName = charStr("web")
	m.state.Modals.ResourceDeleteAppNamespace = charStr("team-b")
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{{AppName: "web", Kind: "Service", Namespace: "web", Name: "web-svc", Version: "v1"}}
	m.state.Modals.ResourceDeleteConfirmationKey = "y"
	m.state.Modals.ResourceDeleteError = charStr("old delete error")
	m.state.Modals.ResourceDeleteLoading = true
	m.state.Modals.ResourceSyncAppName = charStr("web")
	m.state.Modals.ResourceSyncTargets = []model.ResourceSyncTarget{{AppName: "web", Kind: "Service", Namespace: "web", Name: "web-svc"}}
	m.state.Modals.ResourceSyncError = charStr("old sync error")
	m.state.Modals.ResourceSyncLoading = true
}

func TestChar_U4_Errors(t *testing.T) {
	appModal := u4All(u4DeleteModal, func(m *Model) { m.state.Modals.DeleteLoading = true; m.state.Modals.DeleteError = nil })
	resDelete := u4All(u4ResourceModals, u4Mode(model.ModeConfirmResourceDelete))
	resSync := u4All(u4ResourceModals, u4Mode(model.ModeConfirmResourceSync))
	appErr := model.AppDeleteErrorMsg{AppName: "api", Error: "forbidden"}
	resDeleteErr := model.ResourceDeleteErrorMsg{Error: "conflict"}
	resSyncErr := model.ResourceSyncErrorMsg{Error: "timeout"}
	cases := []u4Case{
		{name: "app delete error: modal kept with the error", setup: appModal, msg: appErr},
		{name: "app delete error after a context switch: applied all the same", setup: u4All(appModal, u4RaisedEpoch), msg: appErr},
		{name: "resource delete error: modal kept with the error", setup: resDelete, msg: resDeleteErr},
		{name: "resource delete error after a context switch: applied all the same", setup: u4All(resDelete, u4RaisedEpoch), msg: resDeleteErr},
		{name: "resource sync error: modal kept with the error", setup: resSync, msg: resSyncErr},
		{name: "resource sync error after a context switch: applied all the same", setup: u4All(resSync, u4RaisedEpoch), msg: resSyncErr},
	}
	compareWithGolden(t, "char_u4_errors", u4Run(t, cases))
}

func u4ResourceCases(mode model.Mode, msg func(names ...string) tea.Msg) []u4Case {
	base := u4All(u4ResourceModals, u4Mode(mode), u4TreeView)
	return []u4Case{
		{name: "tree view, 1 app (web): selection cleared, web of the open tree reloads (batch of 1 is the load)", setup: base, msg: msg("web"), exec: true},
		{name: "tree view, 2 apps, one not in the list: api and a bare ghost reload", setup: base, msg: msg("api", "ghost"), exec: true},
		{name: "tree view, 0 apps: no reload", setup: base, msg: msg()},
		{name: "tree view without a tree view model: modal reset, reload", setup: u4All(base, u4NoTreeView), msg: msg("worker"), exec: true},
		{name: "apps view, 1 app: no reload, the tree selection is cleared all the same", setup: u4All(base, func(m *Model) { m.state.Navigation.View = model.ViewApps }), msg: msg("web")},
		{name: "search mode: mode reset to normal", setup: u4All(base, u4Mode(model.ModeSearch)), msg: msg()},
	}
}

func TestChar_U4_ResourceDeleteSuccess(t *testing.T) {
	msg := func(names ...string) tea.Msg { return model.ResourceDeleteSuccessMsg{Count: 2, AppNames: names} }
	cases := u4ResourceCases(model.ModeConfirmResourceDelete, msg)
	cases = append(cases, u4Case{name: "after a context switch: applied all the same, the load carries the new epoch",
		setup: u4All(u4ResourceModals, u4Mode(model.ModeConfirmResourceDelete), u4TreeView, u4RaisedEpoch), msg: msg("api"), exec: true})
	compareWithGolden(t, "char_u4_resource_delete_success", u4Run(t, cases))
}

func TestChar_U4_ResourceSyncSuccess(t *testing.T) {
	msg := func(names ...string) tea.Msg {
		return model.ResourceSyncSuccessMsg{Count: 3, AppNames: names, SwitchEpoch: 2}
	}
	cases := u4ResourceCases(model.ModeConfirmResourceSync, msg)
	cases = append(cases, u4Case{name: "stale epoch: dropped",
		setup: u4All(u4ResourceModals, u4Mode(model.ModeConfirmResourceSync), u4TreeView),
		msg:   model.ResourceSyncSuccessMsg{Count: 3, AppNames: []string{"web"}, SwitchEpoch: 1}})
	compareWithGolden(t, "char_u4_resource_sync_success", u4Run(t, cases))
}

func u4Terminate(m *Model) {
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "web", AppNamespace: charStr("team-b")}}, Loading: true, Error: "old"}
}

func TestChar_U4_TerminateCompleted(t *testing.T) {
	failed := func(app string, epoch int) model.TerminateCompletedMsg {
		target := model.AppActionTarget{AppName: app, AppNamespace: charStr("team-b")}
		return model.TerminateCompletedMsg{Targets: []model.AppActionTarget{target}, SwitchEpoch: epoch,
			Failed: []model.TerminateFailure{{Target: target, Reason: "no operation"}}}
	}
	done := func(app string, epoch int) model.TerminateCompletedMsg {
		return model.TerminateCompletedMsg{Targets: []model.AppActionTarget{{AppName: app, AppNamespace: charStr("team-b")}}, SwitchEpoch: epoch}
	}
	cases := []u4Case{
		{name: "error, modal waits on web: error shown, loading cleared", setup: u4Terminate, msg: failed("web", 2)},
		{name: "error for another app: status only", setup: u4Terminate, msg: failed("api", 2)},
		{name: "error, stale epoch: status only", setup: u4Terminate, msg: failed("web", 1)},
		{name: "error, no modal: status only", msg: failed("web", 2)},
		{name: "success, modal waits on web: modal closed", setup: u4Terminate, msg: done("web", 2)},
		{name: "success for another app: status only", setup: u4Terminate, msg: done("api", 2)},
		{name: "success, stale epoch: status only, modal kept", setup: u4Terminate, msg: done("web", 1)},
		{name: "success, no modal: status only", msg: done("web", 2)},
	}
	compareWithGolden(t, "char_u4_terminate_completed", u4Run(t, cases))
}

func TestChar_U4_MultiSyncCompleted(t *testing.T) {
	ok := model.MultiSyncCompletedMsg{AppCount: 2, Success: true, SwitchEpoch: 2}
	failed := model.MultiSyncCompletedMsg{AppCount: 2, SwitchEpoch: 2}
	modal := func(setups ...func(m *Model)) func(m *Model) {
		return u4All(append([]func(m *Model){u4ConfirmSync}, setups...)...)
	}
	two := u4Select("web", "api")
	cases := []u4Case{
		{name: "stale epoch: dropped", setup: modal(u4WatchOn, two), msg: model.MultiSyncCompletedMsg{AppCount: 2, Success: true, SwitchEpoch: 1}},
		{name: "failure, confirm-sync mode: no status, selections kept, modal closed", setup: modal(u4WatchOn, two), msg: failed},
		{name: "failure, search mode: mode kept", setup: modal(u4WatchOn, two, u4Mode(model.ModeSearch)), msg: failed},
		{name: "success, watch off, 2 selected: selections cleared, modal closed", setup: modal(u4WatchOff, two), msg: ok},
		{name: "success, watch on, 1 selected: no multi tree", setup: modal(u4WatchOn, u4Select("api")), msg: ok},
		{name: "success, watch on, 2 selected (web, api): multi tree, first web, loads run", setup: modal(u4WatchOn, two), msg: ok, run: []int{0, 2}},
		{name: "success, watch on, 2 selected, search mode: multi tree, mode kept", setup: modal(u4WatchOn, two, u4Mode(model.ModeSearch)), msg: ok, run: []int{0, 2}},
		{name: "success, watch on, 2 selected, one not in the list: bare ghost loads", setup: modal(u4WatchOn, u4Select("worker", "ghost")), msg: ok, run: []int{0, 2}},
		{name: "success, watch on, 2 in the set, 1 selected: multi tree of 1 app", setup: modal(u4WatchOn, u4Select("api"), u4Unselect("worker")), msg: ok, run: []int{0}},
		{name: "success, watch on, 2 in the set, none selected: no multi tree", setup: modal(u4WatchOn, u4Select(), u4Unselect("api", "worker")), msg: ok},
		{name: "success, watch on, tree without a tree view model: a new one", setup: modal(u4WatchOn, two, u4TreeView, u4NoTreeView), msg: ok, run: []int{0, 2}},
	}
	compareWithGolden(t, "char_u4_multi_sync_completed", u4Run(t, cases))
}

func u4Flash(m *Model) {
	m.state.UI.RefreshFlashApps = map[string]bool{"worker": true}
}

func TestChar_U4_RefreshCompleted(t *testing.T) {
	ok := model.RefreshCompletedMsg{AppName: "api", Success: true}
	hard := model.RefreshCompletedMsg{AppName: "api", Success: true, Hard: true}
	okShown := model.RefreshCompletedMsg{AppName: "web", AppNamespace: charStr("team-b"), Success: true}
	hardShown := model.RefreshCompletedMsg{AppName: "web", AppNamespace: charStr("team-b"), Success: true, Hard: true}
	cases := []u4Case{
		{name: "failure: nothing", msg: model.RefreshCompletedMsg{AppName: "api", Error: fmt.Errorf("boom")}},
		{name: "failure in the tree view: nothing", setup: u4TreeView, msg: model.RefreshCompletedMsg{AppName: "api"}},
		{name: "success, apps view, no flash map: map made, tick set", msg: ok},
		{name: "hard, apps view, existing flash map: app added", setup: u4Flash, msg: hard},
		{name: "success, tree view: tree flash, apps map untouched", setup: u4All(u4TreeView, u4Flash), msg: okShown},
		{name: "hard, tree view without a tree view model", setup: u4All(u4TreeView, u4NoTreeView), msg: hardShown},
		{name: "after a context switch: applied all the same", setup: u4RaisedEpoch, msg: ok},
	}
	compareWithGolden(t, "char_u4_refresh_completed", u4Run(t, cases))
}

func u4FlashApi(m *Model) {
	m.state.UI.RefreshFlashApps = map[string]bool{"api": true}
}

func TestChar_U4_MultiRefreshCompleted(t *testing.T) {
	ok := model.MultiRefreshCompletedMsg{AppCount: 3, Success: true}
	hard := model.MultiRefreshCompletedMsg{AppCount: 2, Success: true, Hard: true}
	selected := u4All(u4Select("web", "worker"), u4Unselect("api"))
	cases := []u4Case{
		{name: "failure: nothing", setup: selected, msg: model.MultiRefreshCompletedMsg{AppCount: 3}},
		{name: "success, no flash map: selected apps flash, unselected not", setup: selected, msg: ok},
		{name: "hard, existing flash map of an unselected app: selected apps added, the old entry kept", setup: u4All(selected, u4FlashApi), msg: hard},
		{name: "success, no selection: empty map made", msg: ok},
		{name: "success, tree view: apps map only, no tree flash", setup: u4All(selected, u4TreeView), msg: ok},
		{name: "after a context switch: applied all the same", setup: u4All(selected, u4RaisedEpoch), msg: ok},
	}
	compareWithGolden(t, "char_u4_multi_refresh_completed", u4Run(t, cases))
}

func u4Flashing(m *Model) {
	m.state.UI.RefreshFlashApps = map[string]bool{"api": true}
	m.state.UI.RefreshFlashTree = true
	m.treeView.SetFlashAll(true)
}

func TestChar_U4_ClearRefreshFlash(t *testing.T) {
	cases := []u4Case{
		{name: "with a tree view model: all flash cleared", setup: u4All(u4TreeView, u4Flashing), msg: model.ClearRefreshFlashMsg{}},
		{name: "without a tree view model", setup: u4All(u4TreeView, u4Flashing, u4NoTreeView), msg: model.ClearRefreshFlashMsg{}},
	}
	compareWithGolden(t, "char_u4_clear_refresh_flash", u4Run(t, cases))
}

func TestChar_U4_MultiDeleteCompleted(t *testing.T) {
	ok := model.MultiDeleteCompletedMsg{AppCount: 2, Success: true}
	failed := model.MultiDeleteCompletedMsg{AppCount: 2}
	modal := u4All(u4DeleteModal, func(m *Model) { m.state.Modals.DeleteLoading = true }, u4Select("web", "api"))
	cases := []u4Case{
		{name: "success, confirm-delete mode: selections cleared, modal closed", setup: u4All(modal, u4Cursor(1)), msg: ok},
		{name: "failure, confirm-delete mode: no status, selections kept, modal closed", setup: u4All(modal, u4Cursor(1)), msg: failed},
		{name: "success, search mode: mode kept", setup: u4All(modal, u4Mode(model.ModeSearch)), msg: ok},
		{name: "cursor beyond the list: clamped to the last row", setup: u4All(modal, u4Cursor(6)), msg: ok},
		{name: "cursor at the last row: kept", setup: u4All(modal, u4Cursor(3)), msg: ok},
		{name: "empty list: cursor not moved below 0", setup: u4All(modal, u4Cursor(0), func(m *Model) { m.state.Apps = nil; m.state.Index = nil }), msg: failed},
		{name: "after a context switch: applied all the same", setup: u4All(modal, u4RaisedEpoch), msg: ok},
	}
	compareWithGolden(t, "char_u4_multi_delete_completed", u4Run(t, cases))
}

func u4ScrolledTree(m *Model) {
	m.treeNav.SetItemCount(50)
	m.treeNav.SetViewportHeight(10)
	m.treeNav.SetCursor(30)
}

func TestChar_U4_TreeScrollOnOpen(t *testing.T) {
	ok := model.MultiSyncCompletedMsg{AppCount: 2, Success: true, SwitchEpoch: 2}
	syncOK := u4SyncDone("web", charStr("team-b"), true, 2)
	cases := []struct {
		name  string
		setup func(m *Model)
		msg   tea.Msg
	}{
		{"multi sync, watch on, 2 selected: the multi tree resets the scroll", u4All(u4ConfirmSync, u4WatchOn, u4Select("web", "api")), ok},
		{"multi sync, watch off: the scroll is kept", u4All(u4ConfirmSync, u4WatchOff, u4Select("web", "api")), ok},
		{"multi sync, watch on, 1 selected: the scroll is kept", u4All(u4ConfirmSync, u4WatchOn, u4Select("api")), ok},
		{"sync, watch on: the tree of web resets the scroll", u4All(u4ConfirmSync, u4WatchOn), syncOK},
		{"sync, watch off: the scroll is kept", u4All(u4ConfirmSync, u4WatchOff), syncOK},
	}
	var b strings.Builder
	for _, c := range cases {
		server, _ := u4API(t)
		m := u2Model()
		m.state.Server = server
		t.Cleanup(func() { m.cleanupTreeWatchers() })
		u4ScrolledTree(m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		fmt.Fprintf(&b, "before: tree cursor %d, scroll offset %d\n", m.treeNav.Cursor(), m.treeNav.ScrollOffset())
		m.Update(c.msg)
		fmt.Fprintf(&b, "after: tree cursor %d, scroll offset %d\n\n", m.treeNav.Cursor(), m.treeNav.ScrollOffset())
	}
	compareWithGolden(t, "char_u4_tree_scroll_on_open", b.String())
}
