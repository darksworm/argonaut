package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/selection"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// h2FarFuture is a stored key time that reads as "just now".
const h2FarFuture = int64(1) << 62

// h2Model is a fresh model with the standard fixture in the apps view.
func h2Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

// h2Kubeconfig points KUBECONFIG at a file with the contexts prod and
// staging (current), so the k9s keys do not read the real one.
func h2Kubeconfig(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	cfg := "apiVersion: v1\nkind: Config\ncurrent-context: staging\n" +
		"clusters:\n- name: prod\n  cluster:\n    server: https://prod.example\n" +
		"- name: staging\n  cluster:\n    server: https://staging.example\n" +
		"users:\n- name: dev\n  user: {}\n" +
		"contexts:\n- name: prod\n  context:\n    cluster: prod\n    user: dev\n" +
		"- name: staging\n  context:\n    cluster: staging\n    user: dev\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	t.Setenv("ARGONAUT_LOG_FILE", "")
}

// h2Modals fills every modal's state at once, so a key routed to the
// wrong handler changes another modal's fields than the right one would.
func h2Modals(m *Model) {
	md := &m.state.Modals
	md.ConfirmTarget, md.ConfirmTargetNamespace = charStr("web"), charStr("team-b")
	md.RollbackAppName = charStr("web")
	m.state.Rollback = &model.RollbackState{AppName: "web", AppNamespace: charStr("team-b"), Mode: "list",
		Rows: []model.RollbackRow{{ID: 1, Revision: "aaa"}, {ID: 2, Revision: "bbb"}}}
	md.DeleteAppName, md.DeleteAppNamespace, md.DeleteConfirmationKey = charStr("api"), charStr("argocd"), "ap"
	md.ResourceDeleteAppName, md.ResourceDeleteConfirmationKey = charStr("web"), "we"
	md.ResourceDeleteTargets = []model.ResourceDeleteTarget{{AppName: "web", Kind: "Service", Namespace: "web", Name: "web-svc", Version: "v1"}}
	md.ResourceSyncAppName = charStr("web")
	md.ResourceSyncTargets = []model.ResourceSyncTarget{{AppName: "web", Kind: "Service", Namespace: "web", Name: "web-svc"}}
	md.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "worker", AppNamespace: charStr("argocd")}}}
	md.SyncPolicy = &model.SyncPolicyState{Targets: []model.AppActionTarget{{AppName: "api", AppNamespace: charStr("argocd")}}}
	md.PruneConfirm = &model.PruneConfirmState{Target: model.AppActionTarget{AppName: "api", AppNamespace: charStr("argocd")}, Step: model.PruneDialogReady}
	md.ResourceAction = &model.ResourceActionState{Target: model.ResourceActionTarget{AppName: "web",
		AppNamespace: charStr("team-b"), Kind: "Rollout", Namespace: "web", Name: "web-rollout"},
		Actions: []string{"abort", "restart"}}
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b", "c", "d"}, Offset: 1}
	m.state.CurrentError = &model.ApiError{Message: "boom", StatusCode: 500}
	md.UpgradeError, md.UpgradeLoading = charStr("upgrade failed"), true
	md.K9sError = charStr("k9s not found")
	m.k9sContextOptions = []string{"prod", "staging"}
	m.k9sPendingKind, m.k9sPendingNamespace, m.k9sPendingName = "Deployment", "api", "api"
}

// h2Route is one row of the routing table: a mode, a view and a key.
type h2Route struct {
	mode model.Mode
	view model.View
	key  string
}

// h2Routes is every mode with at least 1 key, chosen so that its own
// handler changes state that no other handler would change for that key.
// ModeHelp and ModeDefaultViewWarning have no row: open fix branches
// change what keys do there.
var h2Routes = []h2Route{
	{model.ModeSearch, model.ViewApps, "x"},
	{model.ModeSearch, model.ViewApps, "ctrl+c"},
	{model.ModeCommand, model.ViewApps, "x"},
	{model.ModeTheme, model.ViewApps, "q"},
	{model.ModeNoDiff, model.ViewApps, "x"},
	{model.ModeConfirmSync, model.ViewApps, "q"},
	{model.ModeRollback, model.ViewApps, "q"},
	{model.ModeRollback, model.ViewApps, "down"},
	{model.ModeConfirmAppDelete, model.ViewApps, "c"},
	{model.ModeConfirmResourceDelete, model.ViewTree, "c"},
	{model.ModeConfirmResourceSync, model.ViewTree, "right"},
	{model.ModeConfirmTerminate, model.ViewApps, "right"},
	{model.ModeConfirmSyncPolicy, model.ViewApps, "right"},
	{model.ModeConfirmPrune, model.ViewApps, "left"},
	{model.ModeResourceAction, model.ViewTree, "q"},
	{model.ModeDiff, model.ViewApps, "q"},
	{model.ModeDiff, model.ViewApps, "down"},
	{model.ModeAuthRequired, model.ViewApps, "l"},
	{model.ModeError, model.ViewApps, "q"},
	{model.ModeConnectionError, model.ViewApps, "esc"},
	{model.ModeConnectionError, model.ViewApps, "x"},
	{model.ModeCoreDetected, model.ViewApps, "esc"},
	{model.ModeCoreDetected, model.ViewApps, "enter"},
	{model.ModeUpgrade, model.ViewApps, "right"},
	{model.ModeUpgradeError, model.ViewApps, "q"},
	{model.ModeUpgradeSuccess, model.ViewApps, "enter"},
	{model.ModeK9sContextSelect, model.ViewApps, "down"},
	{model.ModeK9sError, model.ViewApps, "q"},
	{model.ModeNormal, model.ViewApps, "down"},
	{model.ModeNormal, model.ViewApps, "space"},
	{model.ModeNormal, model.ViewTree, "down"},
	{model.ModeNormal, model.ViewTree, "q"},
	{model.ModeLoading, model.ViewApps, "space"},
	{model.ModeLoading, model.ViewTree, "q"},
	{model.ModeExternal, model.ViewApps, "space"},
	{model.ModeExternal, model.ViewTree, "e"},
	{model.ModeRulerLine, model.ViewApps, "s"},
	{model.ModeRulerLine, model.ViewProjects, "s"},
	{model.Mode("no-such-mode"), model.ViewApps, "?"},
	{model.Mode("no-such-mode"), model.ViewTree, "?"},
}

// TestChar_H2_RoutingTable sends 1 key per row through handleKeyMsg. The
// transcript shows which handler ran by what it changed. Commands that
// return at once run; the others print "set".
func TestChar_H2_RoutingTable(t *testing.T) {
	h2Kubeconfig(t)
	var b strings.Builder
	for _, r := range h2Routes {
		m := h2TreeModel()
		h2Modals(m)
		m.state.Mode = r.mode
		m.state.Navigation.View = r.view
		h2FocusInput(m)
		fmt.Fprintf(&b, "### mode %s, view %s\n", r.mode, r.view)
		b.WriteString(h2KeyStep(t, m, r.key, h2RunsAtOnce(r)))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_h2_routing", b.String())
}

// h2FocusInput focuses the input of the search and command modes, as
// entering them does, so a typed key shows in the input.
func h2FocusInput(m *Model) {
	switch m.state.Mode {
	case model.ModeSearch:
		m.inputComponents.FocusSearchInput()
	case model.ModeCommand:
		m.inputComponents.FocusCommandInput()
	}
}

// h2RunsAtOnce reports whether the row's command returns at once: a quit
// or an error message. Others start pagers, timers or streams.
func h2RunsAtOnce(r h2Route) bool {
	switch r.mode {
	case model.ModeSearch, model.ModeAuthRequired, model.ModeCoreDetected, model.ModeUpgradeSuccess:
		return r.key == "ctrl+c" || r.key == "l" || r.key == "esc" || r.key == "enter"
	}
	return false
}

// h2KeyStep is charKeyStep with a choice to run the command. The esc
// debounce stamp is cleared first, so each esc is the first in 100 ms.
func h2KeyStep(t *testing.T, m *Model, key string, exec bool) string {
	t.Helper()
	m.state.Navigation.LastEscPressed = 0
	r := charStepResult{head: fmt.Sprintf("== key %q\n", key), before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey(key))
	return charBlock(t, r, charCmd(t, r.cmd, exec))
}

// A key release is a tea.KeyMsg too: Update routes it like a press.
func TestChar_H2_KeyReleaseIsRoutedLikeAPress(t *testing.T) {
	var b strings.Builder
	m := h2Model()
	b.WriteString(charStep(t, m, tea.KeyReleaseMsg{Code: ':', Text: ":"}))
	m = h2Model()
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b"}}
	b.WriteString(charStep(t, m, tea.KeyReleaseMsg{Code: tea.KeyDown}))
	compareWithGolden(t, "char_h2_key_release", b.String())
}

// h2TreeModel shows the tree of api in argocd. Rows: 0 the app root,
// 1 Deployment, 2 Missing ConfigMap, 3 Service, 4 the child Application
// web in team-b (the last-listed of the 2 web apps). The cursor is on row 0.
func h2TreeModel() *Model {
	m := h2Model()
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "api", AppNamespace: charStr("argocd")}
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("api", "Degraded", "OutOfSync")
	apiNs, teamB := "api", "team-b"
	missing := "Missing"
	m.treeView.UpsertAppTree("api", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "child-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "web", Namespace: &teamB},
		{UID: "dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "api", Namespace: &apiNs},
		{UID: "cm-uid", Version: "v1", Kind: "ConfigMap", Name: "api-config", Namespace: &apiNs, Health: &api.ResourceHealth{Status: &missing}},
		{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "api-svc", Namespace: &apiNs},
	}})
	return m
}

// h2Rows prints the tree rows with the cursor, for the golden headers.
func h2Rows(m *Model) string {
	if m.treeView == nil {
		return "tree: nil\n"
	}
	var b strings.Builder
	sel, uid := m.treeView.SelectedIndex(), m.treeView.SelectedUID
	for i := 0; i < m.treeView.VisibleCount(); i++ {
		m.treeView.SetSelectedIndex(i)
		_, kind, ns, name, _ := m.treeView.SelectedResource()
		mark := " "
		if i == sel {
			mark = ">"
		}
		fmt.Fprintf(&b, "%s %d %s %s/%s\n", mark, i, kind, ns, name)
	}
	m.treeView.SetSelectedIndex(sel)
	m.treeView.SelectedUID = uid
	return b.String()
}

func TestChar_H2_TreeRows(t *testing.T) {
	compareWithGolden(t, "char_h2_tree_rows", h2Rows(h2TreeModel()))
}

// h2Call is one direct call of a handler, with the head its transcript shows.
type h2Call struct {
	head string
	run  func() (tea.Model, tea.Cmd)
}

// h2Direct makes the call and returns a transcript block; exec runs the
// command (only for one that returns at once).
func h2Direct(t *testing.T, m *Model, c h2Call, exec bool) string {
	t.Helper()
	r := charStepResult{head: "== " + c.head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = c.run()
	return charBlock(t, r, charCmd(t, r.cmd, exec))
}

// h2Batch runs the outer command of a tea.Batch and only its first
// command (the tree load against the fake API). The watch and the stream
// reader of the other commands would block.
func h2Batch(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "batch: nil\n"
	}
	msg := charRunWithTimeout(t, cmd)
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return fmt.Sprintf("batch: not a batch: %T\n", msg)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "batch of %d, first:\n", len(batch))
	charRunCmd(t, batch[0], &b)
	return b.String()
}

// h2API is a fake API that answers the resource tree loads of web and api.
func h2API(t *testing.T) (*model.Server, *charAPILog) {
	t.Helper()
	srv, apiLog := charAPI(t)
	apiLog.answer("GET /api/v1/applications/web/resource-tree", http.StatusOK, `{"nodes":[]}`)
	apiLog.answer("GET /api/v1/applications/api/resource-tree", http.StatusOK, `{"nodes":[]}`)
	return &model.Server{BaseURL: srv.URL, Token: "char-token"}, apiLog
}

// TestChar_H2_EscDebounce drives the esc debounce of handleKeyMsg with
// stored times. The stamp is masked in the dump, so it is checked here.
func TestChar_H2_EscDebounce(t *testing.T) {
	var b strings.Builder
	diffModel := func(last int64) *Model {
		m := h2Model()
		m.state.Mode = model.ModeDiff
		m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a"}}
		m.state.Navigation.LastEscPressed = last
		return m
	}
	stamped := func(m *Model, from int64) {
		t.Helper()
		got := m.state.Navigation.LastEscPressed
		if to := time.Now().UnixMilli(); got < from || got > to {
			t.Errorf("LastEscPressed = %d, want the time of the key press in [%d, %d]", got, from, to)
		}
	}

	b.WriteString("### stored 0: esc passes and is stamped\n")
	m := diffModel(0)
	from := time.Now().UnixMilli()
	b.WriteString(charKeyStep(t, m, "esc"))
	stamped(m, from)

	b.WriteString("### stored just now: esc is dropped\n")
	m = diffModel(h2FarFuture)
	b.WriteString(charKeyStep(t, m, "esc"))
	if got := m.state.Navigation.LastEscPressed; got != h2FarFuture {
		t.Errorf("a dropped esc changed LastEscPressed to %d", got)
	}

	b.WriteString("### stored 300 ms ago: esc passes and is stamped\n")
	from = time.Now().UnixMilli()
	m = diffModel(from - 300)
	b.WriteString(charKeyStep(t, m, "esc"))
	stamped(m, from)

	b.WriteString("### stored just now: another key passes and leaves the stamp\n")
	m = diffModel(h2FarFuture)
	b.WriteString(charKeyStep(t, m, "q"))
	if got := m.state.Navigation.LastEscPressed; got != h2FarFuture {
		t.Errorf("q changed LastEscPressed to %d", got)
	}
	compareWithGolden(t, "char_h2_esc_debounce", b.String())
}

// h2EscCase is a start state for a direct call of handleEscape.
type h2EscCase struct {
	name  string
	setup func(m *Model)
	batch bool
}

func h2InMode(mode model.Mode) func(m *Model) {
	return func(m *Model) { m.state.Mode = mode }
}

func h2InView(view model.View) func(m *Model) {
	return func(m *Model) { m.state.Navigation.View = view }
}

// h2ParentTree puts an app-of-apps return point on the stack: the tree
// of name in namespace (nil: no namespace).
func h2ParentTree(name string, namespace *string) func(m *Model) {
	return func(m *Model) {
		m.state.SavedNavigation = append(m.state.SavedNavigation, model.NavigationState{View: model.ViewApps,
			SelectedIdx: 2, SavedSearchQuery: "we", SavedActiveFilter: "web"})
		m.state.SavedNavigation = append(m.state.SavedNavigation, model.NavigationState{View: model.ViewTree,
			SelectedIdx: 1, TreeApp: &model.TreeAppInfo{Name: name, AppNamespace: namespace}})
	}
}

var h2EscCases = []h2EscCase{
	{"text selection is cleared first", func(m *Model) {
		m.state.Mode = model.ModeDiff
		m.selection.SetStart(selection.Position{Row: 1, Col: 2})
		m.selection.SetEnd(selection.Position{Row: 3, Col: 4})
	}, false},
	{"search mode", h2InMode(model.ModeSearch), false},
	{"command mode", h2InMode(model.ModeCommand), false},
	{"theme mode", h2InMode(model.ModeTheme), false},
	{"confirm sync mode", h2InMode(model.ModeConfirmSync), false},
	{"rollback mode", h2InMode(model.ModeRollback), false},
	{"diff mode", h2InMode(model.ModeDiff), false},
	{"no-diff mode", h2InMode(model.ModeNoDiff), false},
	{"app delete mode goes up like normal mode", h2InMode(model.ModeConfirmAppDelete), false},
	{"apps view with a search query: only cleared", func(m *Model) { m.state.UI.SearchQuery = "we" }, false},
	{"apps view with a filter: only cleared", func(m *Model) { m.state.UI.ActiveFilter = "web" }, false},
	{"apps view scoped by an ApplicationSet", func(m *Model) {
		m.state.UI.Command = "app"
		m.state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{"shop-set"})
	}, false},
	{"apps view scoped by an ApplicationSet, watch scope differs: no watch restart", func(m *Model) {
		m.state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{"shop-set"})
		m.watchScopeProjects = nil
	}, false},
	{"apps view goes up to projects", func(m *Model) { m.state.UI.Command = "app" }, false},
	{"apps view, watch scope already empty", func(m *Model) { m.watchScopeProjects = nil }, false},
	{"applicationsets view clears the ApplicationSet scope", func(m *Model) {
		m.state.Navigation.View = model.ViewApplicationSets
		m.state.Selections.ScopeApplicationSets = model.StringSetFromSlice([]string{"shop-set"})
	}, false},
	{"projects view clears the inputs", func(m *Model) {
		m.state.Navigation.View = model.ViewProjects
		m.state.UI.SearchQuery, m.state.UI.ActiveFilter, m.state.UI.Command = "sh", "shop", "proj"
	}, false},
	{"namespaces view", h2InView(model.ViewNamespaces), false},
	{"clusters view", h2InView(model.ViewClusters), false},
	{"contexts view", h2InView(model.ViewContexts), false},
	{"tree view without a tree", func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.treeView = nil
	}, false},
	{"tree view back to apps, filter restored", func(m *Model) {
		m.treeView.SetFilter("api")
		m.state.SavedNavigation = []model.NavigationState{{View: model.ViewApps, SelectedIdx: 2,
			SavedSearchQuery: "we", SavedActiveFilter: "web"}}
	}, false},
	{"tree view back to apps, top of the stack is a tree", func(m *Model) {
		m.state.UI.SearchQuery = "dep"
		m.state.SavedNavigation = []model.NavigationState{{View: model.ViewTree, SelectedIdx: 1}}
	}, false},
	{"rollback watch tree goes back to the history", func(m *Model) {
		m.rollbackWatchApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
		h2ParentTree("web", charStr("team-a"))(m)
	}, false},
	{"app-of-apps: parent web in team-b", h2ParentTree("web", charStr("team-b")), true},
	{"app-of-apps: parent web without a namespace takes the first listed", h2ParentTree("web", nil), true},
	{"app-of-apps: parent worker in argocd", h2ParentTree("worker", charStr("argocd")), false},
	{"app-of-apps: parent not listed", h2ParentTree("ghost", charStr("argocd")), false},
}

// TestChar_H2_HandleEscape calls handleEscape directly: handleKeyMsg
// sends the first modes of its list to their own handlers. Each case
// starts in normal mode on a cursor at 2, with project scope shop in
// both the selection and the running watch, namespace web and cluster prod.
func TestChar_H2_HandleEscape(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range h2EscCases {
		m := h2TreeModel()
		server, apiLog := h2API(t)
		m.state.Server = server
		m.switchEpoch = 5
		if c.name != "tree view without a tree" && !strings.HasPrefix(c.name, "tree view") &&
			!strings.HasPrefix(c.name, "rollback") && !strings.HasPrefix(c.name, "app-of-apps") {
			m.state.Navigation.View = model.ViewApps
		}
		m.state.Navigation.SelectedIdx = 2
		m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
		m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{"web"})
		m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{"prod"})
		m.watchScopeProjects = []string{"shop"}
		c.setup(m)
		logs.take()
		fmt.Fprintf(&b, "### %s\n", c.name)
		var cmd tea.Cmd
		b.WriteString(h2Direct(t, m, h2Call{head: "handleEscape", run: func() (tea.Model, tea.Cmd) {
			next, c := m.handleEscape()
			cmd = c
			return next, c
		}}, false))
		if c.batch {
			b.WriteString(h2Batch(t, cmd))
			b.WriteString("requests:\n" + charIndent(apiLog.String()))
		}
		b.WriteString(h2WatchLogs(logs) + "\n")
	}
	compareWithGolden(t, "char_h2_handle_escape", b.String())
}

// TestChar_H2_ParentTreeWatchNamespace runs the watch command of the
// app-of-apps return to web in team-b. The batch in the golden runs only the
// tree load, so this checks that the watch streams the same app: web in
// team-b, not the web app in team-a.
func TestChar_H2_ParentTreeWatchNamespace(t *testing.T) {
	m := h2TreeModel()
	server, apiLog := h2API(t)
	m.state.Server = server
	h2ParentTree("web", charStr("team-b"))(m)
	_, cmd := m.handleEscape()
	if cmd == nil {
		t.Fatal("handleEscape returned no command")
	}
	batch, ok := charRunWithTimeout(t, cmd).(tea.BatchMsg)
	if !ok || len(batch) != 3 {
		t.Fatalf("want a batch of load, watch and stream reader, got %#v", batch)
	}
	if started, ok := charRunWithTimeout(t, batch[1]).(treeWatchStartedMsg); ok && started.cleanup != nil {
		defer started.cleanup()
	}
	r := h2AwaitRequest(t, apiLog, "/api/v1/stream/applications/web/resource-tree")
	if r.Query != "appNamespace=team-b" {
		t.Errorf("the watch streamed %s?%s, want appNamespace=team-b", r.Path, r.Query)
	}
}

// h2AwaitRequest waits up to the harness timeout for a request to path,
// which a goroutine of the code under test sends.
func h2AwaitRequest(t *testing.T, apiLog *charAPILog, path string) charAPIRequest {
	t.Helper()
	for deadline := time.Now().Add(charCmdTimeout); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		for _, r := range apiLog.Requests() {
			if r.Path == path {
				return r
			}
		}
	}
	t.Fatalf("no request to %s within %s; requests:\n%s", path, charCmdTimeout, apiLog)
	return charAPIRequest{}
}

// h2WatchLogs returns the watch-scope log lines since the last call.
func h2WatchLogs(l *h1LogBuffer) string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		if strings.Contains(line, "maybeRestartWatchForScope") {
			out = append(out, line)
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

// h2KeyCase is a start state and keys in order, through handleKeyMsg.
// Keys in exec run their command (only one that returns at once); a
// batch key runs the first command of its batch against the fake API.
type h2KeyCase struct {
	name  string
	setup func(m *Model)
	keys  []string
	exec  map[string]bool
	batch map[string]bool
}

func h2Pane(offset int) func(m *Model) {
	return func(m *Model) {
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "api", AppNamespace: "argocd"}, Offset: offset}
	}
}

func h2Cursor(row int) func(m *Model) {
	return func(m *Model) { m.treeView.SetSelectedIndex(row) }
}

func h2NoTree(m *Model) { m.treeView = nil }

var h2TreeKeyCases = []h2KeyCase{
	{"u and shift+down scroll the pane down", h2Pane(1), []string{"u", "shift+down"}, nil, nil},
	{"i and shift+up scroll the pane up and stop at 0", h2Pane(1), []string{"i", "shift+up", "i"}, nil, nil},
	{"u and i without a pane", nil, []string{"u", "i", "shift+down", "shift+up"}, nil, nil},
	{"K on the Deployment of an in-cluster app: context picker", h2Cursor(1), []string{"K"}, nil, nil},
	{"K on the Deployment of worker in prod: k9s in context prod", func(m *Model) {
		m.treeView.SetSelectedIndex(1)
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: "worker", AppNamespace: charStr("argocd")}
	}, []string{"K"}, nil, nil},
	{"K without a tree", h2NoTree, []string{"K"}, map[string]bool{"K": true}, nil},
	{"q clears filter, watch, stack and clamps the cursor", func(m *Model) {
		m.treeView.SetFilter("api")
		m.rollbackWatchApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
		m.state.SavedNavigation = []model.NavigationState{{View: model.ViewApps, SavedSearchQuery: "we"}}
		m.state.Navigation.SelectedIdx = 7
		h2Pane(2)(m)
	}, []string{"q"}, nil, nil},
	{"q without a tree, cursor in range", func(m *Model) {
		m.treeView = nil
		m.state.Navigation.SelectedIdx = 1
	}, []string{"q"}, nil, nil},
	{"esc goes back to the apps view", h2Pane(0), []string{"esc"}, nil, nil},
	{"/ opens the search", nil, []string{"/"}, nil, nil},
	{"n and N walk the filter matches", func(m *Model) { m.treeView.SetFilter("api") }, []string{"n", "n", "N", "N"}, nil, nil},
	{"n and N without matches", func(m *Model) { m.treeView.SetFilter("zzz") }, []string{"n", "N"}, nil, nil},
	{"n and N without a tree", h2NoTree, []string{"n", "N"}, nil, nil},
	{"enter without a tree", h2NoTree, []string{"enter"}, nil, nil},
	{"enter on the child Application opens web in team-b", h2Cursor(4), []string{"enter"}, nil, map[string]bool{"enter": true}},
	{"enter on a child Application that is not listed", func(m *Model) {
		m.treeView.SetSelectedIndex(4)
		m.state.Apps = m.state.Apps[:3]
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	}, []string{"enter"}, map[string]bool{"enter": true}, nil},
	{"enter on the app root opens the app events", h2Cursor(0), []string{"enter"}, nil, nil},
	{"enter on the Deployment opens its events", h2Cursor(1), []string{"enter"}, nil, nil},
	{"left and right collapse and expand the root", h2Cursor(0), []string{"left", "right", "h", "l"}, nil, nil},
	{"left and right without a tree", h2NoTree, []string{"left", "right"}, nil, nil},
	{"e opens and closes the pane", h2Cursor(1), []string{"e", "e"}, nil, nil},
	{"d opens the diff of the Deployment", h2Cursor(1), []string{"d"}, nil, nil},
	{"space selects the Deployment and unselects it", h2Cursor(1), []string{"space", "space"}, nil, nil},
	{"space on the Missing ConfigMap", h2Cursor(2), []string{"space"}, map[string]bool{"space": true}, nil},
	{"space on the app root", h2Cursor(0), []string{"space"}, nil, nil},
	{"space without a tree", h2NoTree, []string{"space"}, nil, nil},
	{"ctrl+d asks to delete the Deployment", h2Cursor(1), []string{"ctrl+d"}, nil, nil},
	{"ctrl+s opens the sync policy of the tree app", h2Cursor(1), []string{"ctrl+s"}, nil, nil},
	{"s asks to sync the Deployment", h2Cursor(1), []string{"s"}, nil, nil},
	{"a opens the resource actions of the Deployment", h2Cursor(1), []string{"a"}, nil, nil},
	{": opens the command bar", nil, []string{":"}, nil, nil},
	{"R rolls back the hovered child app", h2Cursor(4), []string{"R"}, nil, nil},
	{"t on the tree app without an operation", nil, []string{"t"}, map[string]bool{"t": true}, nil},
	{"t on the tree app with a running operation", func(m *Model) { m.state.Apps[1].SyncOp = h1Phase("Running") },
		[]string{"t"}, nil, nil},
	{"? opens the help", nil, []string{"?"}, nil, nil},
	{"other keys go to the tree, which re-reads the selected row", func(m *Model) {
		m.treeView.SetSelectedIndex(1)
		m.treeView.SelectedUID = "stale"
	}, []string{"x", "end", "home"}, nil, nil},
	{"other keys without a tree", h2NoTree, []string{"x"}, nil, nil},
}

// TestChar_H2_TreeViewKeys sends keys through handleKeyMsg in the tree
// view of api, on a server, at epoch 5.
func TestChar_H2_TreeViewKeys(t *testing.T) {
	h2Kubeconfig(t)
	h2RunKeyCases(t, h2TreeKeyCases, h2TreeModel, "char_h2_tree_keys")
}

func h2RunKeyCases(t *testing.T, cases []h2KeyCase, start func() *Model, golden string) {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		m := start()
		server, apiLog := h2API(t)
		m.state.Server = server
		m.switchEpoch = 5
		if c.setup != nil {
			c.setup(m)
		}
		fmt.Fprintf(&b, "### %s\n", c.name)
		if m.treeView != nil && m.state.Navigation.View == model.ViewTree {
			b.WriteString(h2Rows(m))
		}
		for _, key := range c.keys {
			if !c.batch[key] {
				b.WriteString(h2KeyStep(t, m, key, c.exec[key]))
				continue
			}
			m.state.Navigation.LastEscPressed = 0
			var cmd tea.Cmd
			b.WriteString(h2Direct(t, m, h2Call{head: fmt.Sprintf("key %q", key), run: func() (tea.Model, tea.Cmd) {
				next, c := m.handleKeyMsg(charKey(key))
				cmd = c
				return next, c
			}}, false))
			b.WriteString(h2Batch(t, cmd))
			b.WriteString("requests:\n" + charIndent(apiLog.String()))
		}
		b.WriteString("\n")
	}
	compareWithGolden(t, golden, b.String())
}

// h2AppsModel is the apps view with the cursor on row 1 of the sorted
// list, scoped to project shop in both the selection and the watch.
func h2AppsModel() *Model {
	m := h2Model()
	m.state.Navigation.SelectedIdx = 1
	m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
	m.watchScopeProjects = []string{"shop"}
	return m
}

func h2ProjectsView(m *Model) { m.state.Navigation.View = model.ViewProjects }

var h2NormalKeyCases = []h2KeyCase{
	{"space selects the app under the cursor", nil, []string{"space"}, nil, nil},
	{"enter opens the app", nil, []string{"enter"}, nil, nil},
	{"enter in the projects view drills down", h2ProjectsView, []string{"enter"}, nil, nil},
	{"/ opens the search", nil, []string{"/"}, nil, nil},
	{": opens the command bar", nil, []string{":"}, nil, nil},
	{"? opens the help", nil, []string{"?"}, nil, nil},
	{"s asks to sync", nil, []string{"s"}, nil, nil},
	{"r opens the resources", nil, []string{"r"}, nil, nil},
	{"t without an operation", nil, []string{"t"}, map[string]bool{"t": true}, nil},
	{"t on a running app asks to terminate", func(m *Model) { m.state.Apps[0].SyncOp = h1Phase("Running") },
		[]string{"t"}, nil, nil},
	{"r with 2 selected apps opens both", func(m *Model) {
		m.state.Selections.SelectedApps = charCheckSet("api", "worker")
	}, []string{"r"}, nil, nil},
	{"d opens the diff", nil, []string{"d"}, nil, nil},
	{"K opens the context picker", nil, []string{"K"}, nil, nil},
	{"R rolls back", nil, []string{"R"}, nil, nil},
	{"ctrl+d asks to delete", nil, []string{"ctrl+d"}, nil, nil},
	{"ctrl+s opens the sync policy", nil, []string{"ctrl+s"}, nil, nil},
	{"esc goes up to the projects", nil, []string{"esc"}, nil, nil},
	{"other keys do nothing", nil, []string{"x", "q", "tab"}, nil, nil},
	{"projects view: app keys do nothing", h2ProjectsView,
		[]string{"s", "r", "t", "d", "K", "ctrl+d", "ctrl+s"}, nil, nil},
	{"projects view: R, space and esc", h2ProjectsView, []string{"R", "space", "esc"}, nil, nil},
}

// TestChar_H2_NormalModeKeys sends the list views' keys through
// handleKeyMsg.
func TestChar_H2_NormalModeKeys(t *testing.T) {
	h2Kubeconfig(t)
	h2RunKeyCases(t, h2NormalKeyCases, h2AppsModel, "char_h2_normal_keys")
}

// handleKeyMsg quits on ctrl+c before this arm; only a direct call reaches it.
func TestChar_H2_NormalModeCtrlCDirect(t *testing.T) {
	m := h2AppsModel()
	got := h2Direct(t, m, h2Call{head: "handleNormalModeGlobalKeys ctrl+c", run: func() (tea.Model, tea.Cmd) {
		return m.handleNormalModeGlobalKeys(charKey("ctrl+c"))
	}}, true)
	compareWithGolden(t, "char_h2_normal_ctrl_c", got)
}

// TestChar_H2_ZZAndZQ drives the double-press timing with stored times.
// LastZPressed is masked in the dump, so it is checked here.
func TestChar_H2_ZZAndZQ(t *testing.T) {
	var b strings.Builder
	step := func(name string, last int64, key string) *Model {
		m := h2AppsModel()
		m.state.Navigation.LastZPressed = last
		fmt.Fprintf(&b, "### %s\n", name)
		b.WriteString(h2KeyStep(t, m, key, true))
		return m
	}
	inWindow := func(m *Model, from int64) {
		t.Helper()
		got := m.state.Navigation.LastZPressed
		if to := time.Now().UnixMilli(); got < from || got > to {
			t.Errorf("LastZPressed = %d, want the time of the key press in [%d, %d]", got, from, to)
		}
	}
	from := time.Now().UnixMilli()
	inWindow(step("Z, no Z before: stamped", 0, "Z"), from)
	from = time.Now().UnixMilli()
	inWindow(step("Z, last Z 2 s ago: stamped again", from-2000, "Z"), from)
	if m := step("Z, last Z just now: quit", h2FarFuture, "Z"); m.state.Navigation.LastZPressed != h2FarFuture {
		t.Errorf("ZZ changed LastZPressed to %d", m.state.Navigation.LastZPressed)
	}
	if m := step("Q, last Z just now: quit and reset", h2FarFuture, "Q"); m.state.Navigation.LastZPressed != 0 {
		t.Errorf("ZQ left LastZPressed at %d, want 0", m.state.Navigation.LastZPressed)
	}
	if m := step("Q, no Z before", 0, "Q"); m.state.Navigation.LastZPressed != 0 {
		t.Errorf("Q changed LastZPressed to %d", m.state.Navigation.LastZPressed)
	}
	old := time.Now().UnixMilli() - 2000
	if m := step("Q, last Z 2 s ago", old, "Q"); m.state.Navigation.LastZPressed != old {
		t.Errorf("Q changed LastZPressed to %d", m.state.Navigation.LastZPressed)
	}
	compareWithGolden(t, "char_h2_zz_zq", b.String())
}

// h2Quits reports whether cmd ends in a quit.
func h2Quits(t *testing.T, cmd tea.Cmd) bool {
	t.Helper()
	if cmd == nil {
		return false
	}
	_, ok := charRunWithTimeout(t, cmd).(model.QuitMsg)
	return ok
}

// h2Window is a key-press window: the esc debounce or a quit chord.
type h2Window struct {
	name string
	ms   int64
}

// inside runs probe on a key stored ms-1 before now. The handler reads the
// clock after the store, so the press is inside the window only when it
// ends before the window is over: then the check that probe returns runs.
// Otherwise the probe is retried.
func (w h2Window) inside(t *testing.T, probe func(stored int64) func()) {
	t.Helper()
	for i := 0; i < 100; i++ {
		stored := time.Now().UnixMilli() - (w.ms - 1)
		check := probe(stored)
		if time.Now().UnixMilli()-stored < w.ms {
			check()
			return
		}
	}
	t.Fatalf("%s: no key press ended inside the %d ms window in 100 tries", w.name, w.ms)
}

// TestChar_H2_TimingWindows checks both sides of the esc debounce (100 ms)
// and of the ZZ and ZQ quit chords (500 ms) with the real clock. A key stored
// exactly one window before the press has always left the window, because
// the handler reads the clock after the test does. A key stored one
// millisecond less is checked only when the press provably ended inside it.
func TestChar_H2_TimingWindows(t *testing.T) {
	t.Run("esc", h2CheckEscWindow)
	t.Run("ZZ", h2CheckZZWindow)
	t.Run("ZQ", h2CheckZQWindow)
}

func h2EscModel(last int64) *Model {
	m := h2Model()
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a"}}
	m.state.Navigation.LastEscPressed = last
	return m
}

func h2ZModel(last int64) *Model {
	m := h2AppsModel()
	m.state.Navigation.LastZPressed = last
	return m
}

func h2CheckEscWindow(t *testing.T) {
	h2Window{"esc 99 ms after esc", 100}.inside(t, func(stored int64) func() {
		next, _ := h2EscModel(stored).handleKeyMsg(charKey("esc"))
		return func() {
			m := next.(*Model)
			if m.state.Mode != model.ModeDiff {
				t.Errorf("esc 99 ms after esc was not dropped: mode %v", m.state.Mode)
			}
			if got := m.state.Navigation.LastEscPressed; got != stored {
				t.Errorf("a dropped esc changed LastEscPressed from %d to %d", stored, got)
			}
		}
	})
	from := time.Now().UnixMilli()
	next, _ := h2EscModel(from - 100).handleKeyMsg(charKey("esc"))
	to := time.Now().UnixMilli()
	m := next.(*Model)
	if m.state.Mode == model.ModeDiff {
		t.Errorf("esc 100 ms after esc was dropped")
	}
	if got := m.state.Navigation.LastEscPressed; got < from || got > to {
		t.Errorf("esc 100 ms after esc: LastEscPressed = %d, want the time of the key press in [%d, %d]", got, from, to)
	}
}

func h2CheckZZWindow(t *testing.T) {
	h2Window{"Z 499 ms after Z", 500}.inside(t, func(stored int64) func() {
		next, cmd := h2ZModel(stored).handleKeyMsg(charKey("Z"))
		return func() {
			if !h2Quits(t, cmd) {
				t.Errorf("Z 499 ms after Z did not quit")
			}
			if got := next.(*Model).state.Navigation.LastZPressed; got != stored {
				t.Errorf("ZZ changed LastZPressed from %d to %d", stored, got)
			}
		}
	})
	from := time.Now().UnixMilli()
	next, cmd := h2ZModel(from - 500).handleKeyMsg(charKey("Z"))
	to := time.Now().UnixMilli()
	if h2Quits(t, cmd) {
		t.Errorf("Z 500 ms after Z quit")
	}
	if got := next.(*Model).state.Navigation.LastZPressed; got < from || got > to {
		t.Errorf("Z 500 ms after Z: LastZPressed = %d, want the time of the key press in [%d, %d]", got, from, to)
	}
}

func h2CheckZQWindow(t *testing.T) {
	h2Window{"Q 499 ms after Z", 500}.inside(t, func(stored int64) func() {
		next, cmd := h2ZModel(stored).handleKeyMsg(charKey("Q"))
		return func() {
			if !h2Quits(t, cmd) {
				t.Errorf("Q 499 ms after Z did not quit")
			}
			if got := next.(*Model).state.Navigation.LastZPressed; got != 0 {
				t.Errorf("ZQ left LastZPressed at %d, want 0", got)
			}
		}
	})
	stored := time.Now().UnixMilli() - 500
	next, cmd := h2ZModel(stored).handleKeyMsg(charKey("Q"))
	if h2Quits(t, cmd) {
		t.Errorf("Q 500 ms after Z quit")
	}
	if got := next.(*Model).state.Navigation.LastZPressed; got != stored {
		t.Errorf("Q 500 ms after Z changed LastZPressed from %d to %d", stored, got)
	}
}
