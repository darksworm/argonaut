package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func u2Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Server = &model.Server{BaseURL: "http://127.0.0.1:1"}
	m.switchEpoch = 2
	m.watchStartSequence = 3
	m.watchGeneration = 4
	return m
}

type u2Case struct {
	name  string
	setup func(m *Model)
	msg   tea.Msg
	outer bool
	run   []int
}

func u2Run(t *testing.T, start func() *Model, cases []u2Case, components ...string) string {
	t.Helper()
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range cases {
		m := start()
		if c.setup != nil {
			c.setup(m)
		}
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		r := charStepResult{head: u2Head(c.msg), before: charDump(m), m: m}
		r.next, r.cmd = m.Update(c.msg)
		b.WriteString(charBlock(t, r, u2CmdResult(t, r.cmd, c)))
		b.WriteString(u2LogLines(logs, components...))
		b.WriteString("\n")
	}
	return b.String()
}

func u2Head(msg tea.Msg) string {
	if tl, ok := msg.(model.ResourceTreeLoadedMsg); ok {
		return fmt.Sprintf("== msg model.ResourceTreeLoadedMsg app=%q namespace=%q health=%q sync=%q epoch=%d\n  tree=%q\n  resources=%q\n",
			tl.AppName, tl.AppNamespace, tl.Health, tl.Sync, tl.SwitchEpoch, tl.TreeJSON, tl.ResourcesJSON)
	}
	return charMsgHead(msg)
}

func u2CmdResult(t *testing.T, cmd tea.Cmd, c u2Case) string {
	t.Helper()
	if cmd == nil || !c.outer {
		return charCmd(t, cmd, false)
	}
	msg := charRunWithTimeout(t, cmd)
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return "ran, not a batch\n" + strings.TrimSuffix(charIndent(strings.TrimPrefix(charMsgHead(msg), "== ")), "\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "batch of %d commands, ran %v", len(batch), c.run)
	for _, i := range c.run {
		fmt.Fprintf(&b, "\n  [%d]\n", i)
		charRunCmd(t, batch[i], &b)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func u2LogLines(l *h1LogBuffer, components ...string) string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		for _, c := range components {
			if strings.Contains(line, "component="+c) {
				out = append(out, line)
				break
			}
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

func u2Wait(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the forwarder did not stop within 5s")
	}
}

func u2Recv(t *testing.T, ch <-chan services.ArgoApiEvent) services.ArgoApiEvent {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event reached the watch channel within 5s")
		return services.ArgoApiEvent{}
	}
}

func u2StopOnCleanup(t *testing.T, m *Model) {
	t.Helper()
	done := m.watchDone
	t.Cleanup(func() {
		m.cleanupAppWatcher()
		u2Wait(t, done)
	})
}

func TestChar_U2_WatchStartedStale(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	staleCleanups, currentCleanups := 0, 0
	for _, c := range []struct {
		name    string
		cleanup func()
	}{
		{"stale start with a cleanup: the cleanup runs, nothing else changes", func() { staleCleanups++ }},
		{"stale start without a cleanup: dropped", nil},
	} {
		m := u2Model()
		m.appWatchCleanup = func() { currentCleanups++ }
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		msg := watchStartedMsg{eventChan: make(chan services.ArgoApiEvent), cleanup: c.cleanup,
			generation: 9, scopeProjects: []string{"shop"}, startSequenceNum: 2}
		b.WriteString(charStep(t, m, msg))
		b.WriteString(u2LogLines(logs, "watch"))
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "stale cleanup calls: %d\ncurrent watch cleanup calls: %d\n", staleCleanups, currentCleanups)
	compareWithGolden(t, "char_u2_watch_started_stale", b.String())
}

func TestChar_U2_WatchStartedForwards(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	m := u2Model()
	oldCleanups, upstream := 0, 0
	m.appWatchCleanup = func() { oldCleanups++ }
	events := make(chan services.ArgoApiEvent)
	scope := []string{"shop", "batch"}
	logs.buf.Reset()
	b.WriteString("### current start: the old watch stops, the new one is stored\n")
	b.WriteString(charStep(t, m, watchStartedMsg{eventChan: events, cleanup: func() { upstream++ },
		generation: 5, scopeProjects: scope, startSequenceNum: 3}))
	u2StopOnCleanup(t, m)
	done := m.watchDone
	scope[0] = "changed"
	fmt.Fprintf(&b, "old watch cleanup calls: %d\n", oldCleanups)
	fmt.Fprintf(&b, "scope after the sender changed its slice: %v\n", m.watchScopeProjects)
	fmt.Fprintf(&b, "watch channel capacity: %d\n", cap(m.watchChan))

	b.WriteString("\n### 2 events reach the watch channel in order\n")
	events <- services.ArgoApiEvent{Type: "app-updated", AppName: "web", AppNamespace: charStr("team-a")}
	events <- services.ArgoApiEvent{Type: "app-deleted", AppName: "web", AppNamespace: charStr("team-b")}
	for i := 0; i < 2; i++ {
		ev := u2Recv(t, m.watchChan)
		fmt.Fprintf(&b, "event %d: %s %s/%s\n", i+1, ev.Type, *ev.AppNamespace, ev.AppName)
	}

	b.WriteString("\n### the upstream channel closes: stream ended, done closed\n")
	close(events)
	u2Wait(t, done)
	fmt.Fprintf(&b, "stream ended: %t\nupstream cleanup calls: %d\n", m.watchStreamEnded.Load(), upstream)
	b.WriteString(u2LogLines(logs, "watch"))
	compareWithGolden(t, "char_u2_watch_started_forwards", b.String())
}

func TestChar_U2_WatchStartedStop(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	for _, withUpstream := range []bool{true, false} {
		m := u2Model()
		upstream := 0
		var cleanup func()
		if withUpstream {
			cleanup = func() { upstream++ }
		}
		logs.buf.Reset()
		fmt.Fprintf(&b, "### idle forwarder, upstream cleanup set: %t\n", withUpstream)
		b.WriteString(charStep(t, m, watchStartedMsg{eventChan: make(chan services.ArgoApiEvent), cleanup: cleanup,
			generation: 5, startSequenceNum: 3}))
		u2StopOnCleanup(t, m)
		done := m.watchDone
		m.appWatchCleanup()
		u2Wait(t, done)
		fmt.Fprintf(&b, "after 1 stop: stream ended %t, upstream cleanup calls %d\n", m.watchStreamEnded.Load(), upstream)
		m.appWatchCleanup()
		fmt.Fprintf(&b, "after 2 stops: upstream cleanup calls %d\n", upstream)
		b.WriteString(u2LogLines(logs, "watch"))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_u2_watch_started_stop", b.String())
}

func TestChar_U2_WatchStartedStopWhileFull(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	m := u2Model()
	events := make(chan services.ArgoApiEvent)
	m.Update(watchStartedMsg{eventChan: events, generation: 5, startSequenceNum: 3})
	u2StopOnCleanup(t, m)
	done := m.watchDone
	for i := 1; i <= 101; i++ {
		events <- services.ArgoApiEvent{Type: "app-updated", AppName: fmt.Sprintf("app-%d", i)}
	}
	fmt.Fprintf(&b, "after 101 events: watch channel holds %d\n", len(m.watchChan))
	m.appWatchCleanup()
	u2Wait(t, done)
	fmt.Fprintf(&b, "stream ended: %t\n", m.watchStreamEnded.Load())
	var names []string
	for len(m.watchChan) > 0 {
		names = append(names, (<-m.watchChan).AppName)
	}
	fmt.Fprintf(&b, "forwarded: %d, first %s, last %s\n", len(names), names[0], names[len(names)-1])
	forwarding := 0
	var other []string
	for _, line := range strings.Split(strings.TrimSpace(logs.buf.String()), "\n") {
		if strings.Contains(line, ": forwarding event") {
			forwarding++
			continue
		}
		other = append(other, line)
	}
	fmt.Fprintf(&b, "forwarding log lines: %d\nother log lines:\n%s", forwarding, charIndent(strings.Join(other, "\n")))
	compareWithGolden(t, "char_u2_watch_started_stop_full", b.String())
}

func u2SetReconnectDelay(t *testing.T) {
	old := watchReconnectDelay
	watchReconnectDelay = time.Second
	t.Cleanup(func() { watchReconnectDelay = old })
}

func TestChar_U2_WatchEndedAndReconnect(t *testing.T) {
	u2SetReconnectDelay(t)
	cases := []u2Case{
		{name: "ended, current watch: reconnect tick", msg: watchEndedMsg{startSequenceNum: 3, switchEpoch: 2}},
		{name: "ended, stale epoch: dropped", msg: watchEndedMsg{startSequenceNum: 3, switchEpoch: 1}},
		{name: "ended, stale start sequence: dropped", msg: watchEndedMsg{startSequenceNum: 2, switchEpoch: 2}},
		{name: "reconnect, current watch: watch starts", msg: watchReconnectMsg{startSequenceNum: 3, switchEpoch: 2}},
		{name: "reconnect, stale epoch: dropped", msg: watchReconnectMsg{startSequenceNum: 3, switchEpoch: 1}},
		{name: "reconnect, stale start sequence: dropped", msg: watchReconnectMsg{startSequenceNum: 2, switchEpoch: 2}},
		{name: "reconnect, current watch, no server: no command", setup: func(m *Model) { m.state.Server = nil },
			msg: watchReconnectMsg{startSequenceNum: 3, switchEpoch: 2}},
	}
	compareWithGolden(t, "char_u2_watch_ended_reconnect", u2Run(t, u2Model, cases, "watch", "model"))
}

func u2LoadModel() *Model {
	m := u2Model()
	m.state.Apps = nil
	m.state.Index = nil
	m.state.Modals.InitialLoading = true
	m.lastResourceVersion = "7"
	return m
}

func u2WatchRunning(m *Model) {
	m.watchChan = make(chan services.ArgoApiEvent, 1)
}

func TestChar_U2_AppsLoaded(t *testing.T) {
	apps := charApps()
	loaded := model.AppsLoadedMsg{Apps: apps, ResourceVersion: "42", SwitchEpoch: 2}
	scope := func(value string) func(m *Model) {
		return func(m *Model) {
			u2WatchRunning(m)
			m.pendingDefaultViewScope = &defaultViewScope{scopeType: "project", scopeValue: value}
			m.state.Navigation.View = model.ViewProjects
			m.state.Navigation.SelectedIdx = 1
			m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{value})
		}
	}
	cases := []u2Case{
		{name: "stale epoch: dropped", msg: model.AppsLoadedMsg{Apps: apps, ResourceVersion: "42", SwitchEpoch: 1}, outer: true},
		{name: "first load, watch not running: mode and watch start in a batch", msg: loaded, outer: true, run: []int{0}},
		{name: "load with the watch running: 1 command, the mode", setup: u2WatchRunning, msg: loaded, outer: true},
		{name: "load without a resource version: the stored one stays", setup: u2WatchRunning,
			msg: model.AppsLoadedMsg{Apps: apps, SwitchEpoch: 2}, outer: true},
		{name: "initial loading modal already off", setup: func(m *Model) {
			u2WatchRunning(m)
			m.state.Modals.InitialLoading = false
		}, msg: loaded, outer: true},
		{name: "pending default_view scope the apps hold: kept, mode normal", setup: scope("shop"), msg: loaded, outer: true},
		{name: "pending default_view scope the apps do not hold: warning, view reset, mode warning",
			setup: scope("nope"), msg: loaded, outer: true},
		{name: "first load, pending scope not held: the batched mode is the warning", setup: func(m *Model) {
			m.pendingDefaultViewScope = &defaultViewScope{scopeType: "project", scopeValue: "nope"}
		}, msg: loaded, outer: true, run: []int{0}},
		{name: "config load warning pending: mode warning", setup: func(m *Model) {
			u2WatchRunning(m)
			m.state.Modals.ConfigLoadWarning = charStr("config unreadable")
		}, msg: loaded, outer: true},
		{name: "first load without a server: the watch start is nil, mode alone", setup: func(m *Model) {
			m.state.Server = nil
		}, msg: loaded, outer: true},
	}
	compareWithGolden(t, "char_u2_apps_loaded", u2Run(t, u2LoadModel, cases, "model", "watch"))
}

func u2Update(app model.App) *model.AppUpdatedMsg {
	return &model.AppUpdatedMsg{App: app}
}

func u2OpUpdate(app model.App) model.AppBatchOperation {
	return model.AppBatchOperation{Type: model.AppBatchOperationUpdate, Update: u2Update(app)}
}

func u2OpDelete(name, namespace string) model.AppBatchOperation {
	return model.AppBatchOperation{Type: model.AppBatchOperationDelete,
		Delete: &model.AppDeletedMsg{AppName: name, AppNamespace: charStr(namespace)}}
}

func u2PaneOn(namespace string) func(m *Model) {
	return func(m *Model) {
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: namespace}, LoadSeq: 5}
	}
}

func u2BatchCases() []u2Case {
	webA := charApps()[0]
	webA.Health = "Degraded"
	webB := charApps()[3]
	webB.Sync = "Synced"
	worker := charApps()[2]
	worker.Health = "Healthy"
	ops := func(gen int, list ...model.AppBatchOperation) model.AppsBatchUpdateMsg {
		return model.AppsBatchUpdateMsg{Operations: list, Generation: gen, SwitchEpoch: 2}
	}
	at := func(idx int) func(m *Model) {
		return func(m *Model) { m.state.Navigation.SelectedIdx = idx }
	}
	onlyAPI := func(m *Model) {
		m.state.Apps = charApps()[1:2]
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	}
	status := model.StatusChangeMsg{Status: "Watching"}
	return []u2Case{
		{name: "stale epoch: dropped",
			msg: model.AppsBatchUpdateMsg{Operations: []model.AppBatchOperation{u2OpUpdate(webB)}, Generation: 4, SwitchEpoch: 1}},
		{name: "ops: update of web in team-b (last listed): only that row changes", msg: ops(4, u2OpUpdate(webB))},
		{name: "ops: update of web in team-a (first listed): only that row changes", msg: ops(4, u2OpUpdate(webA))},
		{name: "ops: in order, update worker, delete api, delete an app not in the list",
			msg: ops(4, u2OpUpdate(worker), u2OpDelete("api", "argocd"), u2OpDelete("gone", "argocd"))},
		{name: "ops: nil update and nil delete are skipped", setup: at(7), msg: ops(4,
			model.AppBatchOperation{Type: model.AppBatchOperationUpdate},
			model.AppBatchOperation{Type: model.AppBatchOperationDelete})},
		{name: "ops: an update of an unknown app is appended", msg: ops(4, u2OpUpdate(model.App{Name: "new", AppNamespace: charStr("argocd")}))},
		{name: "fallback without operations: updates, then deletes", msg: model.AppsBatchUpdateMsg{
			Updates:    []model.AppUpdatedMsg{*u2Update(webA), *u2Update(worker)},
			Deletes:    []model.AppDeletedMsg{{AppName: "api", AppNamespace: charStr("argocd")}, {AppName: "gone"}},
			Generation: 4, SwitchEpoch: 2}},
		{name: "fallback: a delete that does not apply leaves the cursor", setup: at(7), msg: model.AppsBatchUpdateMsg{
			Deletes: []model.AppDeletedMsg{{AppName: "gone", AppNamespace: charStr("argocd")}}, Generation: 4, SwitchEpoch: 2}},
		{name: "delete of the last row: cursor clamped", setup: at(3), msg: ops(4, u2OpDelete("web", "team-b"))},
		{name: "delete with the cursor still in range: kept", setup: at(1), msg: ops(4, u2OpDelete("web", "team-b"))},
		{name: "update only, cursor out of range: kept", setup: at(7), msg: ops(4, u2OpUpdate(webB))},
		{name: "fallback delete of the last row: cursor clamped", setup: at(3), msg: model.AppsBatchUpdateMsg{
			Deletes: []model.AppDeletedMsg{{AppName: "web", AppNamespace: charStr("team-b")}}, Generation: 4, SwitchEpoch: 2}},
		{name: "delete of the only app: empty list, no clamp", setup: onlyAPI, msg: ops(4, u2OpDelete("api", "argocd"))},
		{name: "old generation: no consumer, no command", msg: ops(3, u2OpUpdate(webB))},
		{name: "ops, events pane on the updated app (team-a): refresh armed", setup: u2PaneOn("team-a"),
			msg: ops(4, u2OpUpdate(webB), u2OpUpdate(webA)), outer: true},
		{name: "ops, events pane on the updated app, then another app: refresh still armed", setup: u2PaneOn("team-a"),
			msg: ops(4, u2OpUpdate(webA), u2OpUpdate(worker)), outer: true},
		{name: "ops, events pane on the other same-named app: no refresh", setup: u2PaneOn("team-b"),
			msg: ops(4, u2OpUpdate(webA))},
		{name: "fallback, events pane on the updated app: refresh armed", setup: u2PaneOn("team-a"),
			msg:   model.AppsBatchUpdateMsg{Updates: []model.AppUpdatedMsg{*u2Update(webA), *u2Update(webB)}, Generation: 4, SwitchEpoch: 2},
			outer: true},
		{name: "fallback, events pane on the other same-named app: no refresh", setup: u2PaneOn("team-b"),
			msg: model.AppsBatchUpdateMsg{Updates: []model.AppUpdatedMsg{*u2Update(webA)}, Generation: 4, SwitchEpoch: 2}},
		{name: "old generation, events pane on the updated app: the refresh alone", setup: u2PaneOn("team-a"),
			msg: ops(3, u2OpUpdate(webA))},
		{name: "immediate event: re-dispatched after the consumer",
			msg: model.AppsBatchUpdateMsg{Immediate: status, Generation: 4, SwitchEpoch: 2}, outer: true, run: []int{1}},
		{name: "immediate event of an old generation: re-dispatched alone",
			msg: model.AppsBatchUpdateMsg{Immediate: status, Generation: 3, SwitchEpoch: 2}, outer: true},
		{name: "immediate event, pane touched: consumer, refresh, re-dispatch", setup: u2PaneOn("team-a"),
			msg: model.AppsBatchUpdateMsg{Operations: []model.AppBatchOperation{u2OpUpdate(webA)}, Immediate: status,
				Generation: 4, SwitchEpoch: 2}, outer: true, run: []int{2}},
	}
}

func TestChar_U2_AppsBatchUpdate(t *testing.T) {
	compareWithGolden(t, "char_u2_apps_batch_update", u2Run(t, u2Model, u2BatchCases(), "model", "watch"))
}

func TestChar_U2_StatusChange(t *testing.T) {
	loadingDiff := func(m *Model) {
		m.state.Diff = &model.DiffState{Title: "web", Content: []string{"-a", "+b"}, Loading: true}
	}
	cases := []u2Case{
		{name: "No diffs, diff loading: cleared", setup: loadingDiff, msg: model.StatusChangeMsg{Status: "No diffs"}},
		{name: "No differences, diff loading: cleared", setup: loadingDiff, msg: model.StatusChangeMsg{Status: "No differences"}},
		{name: "No diffs without a diff state", msg: model.StatusChangeMsg{Status: "No diffs"}},
		{name: "No differences without a diff state", msg: model.StatusChangeMsg{Status: "No differences"}},
		{name: "another status, diff loading: kept", setup: loadingDiff, msg: model.StatusChangeMsg{Status: "Ready"}},
	}
	compareWithGolden(t, "char_u2_status_change", u2Run(t, u2Model, cases))
}

const u2TreeJSON = `{"nodes":[{"kind":"Service","name":"web-svc","namespace":"web","version":"v1","uid":"svc-uid"}]}`

const u2ResourcesJSON = `[{"kind":"Service","name":"web-svc","namespace":"web","version":"v1","status":"OutOfSync","health":{"status":"Healthy"}}]`

func u2TreeModel() *Model {
	m := u2Model()
	m.state.Apps[0].SyncOp = &model.SyncOpSummary{Phase: "Succeeded", Revision: "aaa111"}
	m.state.Apps[3].SyncOp = &model.SyncOpSummary{Phase: "Running", Revision: "bbb222"}
	m.state.Navigation.View = model.ViewTree
	m.state.Navigation.SelectedIdx = 3
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
	m.state.UI.Sort = model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortDesc}
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeLoading = true
	off := false
	m.eventsAutoOpenOverride = &off
	return m
}

func u2Tree(name, namespace string) model.ResourceTreeLoadedMsg {
	return model.ResourceTreeLoadedMsg{AppName: name, AppNamespace: namespace, Health: "Healthy", Sync: "Synced",
		TreeJSON: []byte(u2TreeJSON), SwitchEpoch: 2}
}

func u2TreeCases() []u2Case {
	withResources := func(raw string) model.ResourceTreeLoadedMsg {
		msg := u2Tree("web", "team-b")
		msg.ResourcesJSON = []byte(raw)
		return msg
	}
	withJSON := func(raw string) model.ResourceTreeLoadedMsg {
		msg := u2Tree("web", "team-b")
		msg.TreeJSON = []byte(raw)
		return msg
	}
	stale := u2Tree("web", "team-b")
	stale.SwitchEpoch = 1
	multiApp := func(m *Model) { m.state.UI.TreeApp = nil }
	return []u2Case{
		{name: "stale epoch: dropped", msg: stale},
		{name: "no tree view: only the loading overlay clears", setup: func(m *Model) { m.treeView = nil }, msg: u2Tree("web", "team-b")},
		{name: "empty tree JSON: only the loading overlay clears", msg: withJSON("")},
		{name: "broken tree JSON: tree untouched, cursor reset, status set", msg: withJSON("{not json")},
		{name: "tree of web in team-b (the tree app)", msg: u2Tree("web", "team-b")},
		{name: "tree of web in team-a (first listed): dropped, the tree shows web in team-b", msg: u2Tree("web", "team-a")},
		{name: "no namespace: dropped, the tree shows web in team-b", msg: u2Tree("web", "")},
		{name: "no namespace, multi-app tree: no sync summary of a web in another namespace", setup: multiApp, msg: u2Tree("web", "")},
		{name: "an app not in the list: no sync summary", msg: u2Tree("gone", "argocd")},
		{name: "resource statuses valid: applied", msg: withResources(u2ResourcesJSON)},
		{name: "resource statuses broken: skipped", msg: withResources("[not json")},
	}
}

func TestChar_U2_ResourceTreeLoaded(t *testing.T) {
	compareWithGolden(t, "char_u2_resource_tree_loaded", u2Run(t, u2TreeModel, u2TreeCases(), "model", "ui"))
}

func u2PendingPane(m *Model) {
	m.state.Events = &model.EventsState{Loading: true, DetailsLoading: true, LoadSeq: 1}
}

func u2AutoOpen(on bool) func(m *Model) {
	return func(m *Model) { m.eventsAutoOpenOverride = &on }
}

func TestChar_U2_ResourceTreeLoadedPane(t *testing.T) {
	noNamespaceTreeApp := func(m *Model) {
		u2PendingPane(m)
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web"}
	}
	emptyTree := u2Tree("web", "team-b")
	emptyTree.TreeJSON = nil
	broken := u2Tree("web", "team-b")
	broken.TreeJSON = []byte("{not json")
	cases := []u2Case{
		{name: "pending pane, tree of the current single-app tree: target completed, fetches",
			setup: u2PendingPane, msg: u2Tree("web", "team-b")},
		{name: "pending pane, same-named tree of team-a: not completed", setup: u2PendingPane, msg: u2Tree("web", "team-a")},
		{name: "pending pane, other app: not completed", setup: u2PendingPane, msg: u2Tree("api", "team-b")},
		{name: "pending pane, multi-app tree: takes the app of the row under the cursor", setup: func(m *Model) {
			u2PendingPane(m)
			m.state.UI.TreeApp = nil
		}, msg: u2Tree("web", "team-b")},
		{name: "pending pane, tree app without namespace, tree without namespace: completed",
			setup: noNamespaceTreeApp, msg: u2Tree("web", "")},
		{name: "pending pane, tree app without namespace, tree of team-b: not completed",
			setup: noNamespaceTreeApp, msg: u2Tree("web", "team-b")},
		{name: "pending pane, empty tree of the current app: still completed", setup: u2PendingPane, msg: emptyTree},
		{name: "pending pane, auto-open on: completed, no second pane", setup: func(m *Model) {
			u2PendingPane(m)
			u2AutoOpen(true)(m)
		}, msg: u2Tree("web", "team-b")},
		{name: "auto-open on: the pane opens over the tree", setup: u2AutoOpen(true), msg: u2Tree("web", "team-b")},
		{name: "auto-open off: no pane", setup: u2AutoOpen(false), msg: u2Tree("web", "team-b")},
		{name: "auto-open from the config default: the pane opens", setup: func(m *Model) { m.eventsAutoOpenOverride = nil },
			msg: u2Tree("web", "team-b")},
		{name: "auto-open on, pane already open: kept", setup: func(m *Model) {
			u2AutoOpen(true)(m)
			u2PaneOn("team-b")(m)
		}, msg: u2Tree("web", "team-b")},
		{name: "auto-open on, broken tree: no rows, no pane", setup: u2AutoOpen(true), msg: broken},
		{name: "auto-open on, apps view: no pane", setup: func(m *Model) {
			u2AutoOpen(true)(m)
			m.state.Navigation.View = model.ViewApps
		}, msg: u2Tree("web", "team-b")},
	}
	compareWithGolden(t, "char_u2_resource_tree_loaded_pane", u2Run(t, u2TreeModel, cases, "model", "ui"))
}
