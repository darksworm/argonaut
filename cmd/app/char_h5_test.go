package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func h5API(t *testing.T, m *Model) *charAPILog {
	t.Helper()
	t.Setenv("ARGONAUT_RETRY_MAX_ATTEMPTS", "2")
	t.Setenv("ARGONAUT_RETRY_INITIAL_DELAY", "10ms")
	srv, apiLog := charAPI(t)
	for _, name := range []string{"web", "api", "worker", "ghost"} {
		base := "/api/v1/applications/" + name
		apiLog.answer("GET "+base, http.StatusOK, `{"metadata":{"name":"`+name+`"},"spec":{},"status":{}}`)
		apiLog.answer("GET "+base+"/resource-tree", http.StatusOK, `{"nodes":[]}`)
		apiLog.answer("GET "+base+"/managed-resources", http.StatusOK, `{"items":[]}`)
	}
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	m.switchEpoch = 7
	return apiLog
}

type h5LogBuffer struct {
	buf strings.Builder
}

func h5Logs(t *testing.T) *h5LogBuffer {
	t.Helper()
	logs := &h5LogBuffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(&logs.buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return logs
}

var h5LogList = regexp.MustCompile(`selected_apps="?\[([^\]]*)\]"?`)

func h5SortLogList(line string) string {
	return h5LogList.ReplaceAllStringFunc(line, func(s string) string {
		inner := h5LogList.FindStringSubmatch(s)[1]
		names := strings.Fields(inner)
		sort.Strings(names)
		return "selected_apps=[" + strings.Join(names, " ") + "]"
	})
}

func (l *h5LogBuffer) take(components ...string) string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		for _, c := range components {
			if strings.Contains(line, "component="+c) {
				out = append(out, h5SortLogList(line))
			}
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

type h5Case struct {
	name  string
	setup func(t *testing.T, m *Model)
}

func h5Do(fns ...func(m *Model)) func(t *testing.T, m *Model) {
	return func(_ *testing.T, m *Model) {
		for _, f := range fns {
			f(m)
		}
	}
}

func h5ReindexApps(m *Model) { m.state.Index = model.BuildAppIndex(m.state.Apps) }

func h5NoApps(m *Model) {
	m.state.Apps = nil
	m.state.Index = nil
}

func h5TeamBFirst(m *Model) {
	apps := m.state.Apps
	apps[0], apps[3] = apps[3], apps[0]
	h5ReindexApps(m)
}

func h5AppSets(m *Model) {
	m.state.Apps[0].ApplicationSet = charStr("set-web")
	m.state.Apps[2].ApplicationSet = charStr("set-batch")
	h5ReindexApps(m)
}

func h5Filter(f string) func(m *Model) {
	return func(m *Model) { m.state.UI.ActiveFilter = f }
}

func h5Selected(sel map[string]bool) func(m *Model) {
	return func(m *Model) { m.state.Selections.SelectedApps = sel }
}

var h5UpperScopes = map[model.View][2]map[string]bool{
	model.ViewClusters:        {h5Set("old-cluster"), h5Set("old-ns")},
	model.ViewNamespaces:      {h5Set("prod"), h5Set("old-ns")},
	model.ViewProjects:        {h5Set("in-cluster", "prod"), h5Set("api", "jobs")},
	model.ViewApplicationSets: {h5Set("old-cluster"), h5Set("old-ns")},
}

func h5Stale(view model.View) func(m *Model) {
	return func(m *Model) {
		m.state.Navigation.View = view
		upper := h5UpperScopes[view]
		m.state.Selections.ScopeClusters = upper[0]
		m.state.Selections.ScopeNamespaces = upper[1]
		m.state.Selections.ScopeProjects = h5Set("old-project")
		m.state.Selections.ScopeApplicationSets = h5Set("old-set")
		m.state.Selections.SelectedApps = h5Set("old-app")
		m.state.UI.SearchQuery = "old-search"
		m.listNav.SetItemCount(10)
		m.listNav.SetCursor(3)
	}
}

type h5Probe struct {
	oldDone chan struct{}
	calls   []string
}

func h5PrepareTree(t *testing.T, m *Model) *h5Probe {
	t.Helper()
	p := &h5Probe{oldDone: m.treeStreamDone}
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "stale", AppNamespace: charStr("stale-ns")}
	m.rollbackWatchApp = &model.TreeAppInfo{Name: "stale-watch"}
	m.treeView = m.newTreeView()
	m.treeView.SetSize(10, 5)
	m.treeView.SetAppMeta("stale", "Healthy", "Synced")
	m.treeNav.SetItemCount(10)
	m.treeNav.SetCursor(4)
	m.treeWatchCleanups = []func(){func() {
		p.calls = append(p.calls, fmt.Sprintf("tree watcher stopped in view %s", m.state.Navigation.View))
	}}
	m.treeStream <- model.ResourceTreeStreamMsg{AppName: "marker"}
	t.Cleanup(func() { m.cleanupTreeWatchers() })
	return p
}

func (p *h5Probe) report(m *Model) string {
	var b strings.Builder
	for _, c := range p.calls {
		b.WriteString(c + "\n")
	}
	closed := false
	select {
	case <-p.oldDone:
		closed = true
	default:
	}
	fmt.Fprintf(&b, "old tree done closed: %t, replaced: %t\n", closed, m.treeStreamDone != p.oldDone)
	return "probe:\n" + charIndent(b.String())
}

func h5TreeMsg(msg tea.Msg) string {
	switch x := msg.(type) {
	case model.ResourceTreeLoadedMsg:
		return fmt.Sprintf("ResourceTreeLoadedMsg app=%s ns=%q health=%s sync=%s epoch=%d tree=%s resources=%d",
			x.AppName, x.AppNamespace, x.Health, x.Sync, x.SwitchEpoch, x.TreeJSON, len(x.ResourcesJSON))
	case model.ResourceTreeStreamMsg:
		return fmt.Sprintf("ResourceTreeStreamMsg app=%s", x.AppName)
	case nil:
		return "nil"
	}
	return strings.TrimSuffix(strings.TrimPrefix(charMsgHead(msg), "== msg "), "\n")
}

func h5TreeCmds(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "cmds: nil\n"
	}
	msg := charRunWithTimeout(t, cmd)
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return "cmds: one\n  -> " + h5TreeMsg(msg) + "\n"
	}
	var loads, rest []string
	for i, c := range batch {
		switch {
		case i == len(batch)-1:
			rest = append(rest, "consume -> "+h5TreeMsg(charRunWithTimeout(t, c)))
		case i%2 == 0:
			loads = append(loads, "load -> "+h5TreeMsg(charRunWithTimeout(t, c)))
		default:
			rest = append(rest, "watch: set, not run")
		}
	}
	sort.Strings(loads)
	return fmt.Sprintf("cmds: batch of %d\n", len(batch)) + charIndent(strings.Join(append(loads, rest...), "\n"))
}

func h5Peek(t *testing.T, m *Model, head string, run func() (tea.Model, tea.Cmd)) (string, tea.Cmd) {
	t.Helper()
	r := charStepResult{head: "== " + head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = run()
	return charBlock(t, r, charCmd(t, r.cmd, false)), r.cmd
}

var h5OpenResourcesCases = []h5Case{
	{"cursor on row 0 (api)", h5Do()},
	{"cursor on the first-listed web (team-a)", h5Do(h3Cursor(1))},
	{"cursor on the last-listed web (team-b)", h5Do(h3Cursor(2))},
	{"cursor on the last row", h5Do(h3Cursor(3))},
	{"1 checked (worker), cursor on api", h5Do(h3Selected("worker"))},
	{"1 true and 1 false entry, cursor on web team-b", h5Do(h5Selected(map[string]bool{charCheckKey("api"): true, charCheckKey("worker"): false}), h3Cursor(2))},
	{"only false entries", h5Do(h5Selected(map[string]bool{charCheckKey("api"): false, charCheckKey("worker"): false}), h3Cursor(3))},
	{"2 checked (api, worker)", h5Do(h3Selected("api", "worker"))},
	{"2 checked, ghost is not in the list", h5Do(h3Selected("ghost", "worker"))},
	{"2 checked (web, worker): first-listed web is team-a", h5Do(h3Selected("web", "worker"))},
	{"2 checked (web of team-a, worker): team-b listed first", h5Do(h5TeamBFirst, h3Selected("web", "worker"))},
	{"3 checked", h5Do(h3Selected("api", "web", "worker"))},
	{"2 checked in the clusters view", h5Do(h3InView(model.ViewClusters), h3Selected("api", "worker"))},
	{"cursor past the end", h5Do(h3Cursor(4))},
	{"no apps", h5Do(h5NoApps)},
	{"filter leaves worker only", h5Do(h5Filter("worker"))},
	{"cursor on a non-app row (clusters view)", h5Do(h3InView(model.ViewClusters))},
	{"no server, cursor on api", func(_ *testing.T, m *Model) { m.state.Server = nil }},
}

func h5RunOpenResources(t *testing.T, m *Model, head string, run func() (tea.Model, tea.Cmd)) string {
	t.Helper()
	p := h5PrepareTree(t, m)
	block, cmd := h5Peek(t, m, head, run)
	return block + p.report(m) + h5TreeCmds(t, cmd)
}

func TestChar_H5_OpenResources(t *testing.T) {
	var b strings.Builder
	for _, c := range h5OpenResourcesCases {
		m := h3Model()
		apiLog := h5API(t, m)
		c.setup(t, m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h5RunOpenResources(t, m, "handleOpenResourcesForSelection()", m.handleOpenResourcesForSelection))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h5_open_resources", b.String())
}

type h5NavStub struct {
	services.NavigationService
	update  *services.NavigationUpdate
	cleared map[string]interface{}
	calls   []string
}

func (s *h5NavStub) DrillDown(view model.View, item interface{}, items []interface{}, idx int) *services.NavigationUpdate {
	s.calls = append(s.calls, fmt.Sprintf("DrillDown(%s, %v, %d items, %d)", view, item, len(items), idx))
	return s.update
}

func (s *h5NavStub) ClearLowerLevelSelections(view model.View) map[string]interface{} {
	s.calls = append(s.calls, fmt.Sprintf("ClearLowerLevelSelections(%s)", view))
	return s.cleared
}

func h5View(v model.View) *model.View { return &v }

func h5Set(names ...string) map[string]bool {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	return set
}

func h5Stub(update *services.NavigationUpdate, cleared map[string]interface{}) func(t *testing.T, m *Model) {
	return func(_ *testing.T, m *Model) {
		h5Stale(model.ViewClusters)(m)
		m.state.Navigation.SelectedIdx = 1
		m.navigationService = &h5NavStub{NavigationService: services.NewNavigationService(), update: update, cleared: cleared}
	}
}

func h5WatchScope(projects ...string) func(m *Model) {
	return func(m *Model) { m.watchScopeProjects = projects }
}

func h5Contexts(cursor int, current string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		m.state.Navigation.View = model.ViewContexts
		m.state.ContextNames = []string{"dev", "prod", "stage"}
		m.state.Navigation.SelectedIdx = cursor
		m.currentContextName = current
		m.argoConfigPath = filepath.Join(t.TempDir(), "missing-argocd-config")
	}
}

var h5ClearedAll = map[string]interface{}{
	"scopeNamespaces": h5Set("c-ns"),
	"scopeProjects":   h5Set("c-project"),
	"selectedApps":    h5Set("c-app"),
}

var h5DrillCases = []h5Case{
	{"contexts: cursor on prod", h5Contexts(1, "prod")},
	{"contexts: cursor on dev", h5Contexts(0, "dev")},
	{"contexts: cursor past the end", h5Contexts(3, "prod")},
	{"contexts: empty list", func(t *testing.T, m *Model) {
		h5Contexts(0, "prod")(t, m)
		m.state.ContextNames = nil
	}},
	{"apps: cursor on the last-listed web", h5Do(h3Cursor(2))},
	{"apps: 2 checked", h5Do(h3Selected("api", "worker"))},
	{"apps: cursor past the end", h5Do(h3Cursor(4))},
	{"clusters: cursor on prod", h5Do(h5Stale(model.ViewClusters), h3Cursor(1))},
	{"clusters: cursor past the end", h5Do(h5Stale(model.ViewClusters), h3Cursor(2))},
	{"clusters: empty list", h5Do(h5Stale(model.ViewClusters), h5NoApps)},
	{"clusters: filter prod, cursor on row 0", h5Do(h5Stale(model.ViewClusters), h5Filter("prod"))},
	{"clusters: old project scope that the watch uses", h5Do(h5Stale(model.ViewClusters), h5WatchScope("old-project"))},
	{"namespaces: cursor on row 1", h5Do(h5Stale(model.ViewNamespaces), h3Cursor(1))},
	{"namespaces: cursor past the end", h5Do(h5Stale(model.ViewNamespaces), h3Cursor(3))},
	{"namespaces: empty list", h5Do(h5Stale(model.ViewNamespaces), h5NoApps)},
	{"projects: cursor on batch, the scope changes", h5Do(h5Stale(model.ViewProjects))},
	{"projects: cursor on shop, the watch already has shop", h5Do(h5Stale(model.ViewProjects), h3Cursor(1), h5WatchScope("shop"))},
	{"projects: cursor past the end", h5Do(h5Stale(model.ViewProjects), h3Cursor(2))},
	{"projects: empty list", h5Do(h5Stale(model.ViewProjects), h5NoApps)},
	{"application sets: cursor on row 1", h5Do(h5AppSets, h5Stale(model.ViewApplicationSets), h3Cursor(1))},
	{"application sets: cursor past the end", h5Do(h5AppSets, h5Stale(model.ViewApplicationSets), h3Cursor(2))},
	{"application sets: empty list", h5Do(h5Stale(model.ViewApplicationSets))},
	{"tree view: no list items", h5Do(h3InView(model.ViewTree))},
	{"stub: nil result", h5Stub(nil, h5ClearedAll)},
	{"stub: new view only", h5Stub(&services.NavigationUpdate{NewView: h5View(model.ViewProjects)}, h5ClearedAll)},
	{"stub: scope clusters only", h5Stub(&services.NavigationUpdate{ScopeClusters: h5Set("r-cluster")}, h5ClearedAll)},
	{"stub: scope namespaces only", h5Stub(&services.NavigationUpdate{ScopeNamespaces: h5Set("r-ns")}, h5ClearedAll)},
	{"stub: scope projects only, the scope changes", h5Stub(&services.NavigationUpdate{ScopeProjects: h5Set("r-project")}, h5ClearedAll)},
	{"stub: scope application sets only", h5Stub(&services.NavigationUpdate{ScopeApplicationSets: h5Set("r-set")}, h5ClearedAll)},
	{"stub: selected apps only", h5Stub(&services.NavigationUpdate{SelectedApps: h5Set("r-app")}, h5ClearedAll)},
	{"stub: empty sets are applied", h5Stub(&services.NavigationUpdate{ScopeClusters: map[string]bool{}, SelectedApps: map[string]bool{}}, h5ClearedAll)},
	{"stub: reset only", func(t *testing.T, m *Model) {
		h5Stub(&services.NavigationUpdate{ShouldResetNavigation: true}, h5ClearedAll)(t, m)
		m.state.UI.ActiveFilter = "r"
	}},
	{"stub: clear only", h5Stub(&services.NavigationUpdate{ShouldClearLowerLevelSelections: true}, h5ClearedAll)},
	{"stub: clear with selected apps only", h5Stub(&services.NavigationUpdate{ShouldClearLowerLevelSelections: true},
		map[string]interface{}{"selectedApps": h5Set("c-app")})},
	{"stub: clear with scope namespaces only", h5Stub(&services.NavigationUpdate{ShouldClearLowerLevelSelections: true},
		map[string]interface{}{"scopeNamespaces": h5Set("c-ns")})},
	{"stub: clear with scope projects only", h5Stub(&services.NavigationUpdate{ShouldClearLowerLevelSelections: true},
		map[string]interface{}{"scopeProjects": h5Set("c-project")})},
	{"stub: clear with values of the wrong type", h5Stub(&services.NavigationUpdate{ShouldClearLowerLevelSelections: true},
		map[string]interface{}{"scopeNamespaces": "c-ns", "scopeProjects": []string{"c-project"}, "selectedApps": map[string]string{"c-app": "x"}})},
	{"stub: clear with an empty map", h5Stub(&services.NavigationUpdate{ShouldClearLowerLevelSelections: true}, map[string]interface{}{})},
	{"stub: every field, the clear wins over the result", h5Stub(&services.NavigationUpdate{
		NewView: h5View(model.ViewNamespaces), ScopeClusters: h5Set("r-cluster"), ScopeNamespaces: h5Set("r-ns"),
		ScopeProjects: h5Set("r-project"), ScopeApplicationSets: h5Set("r-set"), SelectedApps: h5Set("r-app"),
		ShouldResetNavigation: true, ShouldClearLowerLevelSelections: true,
	}, h5ClearedAll)},
	{"stub: every field, the watch already has the new projects", func(t *testing.T, m *Model) {
		h5Stub(&services.NavigationUpdate{NewView: h5View(model.ViewApps), ScopeProjects: h5Set("r-project"),
			ShouldResetNavigation: true}, h5ClearedAll)(t, m)
		m.watchScopeProjects = []string{"r-project"}
	}},
}

func h5DrillCmd(t *testing.T, m *Model, cmd tea.Cmd) string {
	t.Helper()
	switch m.state.Navigation.View {
	case model.ViewContexts:
		return "cmd run: " + charCmd(t, cmd, true) + "\n"
	case model.ViewTree:
		return h5TreeCmds(t, cmd)
	}
	return ""
}

func TestChar_H5_DrillDown(t *testing.T) {
	var b strings.Builder
	for _, c := range h5DrillCases {
		m := h3Model()
		apiLog := h5API(t, m)
		logs := h5Logs(t)
		c.setup(t, m)
		p := h5PrepareTree(t, m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		block, cmd := h5Peek(t, m, "handleDrillDown()", m.handleDrillDown)
		b.WriteString(block + p.report(m) + h5DrillCmd(t, m, cmd))
		b.WriteString(logs.take("watch") + h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h5_drill_down", b.String())
}

func h5TreeOf(name string, ns *string) func(m *Model) {
	return func(m *Model) { m.state.UI.TreeApp = &model.TreeAppInfo{Name: name, AppNamespace: ns} }
}

func h5WebTree(m *Model) {
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("web", "Missing", "OutOfSync")
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "web-dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web", Namespace: charStr("web")},
	}})
}

func h5OwnerlessTree(m *Model) {
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.UpsertAppTree("", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "child-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "web", Namespace: charStr("team-b")},
		{UID: "dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "api", Namespace: charStr("api")},
	}})
}

func h5OldDiff(m *Model) {
	m.state.Diff = &model.DiffState{Title: "old", Content: []string{"old line"}, Offset: 3, SearchQuery: "q"}
}

func h5DiffItem(group, kind, ns, name string) string {
	return fmt.Sprintf(`{"group":%q,"kind":%q,"namespace":%q,"name":%q,"normalizedLiveState":"{\"v\":1}","predictedLiveState":"{\"v\":2}"}`,
		group, kind, ns, name)
}

func h5DiffAPI(t *testing.T, m *Model) *charAPILog {
	t.Helper()
	apiLog := h5API(t, m)
	apiItems := []string{
		h5DiffItem("apps", "Deployment", "api", "api"),
		h5DiffItem("", "ConfigMap", "api", "api-config"),
		h5DiffItem("", "Service", "api", "api-svc"),
		h5DiffItem("argoproj.io", "Application", "team-b", "web"),
	}
	apiLog.answer("GET /api/v1/applications/api/managed-resources", http.StatusOK, `{"items":[`+strings.Join(apiItems, ",")+`]}`)
	apiLog.answer("GET /api/v1/applications/web/managed-resources", http.StatusOK,
		`{"items":[`+h5DiffItem("apps", "Deployment", "web", "web")+`]}`)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", t.TempDir())
	return apiLog
}

var h5ResourceDiffCases = []h5Case{
	{"no tree view", h5Do(func(m *Model) { m.treeView = nil })},
	{"empty tree", h5Do(h3EmptyTree)},
	{"root, no diff state", h5Do()},
	{"root, old diff state", h5Do(h5OldDiff)},
	{"root, no tree app", h5Do(h4NoTreeApp)},
	{"root of web, tree app web in team-a", h5Do(h5WebTree, h5TreeOf("web", charStr("team-a")))},
	{"root of web, tree app web in team-b", h5Do(h5WebTree, h5TreeOf("web", charStr("team-b")))},
	{"child app with a parent", h5Do(h3TreeCursor(4))},
	{"child app with a parent, old diff state", h5Do(h3TreeCursor(4), h5OldDiff)},
	{"child app, no tree app", h5Do(h3TreeCursor(4), h4NoTreeApp)},
	{"child app, tree app web in team-b", h5Do(h3TreeCursor(4), h5TreeOf("web", charStr("team-b")))},
	{"child app without a parent", h5Do(h5OwnerlessTree, h3TreeCursor(2))},
	{"child app without a parent, old diff state", h5Do(h5OwnerlessTree, h3TreeCursor(2), h5OldDiff)},
	{"root without a name", h5Do(h5OwnerlessTree, h3TreeCursor(0))},
	{"resource, tree app api", h5Do(h3TreeCursor(3))},
	{"resource, tree app api, old diff state", h5Do(h3TreeCursor(3), h5OldDiff)},
	{"resource with a group, tree app api", h5Do(h3TreeCursor(1))},
	{"missing resource, tree app api", h5Do(h3TreeCursor(2))},
	{"resource, no tree app, tree-view app name api", h5Do(h3TreeCursor(3), h4NoTreeApp)},
	{"resource, tree app without namespace", h5Do(h3TreeCursor(3), h5TreeOf("api", nil))},
	{"resource, no tree app and no tree-view app name", h5Do(h5OwnerlessTree, h3TreeCursor(1), h4NoTreeApp)},
	{"resource, tree app with empty name, tree-view app name api", h5Do(h3TreeCursor(3), h5TreeOf("", charStr("team-a")))},
	{"resource, tree app web in team-b over the tree of api", h5Do(h3TreeCursor(3), h5TreeOf("web", charStr("team-b")))},
	{"resource of web, tree app web in team-a", h5Do(h5WebTree, h3TreeCursor(1), h5TreeOf("web", charStr("team-a")))},
	{"resource of web, tree app web in team-b", h5Do(h5WebTree, h3TreeCursor(1), h5TreeOf("web", charStr("team-b")))},
	{"root of the child tree web, tree app api", h5Do(h3ChildTree, h3TreeCursor(5))},
	{"root of the child tree web, no tree app", h5Do(h3ChildTree, h3TreeCursor(5), h4NoTreeApp)},
	{"resource of the child tree web, tree app api", h5Do(h3ChildTree, h3TreeCursor(6))},
	{"resource of the child tree web, no tree app", h5Do(h3ChildTree, h3TreeCursor(6), h4NoTreeApp)},
	{"no server, root", h5Do(func(m *Model) { m.state.Server = nil })},
	{"no server, resource", h5Do(h3TreeCursor(3), func(m *Model) { m.state.Server = nil })},
}

func TestChar_H5_ResourceDiff(t *testing.T) {
	var b strings.Builder
	for _, c := range h5ResourceDiffCases {
		m := h3TreeModel()
		apiLog := h5DiffAPI(t, m)
		c.setup(t, m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		if m.treeView != nil {
			b.WriteString("rows:\n" + charIndent(h3TreeRows(m)))
		}
		b.WriteString(h3Direct(t, m, h3Call{"handleResourceDiff()", func() (tea.Model, tea.Cmd) { return m.handleResourceDiff() }}))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h5_resource_diff", b.String())
}

var h5OpenDiffCases = []h5Case{
	{"1 checked web: the first-listed web is team-a", h5Do(h3Selected("web"))},
	{"1 checked web of team-a: team-b listed first", h5Do(h5TeamBFirst, h3Selected("web"))},
	{"1 checked ghost, not in the list", h5Do(h3Selected("ghost"))},
	{"1 checked worker, cursor on api", h5Do(h3Selected("worker"))},
	{"1 checked worker, old diff state", h5Do(h3Selected("worker"), h5OldDiff)},
	{"1 checked in the clusters view", h5Do(h3InView(model.ViewClusters), h3Selected("api"))},
	{"1 true and 1 false entry", h5Do(h5Selected(map[string]bool{charCheckKey("api"): false, charCheckKey("worker"): true}))},
	{"2 checked", h5Do(h3Selected("api", "worker"))},
	{"2 checked, old diff state", h5Do(h3Selected("api", "worker"), h5OldDiff)},
	{"only false entries, cursor on the last-listed web", h5Do(h5Selected(map[string]bool{charCheckKey("api"): false}), h3Cursor(2))},
	{"cursor on row 0 (api)", h5Do()},
	{"cursor on the first-listed web", h5Do(h3Cursor(1))},
	{"cursor on the last-listed web", h5Do(h3Cursor(2))},
	{"cursor on the last row, old diff state", h5Do(h3Cursor(3), h5OldDiff)},
	{"cursor past the end", h5Do(h3Cursor(4))},
	{"no apps", h5Do(h5NoApps)},
	{"filter leaves worker only", h5Do(h5Filter("worker"))},
	{"cursor on a non-app row (clusters view)", h5Do(h3InView(model.ViewClusters))},
	{"no server, cursor on api", h5Do(func(m *Model) { m.state.Server = nil })},
}

func TestChar_H5_OpenDiff(t *testing.T) {
	var b strings.Builder
	for _, c := range h5OpenDiffCases {
		m := h3Model()
		apiLog := h5API(t, m)
		logs := h5Logs(t)
		c.setup(t, m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h3Call{"handleOpenDiffForSelection()", m.handleOpenDiffForSelection}))
		b.WriteString(logs.take("diff") + h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h5_open_diff", b.String())
}

type h5KeyFlow struct {
	name  string
	model func() *Model
	setup func(m *Model)
	key   string
	cmds  string
}

var h5KeyFlows = []h5KeyFlow{
	{"enter in the projects view", h3Model, h3InView(model.ViewProjects), "enter", "peek"},
	{"enter in the apps view", h3Model, h3Cursor(2), "enter", "tree"},
	{"r in the apps view", h3Model, h3Cursor(1), "r", "tree"},
	{"r in the apps view, 2 checked", h3Model, h3Selected("web", "api"), "r", "tree"},
	{"d in the apps view", h3Model, h3Cursor(2), "d", "run"},
	{"d in the apps view, 1 checked", h3Model, h3Selected("web"), "d", "run"},
	{"d in the tree view on the root", h3TreeModel, h3TreeCursor(0), "d", "run"},
	{"d in the tree view on the child app", h3TreeModel, h3TreeCursor(4), "d", "run"},
	{"d in the tree view on a resource", h3TreeModel, h3TreeCursor(1), "d", "run"},
}

func h5FlowStep(t *testing.T, m *Model, f h5KeyFlow) string {
	t.Helper()
	run := func() (tea.Model, tea.Cmd) { return m.handleKeyMsg(charKey(f.key)) }
	head := fmt.Sprintf("key %q", f.key)
	switch f.cmds {
	case "tree":
		return h5RunOpenResources(t, m, head, run)
	case "run":
		block, cmd := h5Peek(t, m, head, run)
		return block + "cmd run: " + charCmd(t, cmd, true) + "\n"
	}
	block, _ := h5Peek(t, m, head, run)
	return block
}

func TestChar_H5_KeyFlows(t *testing.T) {
	var b strings.Builder
	for _, f := range h5KeyFlows {
		m := f.model()
		apiLog := h5API(t, m)
		f.setup(m)
		fmt.Fprintf(&b, "### %s\n", f.name)
		b.WriteString(h5FlowStep(t, m, f))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h5_key_flows", b.String())
}

type h5Capture struct {
	name  string
	model func() *Model
	setup func(m *Model)
	call  func(m *Model) tea.Cmd
}

var h5Captures = []h5Capture{
	{"open resources, cursor on the last-listed web", h3Model, h3Cursor(2), func(m *Model) tea.Cmd {
		_, cmd := m.handleOpenResourcesForSelection()
		return cmd
	}},
	{"open resources, 2 checked", h3Model, h3Selected("api", "worker"), func(m *Model) tea.Cmd {
		_, cmd := m.handleOpenResourcesForSelection()
		return cmd
	}},
	{"open diff, cursor on the last-listed web", h3Model, h3Cursor(2), func(m *Model) tea.Cmd {
		_, cmd := m.handleOpenDiffForSelection()
		return cmd
	}},
	{"resource diff, root", h3TreeModel, h3TreeCursor(0), func(m *Model) tea.Cmd {
		_, cmd := m.handleResourceDiff()
		return cmd
	}},
	{"resource diff, child app", h3TreeModel, h3TreeCursor(4), func(m *Model) tea.Cmd {
		_, cmd := m.handleResourceDiff()
		return cmd
	}},
	{"resource diff, resource", h3TreeModel, h3TreeCursor(1), func(m *Model) tea.Cmd {
		_, cmd := m.handleResourceDiff()
		return cmd
	}},
}

func h5Retarget(m *Model) {
	m.switchEpoch = 8
	m.state.Apps = m.state.Apps[1:3]
	h5ReindexApps(m)
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.SelectedApps = charCheckSet("worker")
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "worker", AppNamespace: charStr("argocd")}
	if m.treeView != nil {
		m.treeView.SetSelectedIndex(2)
	}
}

func TestChar_H5_CommandsCaptureEpochAndTarget(t *testing.T) {
	var b strings.Builder
	for _, c := range h5Captures {
		m := c.model()
		oldLog := h5DiffAPI(t, m)
		m.switchEpoch = 3
		c.setup(m)
		cmd := c.call(m)
		newLog := h5DiffAPI(t, m)
		h5Retarget(m)
		m.treeStream <- model.ResourceTreeStreamMsg{AppName: "marker"}
		t.Cleanup(func() { m.cleanupTreeWatchers() })
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h5TreeCmds(t, cmd))
		b.WriteString("old server " + h3Requests(oldLog))
		b.WriteString("new server " + h3Requests(newLog) + "\n")
	}
	compareWithGolden(t, "char_h5_capture", b.String())
}
