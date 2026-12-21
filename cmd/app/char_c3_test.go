package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func c3Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

func c3TreeOf(m *Model, cursor int) {
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(m.state.Apps[3])
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("web", "Missing", "OutOfSync")
	webNs := "web"
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "roll-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Rollout", Name: "web-rollout", Namespace: &webNs},
		{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "web-svc", Namespace: &webNs},
	}})
	m.treeView.SetSelectedIndex(cursor)
	m.treeLoading = true
}

var c3Starts = map[string]func(m *Model){
	"apps":          func(m *Model) {},
	"cursor-web-a":  func(m *Model) { m.state.Navigation.SelectedIdx = 1 },
	"cursor-web-b":  func(m *Model) { m.state.Navigation.SelectedIdx = 2 },
	"cursor-worker": func(m *Model) { m.state.Navigation.SelectedIdx = 3 },
	"empty": func(m *Model) {
		m.state.Apps = nil
		m.state.Index = model.BuildAppIndex(nil)
	},
	"out-of-range": func(m *Model) { m.state.Navigation.SelectedIdx = 9 },
	"one":          func(m *Model) { m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"worker"}) },
	"one-web": func(m *Model) {
		m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"web"})
		m.state.Navigation.SelectedIdx = 2
	},
	"several": func(m *Model) {
		m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api", "worker"})
	},
	"one-unknown": func(m *Model) { m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"gone"}) },
	"several-unknown": func(m *Model) {
		m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api", "gone"})
	},
	"tree":       func(m *Model) { c3TreeOf(m, 0) },
	"tree-child": func(m *Model) { c3TreeOf(m, 1) },
	"tree-bare": func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.treeView = nil
	},
	"tree-several": func(m *Model) {
		c3TreeOf(m, 0)
		m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api", "worker"})
	},
	"projects": func(m *Model) { m.state.Navigation.View = model.ViewProjects },
	"rollback-open": func(m *Model) {
		m.state.Rollback = &model.RollbackState{AppName: "api", AppNamespace: charStr("argocd"), Mode: "list"}
		m.state.Modals.RollbackAppName = charStr("api")
	},
}

type c3Run int

const (
	c3Keep c3Run = iota
	c3Exec
	c3TreeLoads
)

type c3Scenario struct {
	start string
	typed string
	run   c3Run
}

func c3IsolateConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	t.Setenv("ARGONAUT_LOG_FILE", filepath.Join(t.TempDir(), "argonaut.log"))
	return path
}

func c3Typed(m *Model, text string) {
	m.state.Mode = model.ModeCommand
	m.inputComponents.FocusCommandInput()
	m.inputComponents.SetCommandValue(text)
	m.state.UI.Command = text
}

func c3Enter(t *testing.T, m *Model, sc c3Scenario) string {
	t.Helper()
	c3Starts[sc.start](m)
	c3Typed(m, sc.typed)
	head := fmt.Sprintf("### %s :%s\n== key \"enter\"\n", sc.start, sc.typed)
	r := charStepResult{head: head, before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey("enter"))
	return charBlock(t, r, c3RunCmd(t, r.cmd, sc.run)) + "\n"
}

func c3RunCmd(t *testing.T, cmd tea.Cmd, run c3Run) string {
	t.Helper()
	switch run {
	case c3Exec:
		return charCmd(t, cmd, true)
	case c3TreeLoads:
		return c3RunTreeLoads(t, cmd)
	}
	return charCmd(t, cmd, false)
}

func c3RunTreeLoads(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "nil"
	}
	batch, ok := charRunWithTimeout(t, cmd).(tea.BatchMsg)
	if !ok {
		return charCmd(t, cmd, true)
	}
	var loads []string
	for i, c := range batch {
		if i%2 == 1 || i == len(batch)-1 {
			continue
		}
		var b strings.Builder
		charRunCmd(t, c, &b)
		loads = append(loads, b.String())
	}
	sort.Strings(loads)
	return fmt.Sprintf("batch of %d, tree loads run\n", len(batch)) + strings.TrimSuffix(strings.Join(loads, ""), "\n")
}

func c3API(t *testing.T) (*model.Server, *charAPILog) {
	t.Helper()
	srv, log := charAPI(t)
	for _, name := range []string{"web", "api", "worker"} {
		log.answer("GET /api/v1/applications/"+name, http.StatusOK, c3AppJSON(name))
		log.answer("GET /api/v1/applications/"+name+"/resource-tree", http.StatusOK, `{"nodes":[]}`)
	}
	return &model.Server{BaseURL: srv.URL, Token: "char-token"}, log
}

func c3AppJSON(name string) string {
	return `{"metadata":{"name":"` + name + `"},"spec":{"project":"shop"},"status":{"sync":{"status":"Synced","revision":"bbb222"},` +
		`"history":[{"id":1,"revision":"aaa111","deployedAt":"2026-01-01T00:00:00Z"},{"id":2,"revision":"bbb222","deployedAt":"2026-01-02T00:00:00Z"}]}}`
}

func c3SortedLines(text string) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

func c3EnterAll(t *testing.T, golden string, scenarios []c3Scenario) {
	t.Helper()
	c3IsolateConfig(t)
	var b strings.Builder
	for _, sc := range scenarios {
		b.WriteString(c3Enter(t, c3Model(), sc))
	}
	compareWithGolden(t, golden, b.String())
}

func c3EnterAllWithAPI(t *testing.T, golden string, scenarios []c3Scenario) {
	t.Helper()
	c3IsolateConfig(t)
	var b strings.Builder
	for _, sc := range scenarios {
		server, log := c3API(t)
		m := c3Model()
		m.state.Server = server
		m.switchEpoch = 3
		b.WriteString(c3Enter(t, m, sc))
		if reqs := log.String(); reqs != "" {
			b.WriteString("requests:\n" + charIndent(c3SortedLines(reqs)) + "\n")
		}
	}
	compareWithGolden(t, golden, b.String())
}

func TestChar_C3_Enter_Logs(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_logs", []c3Scenario{
		{"apps", "logs", c3Keep},
		{"one", "log", c3Keep},
		{"several", "l", c3Keep},
		{"tree", "logs", c3Keep},
		{"apps", "logs web", c3Keep},
		{"apps", "logs nope", c3Keep},
	})
}

func TestChar_C3_Enter_Sync(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_sync", []c3Scenario{
		{"apps", "sync", c3Exec},
		{"cursor-web-a", "s", c3Exec},
		{"cursor-web-b", "s", c3Exec},
		{"empty", "sync", c3Exec},
		{"out-of-range", "sync", c3Exec},
		{"one", "sync", c3Exec},
		{"several", "sync", c3Exec},
		{"tree", "sync", c3Exec},
		{"tree-child", "sync", c3Exec},
		{"tree-bare", "sync", c3Exec},
		{"projects", "sync", c3Exec},
		{"apps", "sync web", c3Exec},
		{"apps", "sync nope", c3Exec},
	})
}

func TestChar_C3_Enter_Delete(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_delete", []c3Scenario{
		{"apps", "delete", c3Exec},
		{"cursor-web-a", "del", c3Exec},
		{"cursor-web-b", "delete", c3Exec},
		{"cursor-worker", "delete", c3Exec},
		{"empty", "delete", c3Exec},
		{"out-of-range", "rm", c3Exec},
		{"one", "delete", c3Exec},
		{"several", "delete", c3Exec},
		{"tree", "delete", c3Exec},
		{"tree-several", "delete", c3Exec},
		{"projects", "delete", c3Exec},
		{"apps", "delete web", c3Exec},
		{"apps", "delete WEB", c3Exec},
		{"apps", "delete WEB x", c3Exec},
		{"cursor-web-b", "delete web", c3Exec},
		{"tree", "delete api", c3Exec},
		{"several", "del worker", c3Exec},
		{"apps", "rm api x", c3Exec},
		{"apps", "delete nope", c3Exec},
	})
}

func TestChar_C3_Enter_Rollback(t *testing.T) {
	c3EnterAllWithAPI(t, "char_c3_enter_rollback", []c3Scenario{
		{"apps", "rollback", c3Exec},
		{"cursor-web-a", "rb", c3Exec},
		{"cursor-web-b", "revert", c3Exec},
		{"empty", "rollback", c3Exec},
		{"out-of-range", "rollback", c3Exec},
		{"one", "rollback", c3Exec},
		{"several", "rollback", c3Keep},
		{"tree", "rollback", c3Exec},
		{"tree-bare", "rollback", c3Exec},
		{"tree-several", "rollback", c3Keep},
		{"projects", "rollback", c3Exec},
		{"rollback-open", "rollback", c3Exec},
		{"apps", "rollback web", c3Exec},
		{"tree", "rb api", c3Exec},
		{"apps", "rollback WORKER", c3Exec},
		{"apps", "rollback nope", c3Exec},
	})
}

func TestChar_C3_Enter_Resources(t *testing.T) {
	c3EnterAllWithAPI(t, "char_c3_enter_resources", []c3Scenario{
		{"apps", "resources", c3TreeLoads},
		{"cursor-web-a", "res", c3TreeLoads},
		{"cursor-web-b", "res", c3TreeLoads},
		{"empty", "resources", c3Exec},
		{"out-of-range", "r", c3Exec},
		{"one", "resources", c3TreeLoads},
		{"one-web", "resources", c3TreeLoads},
		{"one-unknown", "resources", c3TreeLoads},
		{"several", "resources", c3TreeLoads},
		{"several-unknown", "resources", c3TreeLoads},
		{"tree", "resources", c3Exec},
		{"tree-several", "resources", c3TreeLoads},
		{"projects", "resources", c3Exec},
		{"apps", "resources web", c3TreeLoads},
		{"tree", "r api", c3TreeLoads},
		{"apps", "res WORKER", c3TreeLoads},
		{"apps", "resources nope", c3Exec},
	})
}

func TestChar_C3_Enter_ResourcesWithoutAServer(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_resources_offline", []c3Scenario{
		{"apps", "resources", c3Keep},
		{"several", "resources", c3Keep},
	})
}

func TestChar_C3_Enter_Diff(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_diff", []c3Scenario{
		{"apps", "diff", c3Keep},
		{"cursor-web-a", "d", c3Keep},
		{"cursor-web-b", "d", c3Keep},
		{"empty", "diff", c3Exec},
		{"out-of-range", "diff", c3Exec},
		{"one", "diff", c3Keep},
		{"several", "diff", c3Keep},
		{"tree", "diff", c3Keep},
		{"tree-child", "diff", c3Keep},
		{"tree-bare", "diff", c3Keep},
		{"projects", "diff", c3Exec},
		{"apps", "diff web", c3Keep},
		{"tree", "d api", c3Keep},
		{"apps", "diff nope", c3Exec},
	})
}

func TestChar_C3_Enter_DiffKeepsLoadedDiffState(t *testing.T) {
	c3IsolateConfig(t)
	m := c3Model()
	m.state.Diff = &model.DiffState{Title: "earlier", Offset: 4}
	got := c3Enter(t, m, c3Scenario{"cursor-web-b", "diff", c3Keep})
	compareWithGolden(t, "char_c3_enter_diff_existing_state", got)
}

func TestChar_C3_Enter_QuitUpgrade(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_quit_upgrade", []c3Scenario{
		{"apps", "quit", c3Exec},
		{"tree", "q", c3Exec},
		{"apps", "q!", c3Exec},
		{"apps", "wq", c3Exec},
		{"several", "exit x", c3Exec},
		{"apps", "upgrade", c3Exec},
		{"tree", "update", c3Exec},
	})
}

func TestChar_C3_Enter_Changelog(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_changelog", []c3Scenario{
		{"apps", "changelog", c3Keep},
		{"tree", "whatsnew", c3Keep},
		{"several", "news x", c3Keep},
	})
}

func TestChar_C3_Enter_Context(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_context", []c3Scenario{
		{"cursor-web-a", "context", c3Keep},
		{"tree", "contexts", c3Keep},
		{"several", "ctx", c3Keep},
		{"cursor-web-a", "context prod", c3Keep},
		{"tree", "argocd staging", c3Keep},
		{"projects", "ctx nope", c3Keep},
	})
}

func TestChar_C3_Enter_Delegating(t *testing.T) {
	c3EnterAll(t, "char_c3_enter_delegating", []c3Scenario{
		{"apps", "events on", c3Keep},
		{"apps", "delta-hint off", c3Keep},
		{"apps", "syncpolicy api", c3Keep},
		{"apps", "terminate", c3Keep},
		{"cursor-web-a", "refresh", c3Keep},
		{"cursor-web-b", "refresh!", c3Keep},
		{"apps", "help", c3Keep},
		{"apps", "theme", c3Keep},
		{"apps", "sort name desc", c3Keep},
		{"apps", "cluster prod", c3Exec},
		{"apps", "ns web", c3Exec},
		{"apps", "proj batch", c3Exec},
		{"apps", "app api", c3Exec},
		{"apps", "appset", c3Exec},
		{"several", "all", c3Exec},
		{"tree", "up", c3Keep},
	})
}

func TestChar_C3_Enter_EventsOffRunsAsTypedWithoutConfig(t *testing.T) {
	path := c3IsolateConfig(t)
	got := c3Enter(t, c3Model(), c3Scenario{"apps", "events off", c3Exec})
	compareWithGolden(t, "char_c3_enter_events_off", got)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(":events off wrote the config file %s (stat err %v)", path, err)
	}
}

func TestChar_C3_Enter_UnknownCommand(t *testing.T) {
	c3IsolateConfig(t)
	var b strings.Builder
	for _, typed := range []string{"zz-unknown", "zz-unknown now"} {
		m := c3Model()
		c3RenameEngineCommand(m, "upgrade", "zz-unknown")
		b.WriteString(c3Enter(t, m, c3Scenario{"apps", typed, c3Exec}))
	}
	compareWithGolden(t, "char_c3_enter_unknown", b.String())
}

func c3RenameEngineCommand(m *Model, from, to string) {
	commands := m.autocompleteEngine.GetAllCommands()
	for i := range commands {
		if commands[i].Command == from {
			commands[i].Command = to
		}
	}
}

func TestChar_C3_TypingGoesToTheInput(t *testing.T) {
	c3IsolateConfig(t)
	var b strings.Builder
	for _, key := range []string{"x", "X", "backspace", "space", "left"} {
		m := c3Model()
		c3Typed(m, "syn")
		m.state.UI.CommandInvalid = true
		m.state.UI.Command = "stale"
		fmt.Fprintf(&b, "### apps :syn\n%s\n", charKeyStep(t, m, key))
	}
	compareWithGolden(t, "char_c3_typing", b.String())
}

func TestChar_C3_CommandsCaptureTargetAtBuild(t *testing.T) {
	c3IsolateConfig(t)
	var b strings.Builder
	for _, sc := range []c3Scenario{
		{"cursor-web-b", "rollback", c3Exec},
		{"cursor-web-b", "resources", c3TreeLoads},
	} {
		server, log := c3API(t)
		m := c3Model()
		m.state.Server = server
		m.switchEpoch = 3
		c3Starts[sc.start](m)
		c3Typed(m, sc.typed)
		_, cmd := m.handleKeyMsg(charKey("enter"))
		m.switchEpoch = 4
		m.state.Server = nil
		m.state.Navigation.SelectedIdx = 1
		fmt.Fprintf(&b, "### %s :%s, then epoch 4, no server, cursor on api\ncmd: %s\n", sc.start, sc.typed, c3RunCmd(t, cmd, sc.run))
		b.WriteString("requests:\n" + charIndent(c3SortedLines(log.String())) + "\n")
	}
	compareWithGolden(t, "char_c3_capture_at_build", b.String())
}

func c3CanonicalCaseLabels(t *testing.T, path string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	seen := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		if tag, ok := sw.Tag.(*ast.Ident); ok && tag.Name == "canonical" {
			c3CollectStringCases(sw, seen)
		}
		return true
	})
	labels := make([]string, 0, len(seen))
	for label := range seen {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	return labels
}

func c3CollectStringCases(sw *ast.SwitchStmt, seen map[string]bool) {
	for _, stmt := range sw.Body.List {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		c3AddStringLabels(clause.List, seen)
	}
}

func c3AddStringLabels(exprs []ast.Expr, seen map[string]bool) {
	for _, expr := range exprs {
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, _ := strconv.Unquote(lit.Value)
			seen[s] = true
		}
	}
}

func TestChar_C3_ConsistencyGuardSeesEveryCommand(t *testing.T) {
	labels := c3CanonicalCaseLabels(t, "input_components.go")
	got := fmt.Sprintf("%d case strings in switch canonical\n%s\n", len(labels), strings.Join(labels, "\n"))
	compareWithGolden(t, "char_c3_command_set", got)
}
