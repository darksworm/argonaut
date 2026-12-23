package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/config"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

type h6Env struct {
	dir      string
	pagerOut string
}

func h6Setup(t *testing.T) *h6Env {
	t.Helper()
	env := &h6Env{dir: t.TempDir()}
	t.Setenv("HOME", filepath.Join(env.dir, "home"))
	t.Setenv("KUBECONFIG", filepath.Join(env.dir, "missing-kubeconfig"))
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(env.dir, "config.toml"))
	t.Setenv("ARGONAUT_LOG_FILE", "")
	env.stubPager(t)
	return env
}

func (env *h6Env) mask(s string) string {
	return strings.ReplaceAll(s, env.dir, "$TMP")
}

func (env *h6Env) kubeconfig(t *testing.T, current string, contexts ...string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("apiVersion: v1\nkind: Config\n")
	if current != "" {
		b.WriteString("current-context: " + current + "\n")
	}
	if len(contexts) > 0 {
		b.WriteString("clusters:\n")
		for _, c := range contexts {
			fmt.Fprintf(&b, "- name: %s\n  cluster:\n    server: https://%s.example\n", c, c)
		}
		b.WriteString("users:\n- name: dev\n  user: {}\ncontexts:\n")
		for _, c := range contexts {
			fmt.Fprintf(&b, "- name: %s\n  context:\n    cluster: %s\n    user: dev\n", c, c)
		}
	}
	env.writeKubeconfig(t, b.String())
}

func (env *h6Env) writeKubeconfig(t *testing.T, content string) {
	t.Helper()
	path := filepath.Join(env.dir, "kubeconfig")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
}

func (env *h6Env) stubPager(t *testing.T) {
	t.Helper()
	bin := filepath.Join(env.dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	env.pagerOut = filepath.Join(env.dir, "pager-input")
	script := "#!/bin/sh\ncat > '" + env.pagerOut + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "less"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func (env *h6Env) pagerInput() string {
	data, err := os.ReadFile(env.pagerOut)
	if err != nil {
		return "pager: not run\n"
	}
	os.Remove(env.pagerOut)
	var b strings.Builder
	b.WriteString("pager input:\n")
	for _, line := range strings.Split(string(data), "\n") {
		b.WriteString("  " + strconv.Quote(env.mask(line)) + "\n")
	}
	return b.String()
}

func (env *h6Env) logFile(t *testing.T, content string) {
	t.Helper()
	path := filepath.Join(env.dir, "argonaut.log")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGONAUT_LOG_FILE", path)
}

func h6Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

func h6Block(t *testing.T, m *Model, head string, call func() (tea.Model, tea.Cmd), exec bool) string {
	t.Helper()
	r := charStepResult{head: head, before: charDump(m), m: m}
	r.next, r.cmd = call()
	return charBlock(t, r, charCmd(t, r.cmd, exec))
}

type h6Case struct {
	name  string
	setup func(t *testing.T, env *h6Env, m *Model)
	key   string
	exec  bool
}

type h6Handler func(m *Model) func(tea.KeyMsg) (tea.Model, tea.Cmd)

func h6RunKeys(t *testing.T, golden string, handler h6Handler, label string, start func(m *Model), cases []h6Case) {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		env := h6Setup(t)
		m := h6Model()
		start(m)
		if c.setup != nil {
			c.setup(t, env, m)
		}
		key := charKey(c.key)
		fn := handler(m)
		head := fmt.Sprintf("### %s\n== direct %s(%q)\n", c.name, label, c.key)
		b.WriteString(env.mask(h6Block(t, m, head, func() (tea.Model, tea.Cmd) { return fn(key) }, c.exec)))
		b.WriteString(env.pagerInput() + "\n")
	}
	compareWithGolden(t, golden, b.String())
}

func h6Do(fns ...func(m *Model)) func(t *testing.T, env *h6Env, m *Model) {
	return func(_ *testing.T, _ *h6Env, m *Model) {
		for _, f := range fns {
			f(m)
		}
	}
}

func h6Cursor(idx int) func(m *Model) {
	return func(m *Model) { m.state.Navigation.SelectedIdx = idx }
}

func h6Checked(names ...string) func(m *Model) {
	return func(m *Model) {
		m.state.Selections.SelectedApps = map[string]bool{}
		for _, n := range names {
			m.state.Selections.SelectedApps[charCheckKey(n)] = true
		}
	}
}

func h6View(v model.View) func(m *Model) {
	return func(m *Model) { m.state.Navigation.View = v }
}

func h6NoApps(m *Model) {
	m.state.Apps = nil
	m.state.Index = nil
}

func h6TeamBFirst(m *Model) {
	m.state.Apps[0], m.state.Apps[3] = m.state.Apps[3], m.state.Apps[0]
	m.state.Index = model.BuildAppIndex(m.state.Apps)
}

func h6CheckedRows(m *Model) string {
	var rows []string
	for _, app := range m.state.Apps {
		if model.HasInStringSet(m.state.Selections.SelectedApps, app.CheckKey()) {
			rows = append(rows, app.Name+"/"+h6NS(app.AppNamespace))
		}
	}
	return "checked rows: [" + strings.Join(rows, " ") + "]\n"
}

func h6CursorRow(m *Model) string {
	items := m.getVisibleItemsForCurrentView()
	idx := m.state.Navigation.SelectedIdx
	if idx >= len(items) {
		return fmt.Sprintf("cursor row: none (%d rows)\n", len(items))
	}
	if app, ok := items[idx].(model.App); ok {
		return fmt.Sprintf("cursor row: app %s/%s\n", app.Name, h6NS(app.AppNamespace))
	}
	return fmt.Sprintf("cursor row: %T %v\n", items[idx], items[idx])
}

func h6NS(ns *string) string {
	if ns == nil {
		return "<nil>"
	}
	return *ns
}

func TestChar_H6_ToggleSelection(t *testing.T) {
	cases := []struct {
		name  string
		setup []func(m *Model)
	}{
		{"apps: cursor 0, check", []func(m *Model){h6Cursor(0)}},
		{"apps: cursor 1, check", []func(m *Model){h6Cursor(1)}},
		{"apps: cursor 2, api checked, check", []func(m *Model){h6Cursor(2), h6Checked("api")}},
		{"apps: cursor 1, web and api checked, uncheck", []func(m *Model){h6Cursor(1), h6Checked("web", "api")}},
		{"apps: cursor 2, web and api checked, uncheck", []func(m *Model){h6Cursor(2), h6Checked("web", "api")}},
		{"apps: cursor 3, check", []func(m *Model){h6Cursor(3)}},
		{"apps: filter work, cursor 0", []func(m *Model){h6Cursor(0), func(m *Model) { m.state.UI.ActiveFilter = "work" }}},
		{"apps: cursor past the end", []func(m *Model){h6Cursor(4), h6Checked("api")}},
		{"apps: empty list", []func(m *Model){h6NoApps, h6Cursor(0)}},
		{"clusters: cursor on a cluster", []func(m *Model){h6View(model.ViewClusters), h6Cursor(0), h6Checked("api")}},
		{"namespaces: cursor on a namespace", []func(m *Model){h6View(model.ViewNamespaces), h6Cursor(1)}},
		{"projects: cursor on a project", []func(m *Model){h6View(model.ViewProjects), h6Cursor(0)}},
	}
	var b strings.Builder
	for _, c := range cases {
		h6Setup(t)
		m := h6Model()
		for _, f := range c.setup {
			f(m)
		}
		head := fmt.Sprintf("### %s\n%s== direct handleToggleSelection()\n", c.name, h6CursorRow(m))
		b.WriteString(h6Block(t, m, head, m.handleToggleSelection, false))
		b.WriteString(h6CheckedRows(m) + "\n")
	}
	compareWithGolden(t, "char_h6_toggle_selection", b.String())
}

func TestChar_H6_ToggleSelection_CheckThenUncheck(t *testing.T) {
	h6Setup(t)
	m := h6Model()
	var b strings.Builder
	for i, idx := range []int{1, 0, 2, 1} {
		m.state.Navigation.SelectedIdx = idx
		head := fmt.Sprintf("### step %d: cursor %d\n%s== direct handleToggleSelection()\n", i+1, idx, h6CursorRow(m))
		b.WriteString(h6Block(t, m, head, m.handleToggleSelection, false))
		b.WriteString(h6CheckedRows(m) + "\n")
	}
	compareWithGolden(t, "char_h6_toggle_check_uncheck", b.String())
}

func h6PaletteName() string {
	for _, name := range theme.Names() {
		if p, _ := theme.Get(name); reflect.DeepEqual(p, currentPalette) {
			return name
		}
	}
	return fmt.Sprintf("custom (accent %v)", currentPalette.Accent)
}

func h6ThemeStart(m *Model) {
	m.state.Mode = model.ModeTheme
	m.inputComponents.FocusCommandInput()
	m.inputComponents.SetCommandValue("theme")
	m.state.UI.Command = "theme"
	m.themeOptions = buildThemeOptions()
	m.themeNav.SetItemCount(len(m.themeOptions))
	m.themeNav.SetViewportHeight(10)
	m.themeNav.SetCursor(2)
	m.config = config.GetDefaultConfig()
	m.config.Appearance.Theme = "nord"
}

func h6Original(name string) func(m *Model) {
	return func(m *Model) { m.state.UI.ThemeOriginalName = name }
}

func h6NoThemeOptions(m *Model) {
	m.themeOptions = nil
	m.themeNav.SetCursor(0)
}

func h6ThemeCursor(idx int) func(m *Model) {
	return func(m *Model) { m.themeNav.SetCursor(idx) }
}

func h6UnwritableConfig(t *testing.T, env *h6Env, _ *Model) {
	t.Helper()
	blocker := filepath.Join(env.dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(blocker, "config.toml"))
}

func h6ReadOnlyConfigDir(t *testing.T, env *h6Env, _ *Model) {
	t.Helper()
	dir := filepath.Join(env.dir, "read-only")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(dir, "config.toml"))
}

func h6ConfigFile(env *h6Env) string {
	data, err := os.ReadFile(os.Getenv("ARGONAUT_CONFIG"))
	if err != nil {
		return "config file: none\n"
	}
	return "config file:\n" + charIndent(env.mask(string(data)))
}

func TestChar_H6_ThemeModeKeys(t *testing.T) {
	v10Theme(t)
	cases := []h6Case{
		{"esc, original nord", h6Do(h6Original("nord")), "esc", false},
		{"q, original nord", h6Do(h6Original("nord")), "q", false},
		{"esc, original monokai, options not loaded", h6Do(h6Original("monokai"), h6NoThemeOptions), "esc", false},
		{"esc, no original", h6Do(h6Original("")), "esc", false},
		{"q, no original", h6Do(h6Original("")), "q", false},
		{"enter on cursor 2, original nord", h6Do(h6Original("nord")), "enter", false},
		{"enter on cursor 5, no session config", h6Do(h6ThemeCursor(5), func(m *Model) { m.config = nil }), "enter", false},
		{"enter, options not loaded", h6Do(h6NoThemeOptions), "enter", false},
		{"enter, config path under a file", h6UnwritableConfig, "enter", false},
		{"enter, config dir read-only", h6ReadOnlyConfigDir, "enter", true},
		{"x, original nord", h6Do(h6Original("nord")), "x", false},
		{"x, options not loaded", h6Do(h6NoThemeOptions), "x", false},
		{"up, original nord", h6Do(h6Original("nord")), "up", false},
	}
	var b strings.Builder
	for _, c := range cases {
		env := h6Setup(t)
		m := h6Model()
		h6ThemeStart(m)
		c.setup(t, env, m)
		applyTheme(theme.FromName("dracula"))
		key := charKey(c.key)
		head := fmt.Sprintf("### %s\n== direct handleThemeModeKeys(%q)\n", c.name, c.key)
		b.WriteString(env.mask(h6Block(t, m, head, func() (tea.Model, tea.Cmd) { return m.handleThemeModeKeys(key) }, c.exec)))
		b.WriteString(fmt.Sprintf("palette: dracula -> %s\n", h6PaletteName()))
		b.WriteString(fmt.Sprintf("command input: %q focused=%v\n", m.inputComponents.GetCommandValue(), m.inputComponents.commandInput.Focused()))
		b.WriteString(h6ConfigFile(env) + "\n")
	}
	compareWithGolden(t, "char_h6_theme_mode_keys", b.String())
}

const h6LogText = "2026-12-18T10:00:00Z INFO starting component=app\n\n   \nplain words here\n2026-12-18T10:00:01Z ERROR failed err=\"boom\"\n"

func h6AuthStart(m *Model) { m.state.Mode = model.ModeAuthRequired }

func h6LogFile(content string) func(t *testing.T, env *h6Env, m *Model) {
	return func(t *testing.T, env *h6Env, _ *Model) { env.logFile(t, content) }
}

func h6LogEnv(value string) func(t *testing.T, env *h6Env, m *Model) {
	return func(t *testing.T, env *h6Env, _ *Model) {
		t.Setenv("ARGONAUT_LOG_FILE", strings.ReplaceAll(value, "$TMP", env.dir))
	}
}

func h6AuthKeys(m *Model) func(tea.KeyMsg) (tea.Model, tea.Cmd) { return m.handleAuthRequiredModeKeys }

func TestChar_H6_AuthRequiredModeKeys(t *testing.T) {
	v10Theme(t)
	h6RunKeys(t, "char_h6_auth_required_keys", h6AuthKeys, "handleAuthRequiredModeKeys", h6AuthStart, []h6Case{
		{"q", nil, "q", true},
		{"ctrl+c", nil, "ctrl+c", true},
		{"l, no log file name", h6LogEnv(""), "l", true},
		{"l, blank log file name", h6LogEnv("   "), "l", true},
		{"l, missing log file", h6LogEnv("$TMP/no-such.log"), "l", true},
		{"l, log file with blank and non-blank lines", h6LogFile(h6LogText), "l", true},
		{"l, empty log file", h6LogFile(""), "l", true},
		{"x", nil, "x", false},
		{"esc", nil, "esc", false},
	})
}

func h6ErrorStart(m *Model) {
	m.state.Mode = model.ModeError
	m.state.CurrentError = &model.ApiError{Message: "boom", StatusCode: 500}
	m.state.ErrorState = &model.ErrorState{
		Current:    &apperrors.ArgonautError{Code: "E1", Message: "current boom"},
		History:    []apperrors.ArgonautError{{Code: "E0", Message: "older"}},
		RetryCount: 2,
	}
}

func h6NoErrorState(m *Model) { m.state.ErrorState = nil }

func h6Both(a func(m *Model), b func(t *testing.T, env *h6Env, m *Model)) func(t *testing.T, env *h6Env, m *Model) {
	return func(t *testing.T, env *h6Env, m *Model) {
		a(m)
		b(t, env, m)
	}
}

func h6ErrorKeys(m *Model) func(tea.KeyMsg) (tea.Model, tea.Cmd) { return m.handleErrorModeKeys }

func TestChar_H6_ErrorModeKeys(t *testing.T) {
	v10Theme(t)
	h6RunKeys(t, "char_h6_error_keys", h6ErrorKeys, "handleErrorModeKeys", h6ErrorStart, []h6Case{
		{"q, 0 apps", h6Do(h6NoApps), "q", true},
		{"esc, 0 apps, no ErrorState", h6Do(h6NoApps, h6NoErrorState), "esc", true},
		{"q, apps, ErrorState set", nil, "q", false},
		{"esc, apps, ErrorState set", nil, "esc", false},
		{"q, apps, no ErrorState", h6Do(h6NoErrorState), "q", false},
		{"l, apps, ErrorState set, log file", h6LogFile(h6LogText), "l", true},
		{"l, 0 apps, no ErrorState, log file", h6Both(func(m *Model) { h6NoApps(m); h6NoErrorState(m) }, h6LogFile(h6LogText)), "l", true},
		{"l, no log file name", h6LogEnv(""), "l", true},
		{"l, missing log file", h6LogEnv("$TMP/no-such.log"), "l", true},
		{"l, empty log file", h6LogFile(""), "l", true},
		{"x", nil, "x", false},
		{"ctrl+c", nil, "ctrl+c", false},
	})
}

func h6App(name string, ns *string, cluster string) model.App {
	return model.App{Name: name, AppNamespace: ns, ClusterID: charStr(cluster), Project: charStr("shop")}
}

func h6FindLine(m *Model, name, ns string) string {
	got := m.findAppByNameAndNamespace(name, ns)
	where := "nil"
	for i := range m.state.Apps {
		if got == &m.state.Apps[i] {
			where = fmt.Sprintf("apps[%d] %s/%s", i, got.Name, h6NS(got.AppNamespace))
		}
	}
	if got != nil && where == "nil" {
		where = "a copy, not an element of state.Apps"
	}
	return fmt.Sprintf("find(%q, %q) -> %s\n", name, ns, where)
}

func TestChar_H6_FindAppByNameAndNamespace(t *testing.T) {
	lists := []struct {
		name  string
		apps  []model.App
		calls [][2]string
	}{
		{"nil namespace first", []model.App{
			h6App("web", nil, "c0"), h6App("web", charStr("team-a"), "c1"), h6App("api", charStr("argocd"), "c2"),
			h6App("web", charStr("team-b"), "c3"),
		}, [][2]string{
			{"web", ""}, {"web", "team-a"}, {"web", "team-b"}, {"web", "team-c"}, {"web", "argocd"},
			{"api", "argocd"}, {"api", ""}, {"api", "team-a"}, {"db", ""}, {"db", "argocd"}, {"", ""},
		}},
		{"namespaced web first, empty-string namespace later", []model.App{
			h6App("api", charStr("argocd"), "c0"), h6App("web", charStr("team-b"), "c1"), h6App("web", charStr(""), "c2"),
			h6App("web", charStr("team-a"), "c3"),
		}, [][2]string{{"web", ""}, {"web", "team-a"}, {"web", "team-b"}}},
		{"charApps", charApps(), [][2]string{{"web", ""}, {"web", "team-a"}, {"web", "team-b"}, {"worker", "argocd"}}},
		{"empty list", nil, [][2]string{{"web", ""}, {"web", "team-a"}}},
	}
	var b strings.Builder
	for _, l := range lists {
		m := h6Model()
		m.state.Apps = l.apps
		fmt.Fprintf(&b, "### %s\n", l.name)
		for _, c := range l.calls {
			b.WriteString(h6FindLine(m, c[0], c[1]))
		}
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_h6_find_app", b.String())
}

func h6Tree(m *Model, appName string) {
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta(appName, "Healthy", "Synced")
	ns := "web"
	m.treeView.UpsertAppTree(appName, &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web-deploy", Namespace: &ns},
		{UID: "ns-uid", Version: "v1", Kind: "Namespace", Name: "web"},
	}})
	m.treeNav.SetItemCount(m.treeView.VisibleCount())
	m.treeNav.SetViewportHeight(10)
}

func h6TreeRow(m *Model, kind string) {
	for i := 0; i < m.treeView.VisibleCount(); i++ {
		m.treeView.SetSelectedIndex(i)
		if _, k, _, _, ok := m.treeView.SelectedResource(); ok && k == kind {
			return
		}
	}
	panic("h6TreeRow: no row of kind " + kind)
}

func h6TreeOn(idx int, kind string) func(m *Model) {
	return func(m *Model) {
		app := m.state.Apps[idx]
		m.setTreeApp(app)
		h6Tree(m, app.Name)
		h6TreeRow(m, kind)
	}
}

func h6StalePicker(m *Model) {
	m.k9sContextSelected = 5
	m.k9sPendingKind = "OldKind"
	m.k9sPendingNamespace = "old-ns"
	m.k9sPendingName = "old-name"
}

func h6PickerContexts(t *testing.T, env *h6Env) {
	env.kubeconfig(t, "staging", "dev", "prod", "staging")
}

type h6K9sCase struct {
	name  string
	kube  func(t *testing.T, env *h6Env)
	setup []func(m *Model)
	exec  bool
}

func h6RunK9s(t *testing.T, golden, label string, call func(m *Model) (tea.Model, tea.Cmd), cases []h6K9sCase) {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		env := h6Setup(t)
		if c.kube != nil {
			c.kube(t, env)
		}
		logs := h5Logs(t)
		m := h6Model()
		h6StalePicker(m)
		for _, f := range c.setup {
			f(m)
		}
		head := fmt.Sprintf("### %s\n== direct %s\n", c.name, label)
		b.WriteString(env.mask(h6Block(t, m, head, func() (tea.Model, tea.Cmd) { return call(m) }, c.exec)))
		b.WriteString(env.mask(logs.take("k9s")) + "\n")
	}
	compareWithGolden(t, golden, b.String())
}

func h6NoTree(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.treeView = nil
}

func h6EmptyTree(m *Model) {
	m.setTreeApp(m.state.Apps[3])
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
}

func h6TreeAppOnly(name string, ns *string) func(m *Model) {
	return func(m *Model) {
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: name, AppNamespace: ns}
	}
}

func h6NoTreeApp(m *Model) { m.state.UI.TreeApp = nil }

func h6Cluster(idx int, cluster *string) func(m *Model) {
	return func(m *Model) { m.state.Apps[idx].ClusterID = cluster }
}

func h6ProdContexts(t *testing.T, env *h6Env) {
	env.kubeconfig(t, "staging", "prod", "staging", "in-cluster")
}

func h6OpenK9s(m *Model) (tea.Model, tea.Cmd) { return m.handleOpenK9s() }

func TestChar_H6_OpenK9s(t *testing.T) {
	h6RunK9s(t, "char_h6_open_k9s", "handleOpenK9s()", h6OpenK9s, []h6K9sCase{
		{"no tree view", h6ProdContexts, []func(m *Model){h6NoTree}, true},
		{"tree view with no rows", h6ProdContexts, []func(m *Model){h6EmptyTree}, true},
		{"Application root of web/team-b", h6ProdContexts, []func(m *Model){h6TreeOn(3, "Application")}, false},
		{"Deployment, tree app web/team-b (prod, exact context)", h6ProdContexts, []func(m *Model){h6TreeOn(3, "Deployment")}, false},
		{"Deployment, tree app web/team-b, team-b listed first", h6ProdContexts, []func(m *Model){h6TeamBFirst, h6TreeOn(0, "Deployment")}, false},
		{"Deployment, tree app web/team-a (in-cluster)", h6ProdContexts, []func(m *Model){h6TreeOn(0, "Deployment")}, false},
		{"Deployment, tree app web/team-a, team-b listed first", h6ProdContexts, []func(m *Model){h6TeamBFirst, h6TreeOn(3, "Deployment")}, false},
		{"Namespace, tree app worker (prod)", h6ProdContexts, []func(m *Model){h6TreeOn(2, "Namespace")}, false},
		{"Deployment, tree app worker, cluster without a context", h6ProdContexts, []func(m *Model){h6Cluster(2, charStr("nowhere")), h6TreeOn(2, "Deployment")}, false},
		{"Deployment, tree app worker, no cluster id", h6ProdContexts, []func(m *Model){h6Cluster(2, nil), h6TreeOn(2, "Deployment")}, false},
		{"Deployment, no tree app", h6ProdContexts, []func(m *Model){h6TreeOn(3, "Deployment"), h6NoTreeApp}, false},
		{"Deployment, tree app not in the list", h6ProdContexts, []func(m *Model){h6TreeOn(3, "Deployment"), h6TreeAppOnly("ghost", charStr("argocd"))}, false},
		{"Deployment, tree app web with nil namespace", h6ProdContexts, []func(m *Model){h6TreeOn(3, "Deployment"), h6TreeAppOnly("web", nil)}, false},
		{"Deployment, tree app web with nil namespace, team-b listed first", h6ProdContexts, []func(m *Model){h6TeamBFirst, h6TreeOn(0, "Deployment"), h6TreeAppOnly("web", nil)}, false},
		{"Deployment, tree app web/team-b, no kubeconfig", nil, []func(m *Model){h6TreeOn(3, "Deployment")}, false},
	})
}

func h6AppCR(name string) func(m *Model) (tea.Model, tea.Cmd) {
	return func(m *Model) (tea.Model, tea.Cmd) { return m.openK9sForApplicationCR(name) }
}

func h6AppNS(idx int, ns *string) func(m *Model) {
	return func(m *Model) { m.state.Apps[idx].AppNamespace = ns }
}

func TestChar_H6_OpenK9sForApplicationCR(t *testing.T) {
	type crCase struct {
		app string
		c   h6K9sCase
	}
	cases := []crCase{
		{"api", h6K9sCase{"api (argocd)", h6PickerContexts, nil, false}},
		{"web", h6K9sCase{"web, team-a listed first", h6PickerContexts, nil, false}},
		{"web", h6K9sCase{"web, team-b listed first", h6PickerContexts, []func(m *Model){h6TeamBFirst}, false}},
		{"web", h6K9sCase{"web, first-listed web without a namespace", h6PickerContexts, []func(m *Model){h6AppNS(0, nil)}, false}},
		{"worker", h6K9sCase{"worker, empty-string namespace", h6PickerContexts, []func(m *Model){h6AppNS(2, charStr(""))}, false}},
		{"ghost", h6K9sCase{"ghost, not in the list", h6PickerContexts, nil, false}},
		{"web", h6K9sCase{"web, no apps", h6PickerContexts, []func(m *Model){h6NoApps}, false}},
		{"web", h6K9sCase{"web, no kubeconfig", nil, nil, false}},
	}
	var b strings.Builder
	for _, cc := range cases {
		env := h6Setup(t)
		if cc.c.kube != nil {
			cc.c.kube(t, env)
		}
		logs := h5Logs(t)
		m := h6Model()
		h6StalePicker(m)
		for _, f := range cc.c.setup {
			f(m)
		}
		head := fmt.Sprintf("### %s\n== direct openK9sForApplicationCR(%q)\n", cc.c.name, cc.app)
		b.WriteString(env.mask(h6Block(t, m, head, func() (tea.Model, tea.Cmd) { return h6AppCR(cc.app)(m) }, false)))
		b.WriteString(env.mask(logs.take("k9s")) + "\n")
	}
	compareWithGolden(t, "char_h6_open_k9s_app_cr", b.String())
}

func h6ShowPicker(m *Model) (tea.Model, tea.Cmd) {
	return m.showK9sContextPicker("Deployment", "web", "web-deploy")
}

func h6Kube(current string, contexts ...string) func(t *testing.T, env *h6Env) {
	return func(t *testing.T, env *h6Env) { env.kubeconfig(t, current, contexts...) }
}

func h6KubeRaw(content string) func(t *testing.T, env *h6Env) {
	return func(t *testing.T, env *h6Env) { env.writeKubeconfig(t, content) }
}

func TestChar_H6_ShowK9sContextPicker(t *testing.T) {
	h6RunK9s(t, "char_h6_show_picker", "showK9sContextPicker(\"Deployment\", \"web\", \"web-deploy\")", h6ShowPicker, []h6K9sCase{
		{"no kubeconfig file", nil, nil, false},
		{"empty kubeconfig file", h6KubeRaw(""), nil, false},
		{"kubeconfig without contexts", h6Kube("prod"), nil, false},
		{"broken kubeconfig", h6KubeRaw("contexts: [unclosed\n"), nil, false},
		{"current context staging, second of three", h6Kube("staging", "dev", "staging", "prod"), nil, false},
		{"current context prod, last of three", h6Kube("prod", "dev", "staging", "prod"), nil, false},
		{"current context dev, first of three", h6Kube("dev", "dev", "staging", "prod"), nil, false},
		{"current context not among the contexts", h6Kube("other", "dev", "staging", "prod"), nil, false},
		{"no current context", h6Kube("", "dev", "staging", "prod"), nil, false},
		{"one context, not current", h6Kube("", "only"), nil, false},
	})
}

func h6PickerStart(m *Model) {
	m.state.Mode = model.ModeK9sContextSelect
	m.k9sContextOptions = []string{"dev", "staging", "prod"}
	m.k9sContextSelected = 1
	m.k9sPendingKind = "Deployment"
	m.k9sPendingNamespace = "web"
	m.k9sPendingName = "web-deploy"
}

func h6PickerAt(idx int) func(m *Model) {
	return func(m *Model) { m.k9sContextSelected = idx }
}

func h6NoPickerOptions(m *Model) { m.k9sContextOptions = nil }

func h6PickerKeys(m *Model) func(tea.KeyMsg) (tea.Model, tea.Cmd) {
	return m.handleK9sContextSelectKeys
}

func TestChar_H6_K9sContextSelectKeys(t *testing.T) {
	h6RunKeys(t, "char_h6_picker_keys", h6PickerKeys, "handleK9sContextSelectKeys", h6PickerStart, []h6Case{
		{"no options, enter", h6Do(h6NoPickerOptions), "enter", false},
		{"no options, x", h6Do(h6NoPickerOptions), "x", false},
		{"empty options, esc", h6Do(func(m *Model) { m.k9sContextOptions = []string{} }), "esc", false},
		{"q on staging", nil, "q", false},
		{"esc on prod", h6Do(h6PickerAt(2)), "esc", false},
		{"up on staging", nil, "up", false},
		{"k on staging", nil, "k", false},
		{"up at the top", h6Do(h6PickerAt(0)), "up", false},
		{"down on staging", nil, "down", false},
		{"j on dev", h6Do(h6PickerAt(0)), "j", false},
		{"down at the bottom", h6Do(h6PickerAt(2)), "down", false},
		{"j at the bottom", h6Do(h6PickerAt(2)), "j", false},
		{"enter on staging", nil, "enter", false},
		{"enter on dev, no pending resource", h6Do(h6PickerAt(0), func(m *Model) {
			m.k9sPendingKind, m.k9sPendingNamespace, m.k9sPendingName = "", "", ""
		}), "enter", false},
		{"x", nil, "x", false},
		{"K", nil, "K", false},
	})
}
