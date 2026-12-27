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

func h3Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Navigation.View = model.ViewApps
	return m
}

func h3TreeModel() *Model {
	m := h3Model()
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

func h3AppRows(m *Model) string {
	var b strings.Builder
	for i, it := range m.getVisibleItemsForCurrentView() {
		app := it.(model.App)
		fmt.Fprintf(&b, "%d %s/%s\n", i, *app.AppNamespace, app.Name)
	}
	return b.String()
}

func h3TreeRows(m *Model) string {
	var b strings.Builder
	sel, uid := m.treeView.SelectedIndex(), m.treeView.SelectedUID
	for i := 0; i < m.treeView.VisibleCount(); i++ {
		m.treeView.SetSelectedIndex(i)
		_, kind, ns, name, _ := m.treeView.SelectedResource()
		fmt.Fprintf(&b, "%d %s %s/%s root=%t\n", i, kind, ns, name, m.treeView.IsSelectedSyntheticRoot())
	}
	m.treeView.SetSelectedIndex(sel)
	m.treeView.SelectedUID = uid
	return b.String()
}

func TestChar_H3_Rows(t *testing.T) {
	out := "apps:\n" + h3AppRows(h3Model()) + "tree:\n" + h3TreeRows(h3TreeModel())
	compareWithGolden(t, "char_h3_rows", out)
}

func h3API(t *testing.T, m *Model) *charAPILog {
	t.Helper()
	t.Setenv("ARGONAUT_RETRY_MAX_ATTEMPTS", "2")
	t.Setenv("ARGONAUT_RETRY_INITIAL_DELAY", "10ms")
	srv, apiLog := charAPI(t)
	for _, name := range []string{"web", "api", "worker", "nope"} {
		apiLog.answer("POST /api/v1/applications/"+name+"/sync", http.StatusOK, "{}")
		apiLog.answer("GET /api/v1/applications/"+name, http.StatusOK, "{}")
	}
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	return apiLog
}

func h3Requests(apiLog *charAPILog) string {
	text := strings.TrimSuffix(apiLog.String(), "\n")
	if text == "" {
		return "api: none\n"
	}
	lines := strings.Split(text, "\n")
	sort.Strings(lines)
	return "api:\n" + charIndent(strings.Join(lines, "\n"))
}

type h3Call struct {
	head string
	run  func() (tea.Model, tea.Cmd)
}

func h3Direct(t *testing.T, m *Model, c h3Call) string {
	t.Helper()
	r := charStepResult{head: "== " + c.head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = c.run()
	return charBlock(t, r, h3Cmd(t, m, r.cmd))
}

func h3Cmd(t *testing.T, m *Model, cmd tea.Cmd) string {
	t.Helper()
	startsTheNoticeTimer := m.state.UI.FooterNotice != ""
	return charCmd(t, cmd, !startsTheNoticeTimer)
}

func h3Key(t *testing.T, m *Model, key string) string {
	t.Helper()
	m.state.Navigation.LastEscPressed = 0
	r := charStepResult{head: fmt.Sprintf("== key %q\n", key), before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey(key))
	return charBlock(t, r, h3Cmd(t, m, r.cmd))
}

func h3Keys(t *testing.T, m *Model, keys ...string) string {
	t.Helper()
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(h3Key(t, m, k))
	}
	return b.String()
}

type h3Case struct {
	name  string
	setup func(m *Model)
}

func h3Cursor(idx int) func(m *Model) {
	return func(m *Model) { m.state.Navigation.SelectedIdx = idx }
}

func h3Selected(names ...string) func(m *Model) {
	return func(m *Model) {
		m.state.Selections.SelectedApps = map[string]bool{}
		for _, n := range names {
			m.state.Selections.SelectedApps[charCheckKey(n)] = true
		}
	}
}

func h3Both(a, b func(m *Model)) func(m *Model) {
	return func(m *Model) {
		a(m)
		b(m)
	}
}

func h3InView(v model.View) func(m *Model) {
	return func(m *Model) { m.state.Navigation.View = v }
}

var h3SyncModalCases = []h3Case{
	{"tree view, nothing selected", h3InView(model.ViewTree)},
	{"projects view, 2 apps selected", h3Both(h3InView(model.ViewProjects), h3Selected("api", "worker"))},
	{"apps view, no apps", func(m *Model) { m.state.Apps = nil; m.state.Index = nil }},
	{"cursor on row 0", h3Cursor(0)},
	{"cursor on the first-listed web", h3Cursor(1)},
	{"cursor on the last-listed web", h3Cursor(2)},
	{"cursor on the last row", h3Cursor(3)},
	{"cursor past the end", h3Cursor(99)},
	{"cursor negative", h3Cursor(-1)},
	{"filter leaves worker only, cursor 0", func(m *Model) { m.state.UI.ActiveFilter = "worker" }},
	{"filter hides every app", func(m *Model) { m.state.UI.ActiveFilter = "zzz" }},
	{"2 apps selected", h3Selected("api", "worker")},
	{"1 app selected, cursor elsewhere", h3Both(h3Selected("worker"), h3Cursor(0))},
	{"selection holds only a false entry", func(m *Model) { m.state.Selections.SelectedApps = map[string]bool{charCheckKey("api"): false} }},
	{"2 apps selected over a stale target", h3Both(h3Selected("api", "worker"), h3StaleSyncTarget)},
	{"stale target and options stay", func(m *Model) {
		m.state.Navigation.SelectedIdx = 2
		m.state.Modals.ConfirmSyncSelected = 1
		m.state.Modals.ConfirmSyncPrune = true
		m.state.Modals.ConfirmSyncForce = true
		m.state.Modals.ConfirmSyncDryRun = true
		m.state.Modals.ConfirmSyncWatch = true
		m.state.Modals.ConfirmSyncLoading = true
		m.state.Modals.ConfirmSyncForcePending = true
	}},
}

func TestChar_H3_SyncModal(t *testing.T) {
	var b strings.Builder
	for _, c := range h3SyncModalCases {
		m := h3Model()
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h3Call{"handleSyncModal()", m.handleSyncModal}))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_h3_sync_modal", b.String())
}

func h3ConfirmSyncModel() *Model {
	m := h3Model()
	m.state.Mode = model.ModeConfirmSync
	m.state.Modals.ConfirmTarget = charStr("web")
	m.state.Modals.ConfirmTargetNamespace = charStr("team-b")
	return m
}

type h3KeyCase struct {
	name  string
	setup func(m *Model)
	key   string
}

func h3Sel(n int) func(m *Model) {
	return func(m *Model) {
		m.state.Modals.ConfirmSyncSelected = n
		m.state.Modals.ResourceSyncConfirmSelected = n
	}
}

func h3NoSetup(*Model) {}

func h3AllSyncOptions(m *Model) {
	m.state.Modals.ConfirmSyncPrune = true
	m.state.Modals.ConfirmSyncForce = true
	m.state.Modals.ConfirmSyncDryRun = true
	m.state.Modals.ConfirmSyncWatch = true
}

func h3ForcePending(m *Model) {
	m.state.Modals.ConfirmSyncForce = true
	m.state.Modals.ConfirmSyncForcePending = true
}

var h3ConfirmSyncCases = []h3KeyCase{
	{"esc", h3NoSetup, "esc"},
	{"q with every option on", h3AllSyncOptions, "q"},
	{"left on No", h3Sel(1), "left"},
	{"left on Yes", h3Sel(0), "left"},
	{"h on No", h3Sel(1), "h"},
	{"left on a stray index 2", h3Sel(2), "left"},
	{"right on Yes", h3Sel(0), "right"},
	{"right on No", h3Sel(1), "right"},
	{"l on Yes", h3Sel(0), "l"},
	{"right on a stray index -1", h3Sel(-1), "right"},
	{"enter on No", h3Both(h3Sel(1), h3AllSyncOptions), "enter"},
	{"enter on Yes", h3Sel(0), "enter"},
	{"enter on a stray index 2", h3Sel(2), "enter"},
	{"y", h3NoSetup, "y"},
	{"y on No", h3Sel(1), "y"},
	{"y with prune and dry run", func(m *Model) {
		m.state.Modals.ConfirmSyncPrune = true
		m.state.Modals.ConfirmSyncDryRun = true
	}, "y"},
	{"y with force asks again", func(m *Model) { m.state.Modals.ConfirmSyncForce = true }, "y"},
	{"enter with force asks again", func(m *Model) { m.state.Modals.ConfirmSyncForce = true }, "enter"},
	{"y with force and dry run syncs", func(m *Model) {
		m.state.Modals.ConfirmSyncForce = true
		m.state.Modals.ConfirmSyncDryRun = true
	}, "y"},
	{"p", h3NoSetup, "p"},
	{"p with prune on", func(m *Model) { m.state.Modals.ConfirmSyncPrune = true }, "p"},
	{"f", h3NoSetup, "f"},
	{"f with force on", func(m *Model) { m.state.Modals.ConfirmSyncForce = true }, "f"},
	{"d", h3NoSetup, "d"},
	{"d with dry run on", func(m *Model) { m.state.Modals.ConfirmSyncDryRun = true }, "d"},
	{"w", h3NoSetup, "w"},
	{"w with watch off", func(m *Model) { m.state.Modals.ConfirmSyncWatch = false }, "w"},
	{"unknown key", h3AllSyncOptions, "x"},
	{"force pending: esc", h3ForcePending, "esc"},
	{"force pending: f does not toggle", h3ForcePending, "f"},
	{"force pending: d does not toggle", h3ForcePending, "d"},
	{"force pending: right", h3ForcePending, "right"},
	{"force pending: y syncs with force", h3ForcePending, "y"},
	{"multi target: y", func(m *Model) {
		m.state.Modals.ConfirmTarget = charStr("__MULTI__")
		m.state.Modals.ConfirmTargetNamespace = nil
		m.state.Selections.SelectedApps = charCheckSet("api", "worker")
		m.state.Modals.ConfirmSyncPrune = true
	}, "y"},
	{"nil target: y", func(m *Model) {
		m.state.Modals.ConfirmTarget = nil
		m.state.Modals.ConfirmTargetNamespace = nil
	}, "y"},
}

func TestChar_H3_ConfirmSyncKeys(t *testing.T) {
	var b strings.Builder
	for _, c := range h3ConfirmSyncCases {
		m := h3ConfirmSyncModel()
		apiLog := h3API(t, m)
		c.setup(m)
		key := c.key
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h3Call{fmt.Sprintf("handleConfirmSyncKeys(%q)", key), func() (tea.Model, tea.Cmd) {
			return m.handleConfirmSyncKeys(charKey(key))
		}}))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h3_confirm_sync_keys", b.String())
}

type h3Flow struct {
	name  string
	setup func(m *Model)
	keys  []string
}

var h3SyncFlows = []h3Flow{
	{"last-listed web: s then y", h3Cursor(2), []string{"s", "y"}},
	{"first-listed web: s, p, d, enter", h3Cursor(1), []string{"s", "p", "d", "enter"}},
	{"api: s, f, y, y", h3Cursor(0), []string{"s", "f", "y", "y"}},
	{"api: s, f, y, esc, f, y", h3Cursor(0), []string{"s", "f", "y", "esc", "f", "y"}},
	{"worker: s, w, right, enter", h3Cursor(3), []string{"s", "w", "right", "enter"}},
	{"2 selected: s, p, f, d, enter", h3Selected("api", "worker"), []string{"s", "p", "f", "d", "enter"}},
	{"tree view without a tree: s goes to resource sync", h3InView(model.ViewTree), []string{"s"}},
}

func TestChar_H3_SyncFlows(t *testing.T) {
	var b strings.Builder
	for _, f := range h3SyncFlows {
		m := h3Model()
		apiLog := h3API(t, m)
		f.setup(m)
		fmt.Fprintf(&b, "### %s\n", f.name)
		b.WriteString(h3Keys(t, m, f.keys...))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h3_sync_flows", b.String())
}

func TestChar_H3_SyncWithoutServer(t *testing.T) {
	m := h3Model()
	m.state.Navigation.SelectedIdx = 2
	compareWithGolden(t, "char_h3_sync_no_server", h3Keys(t, m, "s", "y"))
}

func TestChar_H3_SyncCapturesEpochAndServer(t *testing.T) {
	var b strings.Builder
	m := h3Model()
	oldLog := h3API(t, m)
	m.switchEpoch = 3
	m.state.Navigation.SelectedIdx = 2
	b.WriteString(h3Keys(t, m, "s"))
	m.state.Navigation.LastEscPressed = 0
	_, cmd := m.handleKeyMsg(charKey("y"))
	newLog := h3API(t, m)
	m.switchEpoch = 4
	m.state.Modals.ConfirmTarget = charStr("api")
	m.state.Modals.ConfirmTargetNamespace = charStr("argocd")
	msg := charRunWithTimeout(t, cmd)
	b.WriteString("old server " + h3Requests(oldLog))
	b.WriteString("new server " + h3Requests(newLog))
	b.WriteString(charStep(t, m, msg))
	compareWithGolden(t, "char_h3_sync_epoch", b.String())
}

func h3ChildTree(m *Model) {
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "web-dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web", Namespace: charStr("web")},
	}})
}

func h3TreeCursor(idx int) func(m *Model) {
	return func(m *Model) { m.treeView.SetSelectedIndex(idx) }
}

func h3TreeSelect(rows ...int) func(m *Model) {
	return func(m *Model) {
		for _, r := range rows {
			m.treeView.SetSelectedIndex(r)
			m.treeView.ToggleSelection()
		}
		m.treeView.SetSelectedIndex(0)
	}
}

func h3StaleResourceSync(m *Model) {
	md := &m.state.Modals
	md.ResourceSyncConfirmSelected = 1
	md.ResourceSyncError = charStr("old error")
	md.ResourceSyncLoading = true
	md.ResourceSyncPrune = true
	md.ResourceSyncForce = true
}

func h3StaleSyncTarget(m *Model) {
	m.state.Modals.ConfirmTarget = charStr("stale")
	m.state.Modals.ConfirmTargetNamespace = charStr("stale-ns")
	m.state.Modals.ConfirmSyncSelected = 1
}

func h3NamelessChild(m *Model) {
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("api", "Degraded", "OutOfSync")
	m.treeView.UpsertAppTree("api", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "child-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "worker"},
	}})
	m.treeView.SetSelectedIndex(1)
}

func h3EmptyTree(m *Model) {
	m.treeView = treeview.NewTreeView(100, 30)
}

var h3ResourceSyncCases = []h3Case{
	{"apps view", h3InView(model.ViewApps)},
	{"tree view without a tree", func(m *Model) { m.treeView = nil }},
	{"cursor on the app root", h3TreeCursor(0)},
	{"cursor on the app root, no tree app", func(m *Model) { m.state.UI.TreeApp = nil }},
	{"cursor on the app root, tree app without namespace", func(m *Model) {
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: "api"}
	}},
	{"cursor on the child app web in team-b", h3TreeCursor(4)},
	{"cursor on the child app, no tree app", h3Both(h3TreeCursor(4), func(m *Model) { m.state.UI.TreeApp = nil })},
	{"cursor on a child app without namespace", h3NamelessChild},
	{"empty tree without app name", h3EmptyTree},
	{"empty tree without app name, no tree app", h3Both(h3EmptyTree, func(m *Model) { m.state.UI.TreeApp = nil })},
	{"cursor on the Deployment", h3Both(h3StaleResourceSync, h3TreeCursor(1))},
	{"cursor on the Missing ConfigMap", h3TreeCursor(2)},
	{"Deployment and Service selected", h3Both(h3StaleResourceSync, h3TreeSelect(1, 3))},
	{"a resource of the child tree selected", h3Both(h3ChildTree, func(m *Model) {
		for i := 0; i < m.treeView.VisibleCount(); i++ {
			m.treeView.SetSelectedIndex(i)
			if _, kind, _, name, _ := m.treeView.SelectedResource(); kind == "Deployment" && name == "web" {
				m.treeView.ToggleSelection()
			}
		}
		m.treeView.SetSelectedIndex(0)
	})},
}

func h3SortResourceTargets(m *Model) {
	ts := m.state.Modals.ResourceSyncTargets
	sort.Slice(ts, func(i, j int) bool { return ts[i].Kind+"/"+ts[i].Name < ts[j].Kind+"/"+ts[j].Name })
}

func h3ResourceSyncCall(t *testing.T, m *Model) string {
	t.Helper()
	r := charStepResult{head: "== handleResourceSync()\n", before: charDump(m), m: m}
	r.next, r.cmd = m.handleResourceSync()
	h3SortResourceTargets(m)
	return charBlock(t, r, charCmd(t, r.cmd, true))
}

func TestChar_H3_ResourceSync(t *testing.T) {
	var b strings.Builder
	for _, c := range h3ResourceSyncCases {
		m := h3TreeModel()
		h3StaleSyncTarget(m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3ResourceSyncCall(t, m))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_h3_resource_sync", b.String())
}

func h3ConfirmResourceSyncModel() *Model {
	m := h3TreeModel()
	m.state.Mode = model.ModeConfirmResourceSync
	m.state.Modals.ResourceSyncAppName = charStr("api")
	m.state.Modals.ResourceSyncTargets = []model.ResourceSyncTarget{
		{AppName: "api", Group: "apps", Kind: "Deployment", Namespace: "api", Name: "api"},
	}
	m.state.Modals.ResourceSyncError = charStr("old error")
	return m
}

func h3Loading(m *Model) { m.state.Modals.ResourceSyncLoading = true }

func h3ResourceOptions(m *Model) {
	m.state.Modals.ResourceSyncPrune = true
	m.state.Modals.ResourceSyncForce = true
}

var h3ConfirmResourceSyncCases = []h3KeyCase{
	{"q", h3Loading, "q"},
	{"esc", h3Both(h3Loading, h3ResourceOptions), "esc"},
	{"ctrl+c", h3Loading, "ctrl+c"},
	{"left on Cancel", h3Sel(1), "left"},
	{"left on Sync", h3Sel(0), "left"},
	{"h on Cancel", h3Sel(1), "h"},
	{"left on a stray index 2", h3Sel(2), "left"},
	{"right on Sync", h3Sel(0), "right"},
	{"right on Cancel", h3Sel(1), "right"},
	{"l on Sync", h3Sel(0), "l"},
	{"right on a stray index -1", h3Sel(-1), "right"},
	{"enter on Cancel", h3Both(h3Sel(1), h3Both(h3Loading, h3ResourceOptions)), "enter"},
	{"enter on Sync", h3Sel(0), "enter"},
	{"enter on a stray index 2", h3Sel(2), "enter"},
	{"y", h3NoSetup, "y"},
	{"y on Cancel", h3Sel(1), "y"},
	{"y with prune and force", h3ResourceOptions, "y"},
	{"y with prune only", func(m *Model) { m.state.Modals.ResourceSyncPrune = true }, "y"},
	{"y with no targets", func(m *Model) { m.state.Modals.ResourceSyncTargets = nil }, "y"},
	{"p", h3NoSetup, "p"},
	{"p with prune on", func(m *Model) { m.state.Modals.ResourceSyncPrune = true }, "p"},
	{"f", h3NoSetup, "f"},
	{"f with force on", func(m *Model) { m.state.Modals.ResourceSyncForce = true }, "f"},
	{"d does nothing", h3NoSetup, "d"},
	{"unknown key", h3ResourceOptions, "x"},
}

func TestChar_H3_ConfirmResourceSyncKeys(t *testing.T) {
	var b strings.Builder
	for _, c := range h3ConfirmResourceSyncCases {
		m := h3ConfirmResourceSyncModel()
		apiLog := h3API(t, m)
		c.setup(m)
		key := c.key
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h3Call{fmt.Sprintf("handleConfirmResourceSyncKeys(%q)", key), func() (tea.Model, tea.Cmd) {
			return m.handleConfirmResourceSyncKeys(charKey(key))
		}}))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h3_confirm_resource_sync_keys", b.String())
}

var h3ResourceSyncFlows = []h3Flow{
	{"Deployment: s then y", h3TreeCursor(1), []string{"s", "y"}},
	{"Missing ConfigMap: s, p, f, enter", h3TreeCursor(2), []string{"s", "p", "f", "enter"}},
	{"Deployment: s, right, enter", h3TreeCursor(1), []string{"s", "right", "enter"}},
	{"child app web in team-b: s, p, y", h3TreeCursor(4), []string{"s", "p", "y"}},
	{"app root: s, d, y", h3TreeCursor(0), []string{"s", "d", "y"}},
	{"child tree Deployment web: s, y", h3Both(h3ChildTree, func(m *Model) {
		for i := 0; i < m.treeView.VisibleCount(); i++ {
			m.treeView.SetSelectedIndex(i)
			if _, kind, _, name, _ := m.treeView.SelectedResource(); kind == "Deployment" && name == "web" {
				return
			}
		}
	}), []string{"s", "y"}},
}

func TestChar_H3_ResourceSyncFlows(t *testing.T) {
	var b strings.Builder
	for _, f := range h3ResourceSyncFlows {
		m := h3TreeModel()
		apiLog := h3API(t, m)
		f.setup(m)
		fmt.Fprintf(&b, "### %s\n", f.name)
		b.WriteString(h3Keys(t, m, f.keys...))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h3_resource_sync_flows", b.String())
}

func TestChar_H3_ResourceSyncCapturesEpochAndServer(t *testing.T) {
	var b strings.Builder
	m := h3TreeModel()
	oldLog := h3API(t, m)
	m.switchEpoch = 3
	m.treeView.SetSelectedIndex(1)
	b.WriteString(h3Keys(t, m, "s"))
	m.state.Navigation.LastEscPressed = 0
	_, cmd := m.handleKeyMsg(charKey("y"))
	newLog := h3API(t, m)
	m.switchEpoch = 4
	msg := charRunWithTimeout(t, cmd)
	b.WriteString("old server " + h3Requests(oldLog))
	b.WriteString("new server " + h3Requests(newLog))
	b.WriteString(charStep(t, m, msg))
	compareWithGolden(t, "char_h3_resource_sync_epoch", b.String())
}

type h3RefreshCase struct {
	name  string
	setup func(m *Model)
	arg   string
	hard  bool
}

func h3TreeOf(name string, ns *string) func(m *Model) {
	return func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: name, AppNamespace: ns}
		m.treeView = treeview.NewTreeView(100, 30)
		m.treeView.SetAppMeta(name, "Healthy", "Synced")
	}
}

var h3RefreshCases = []h3RefreshCase{
	{"tree view without a tree", func(m *Model) { m.state.Navigation.View = model.ViewTree }, "", false},
	{"tree view, tree without app name", h3Both(h3TreeOf("api", charStr("argocd")), h3EmptyTree), "", false},
	{"tree of api", h3TreeOf("api", charStr("argocd")), "", false},
	{"tree of api, hard", h3TreeOf("api", charStr("argocd")), "", true},
	{"tree of the last-listed web", h3TreeOf("web", charStr("team-b")), "", false},
	{"tree of the last-listed web, hard, arg worker", h3TreeOf("web", charStr("team-b")), "worker", true},
	{"tree of an app not in the list", h3TreeOf("ghost", charStr("argocd")), "", false},
	{"tree of a name that differs in case", h3TreeOf("API", nil), "", false},
	{"apps view, arg api", h3NoSetup, "api", false},
	{"apps view, arg API, hard", h3NoSetup, "API", true},
	{"apps view, arg web", h3NoSetup, "web", false},
	{"apps view, arg web, hard, cursor on the last-listed web", h3Cursor(2), "web", true},
	{"apps view, unknown arg", h3NoSetup, "nope", false},
	{"apps view, unknown arg, hard", h3NoSetup, "nope", true},
	{"projects view, arg worker", h3InView(model.ViewProjects), "worker", false},
	{"apps view, arg overrides 2 selected", h3Selected("api", "worker"), "web", false},
	{"apps view, 2 selected", h3Selected("api", "worker"), "", false},
	{"apps view, 2 selected, hard", h3Selected("api", "worker"), "", true},
	{"apps view, 3 selected with a web", h3Selected("api", "worker", "web"), "", false},
	{"projects view, 2 selected", h3Both(h3InView(model.ViewProjects), h3Selected("api", "worker")), "", true},
	{"apps view, 1 selected, cursor elsewhere", h3Both(h3Selected("worker"), h3Cursor(0)), "", false},
	{"apps view, 1 true and 1 false entry", func(m *Model) {
		m.state.Selections.SelectedApps = map[string]bool{charCheckKey("api"): false, charCheckKey("worker"): true}
	}, "", true},
	{"apps view, only false entries, cursor on row 0", func(m *Model) {
		m.state.Selections.SelectedApps = map[string]bool{charCheckKey("api"): false, charCheckKey("worker"): false}
	}, "", false},
	{"projects view, 1 selected", h3Both(h3InView(model.ViewProjects), h3Selected("worker")), "", false},
	{"apps view, 1 selected app that is gone", h3Selected("ghost"), "", false},
	{"apps view, cursor on row 0", h3Cursor(0), "", false},
	{"apps view, cursor on the last-listed web, hard", h3Cursor(2), "", true},
	{"apps view, cursor on the last row", h3Cursor(3), "", false},
	{"apps view, cursor past the end", h3Cursor(4), "", false},
	{"apps view, filter leaves worker only", func(m *Model) { m.state.UI.ActiveFilter = "worker" }, "", false},
	{"apps view, no apps", func(m *Model) { m.state.Apps = nil; m.state.Index = nil }, "", false},
	{"projects view, nothing selected", h3InView(model.ViewProjects), "", false},
	{"clusters view, nothing selected, hard", h3InView(model.ViewClusters), "", true},
}

func TestChar_H3_RefreshCommand(t *testing.T) {
	var b strings.Builder
	for _, c := range h3RefreshCases {
		m := h3Model()
		apiLog := h3API(t, m)
		c.setup(m)
		arg, hard := c.arg, c.hard
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h3Call{fmt.Sprintf("handleRefreshCommand(%q, %t)", arg, hard), func() (tea.Model, tea.Cmd) {
			return m.handleRefreshCommand(arg, hard)
		}}))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h3_refresh", b.String())
}

func TestChar_H3_RefreshWithoutServer(t *testing.T) {
	var b strings.Builder
	m := h3Model()
	b.WriteString(h3Direct(t, m, h3Call{"handleRefreshCommand(\"api\", false)", func() (tea.Model, tea.Cmd) {
		return m.handleRefreshCommand("api", false)
	}}))
	m.state.Selections.SelectedApps = charCheckSet("api", "worker")
	b.WriteString(h3Direct(t, m, h3Call{"handleRefreshCommand(\"\", true)", func() (tea.Model, tea.Cmd) {
		return m.handleRefreshCommand("", true)
	}}))
	compareWithGolden(t, "char_h3_refresh_no_server", b.String())
}

func TestChar_H3_RefreshCapturesServer(t *testing.T) {
	var b strings.Builder
	m := h3Model()
	oldLog := h3API(t, m)
	m.switchEpoch = 3
	_, cmd := m.handleRefreshCommand("worker", true)
	newLog := h3API(t, m)
	m.switchEpoch = 4
	m.state.Apps = m.state.Apps[:2]
	msg := charRunWithTimeout(t, cmd)
	b.WriteString("old server " + h3Requests(oldLog))
	b.WriteString("new server " + h3Requests(newLog))
	b.WriteString(charStep(t, m, msg))
	compareWithGolden(t, "char_h3_refresh_server", b.String())
}

func TestChar_H3_RefreshThroughTheCommandBar(t *testing.T) {
	var b strings.Builder
	for _, line := range []string{"refresh web", "refresh! api", "refresh"} {
		m := h3Model()
		apiLog := h3API(t, m)
		m.state.Navigation.SelectedIdx = 2
		m.state.Mode = model.ModeCommand
		m.inputComponents.FocusCommandInput()
		m.inputComponents.SetCommandValue(line)
		fmt.Fprintf(&b, "### :%s\n", line)
		b.WriteString(h3Key(t, m, "enter"))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h3_refresh_command_bar", b.String())
}
