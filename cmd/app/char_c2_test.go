package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// Characterization tests for slice C2 (input_components.go): the prologue of
// the enter arm of handleEnhancedCommandModeKeys, its arms cluster,
// namespace, project, app, appset, all and up, and the keys paste, esc,
// ctrl+c and tab. They pin what the code does today, including behaviour
// that looks wrong. Every typed line is one that Enter runs as typed: what
// Enter completes belongs to events_command_input_test.go.

// c2Model is the standard fixture in the apps view, with 2 ApplicationSets.
func c2Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = charApps()
	for i, set := range []string{"shop-set", "", "Batch-Set", "shop-set"} {
		if set != "" {
			m.state.Apps[i].ApplicationSet = charStr(set)
		}
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

// c2Starts are the states a scenario starts from, before the command is typed.
var c2Starts = map[string]func(m *Model){
	"apps": func(m *Model) {},
	"scoped": func(m *Model) {
		s := &m.state.Selections
		s.ScopeClusters = model.StringSetFromSlice([]string{"prod"})
		s.ScopeNamespaces = model.StringSetFromSlice([]string{"web"})
		s.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
		s.ScopeApplicationSets = model.StringSetFromSlice([]string{"shop-set"})
		s.SelectedApps = model.StringSetFromSlice([]string{"worker"})
		m.state.Navigation.SelectedIdx = 2
	},
	"tree": func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.setTreeApp(m.state.Apps[3])
		m.treeLoading = true
	},
	"projects": func(m *Model) {
		m.state.Navigation.View = model.ViewProjects
		m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{"prod"})
		m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{"web"})
		m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
	},
	"rollback": func(m *Model) {
		m.state.Rollback = &model.RollbackState{AppName: "web", AppNamespace: charStr("team-a"), Mode: "list"}
		m.state.Modals.RollbackAppName = charStr("web")
	},
	"flagged": func(m *Model) {
		m.state.UI.CommandInvalid = true
	},
	"filter-worker": func(m *Model) {
		m.state.UI.SearchQuery = "worker"
		m.state.UI.ActiveFilter = "worker"
	},
	"filter-web-2nd": func(m *Model) {
		m.state.UI.SearchQuery = "web"
		m.state.UI.ActiveFilter = "web"
		m.state.Navigation.SelectedIdx = 1
	},
	"filter-out-of-range": func(m *Model) {
		m.state.UI.ActiveFilter = "web"
		m.state.Navigation.SelectedIdx = 9
	},
}

// c2Typed opens the command bar with text typed into it.
func c2Typed(m *Model, text string) {
	m.state.Mode = model.ModeCommand
	m.inputComponents.FocusCommandInput()
	m.inputComponents.SetCommandValue(text)
	m.state.UI.Command = text
}

// c2Scenario is one Enter press: the start state, the typed line, and
// whether to run the returned command (only one that returns at once).
type c2Scenario struct {
	start string
	typed string
	exec  bool
}

// c2Enter presses Enter through handleKeyMsg and returns the transcript.
func c2Enter(t *testing.T, sc c2Scenario) string {
	t.Helper()
	m := c2Model()
	c2Starts[sc.start](m)
	c2Typed(m, sc.typed)
	head := fmt.Sprintf("### %s :%s\n== key \"enter\"\n", sc.start, sc.typed)
	r := charStepResult{head: head, before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey("enter"))
	return charBlock(t, r, charCmd(t, r.cmd, sc.exec)) + "\n"
}

func c2EnterAll(t *testing.T, golden string, scenarios []c2Scenario) {
	t.Helper()
	var b strings.Builder
	for _, sc := range scenarios {
		b.WriteString(c2Enter(t, sc))
	}
	compareWithGolden(t, golden, b.String())
}

func TestChar_C2_Enter_Prologue(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_prologue", []c2Scenario{
		{"apps", "zzz", true},
		{"apps", "zzz on", true},
		{"flagged", "zzz", true},
		{"flagged", "cluster prod", true},
		{"rollback", "cluster prod", true},
		{"filter-worker", "all", true},
		{"filter-web-2nd", "all", true},
		{"filter-out-of-range", "all", true},
		{"apps", "  cluster   prod  ", true},
		{"apps", "sort name   desc", true},
		{"apps", "syncpolicy api", false},
	})
}

func TestChar_C2_Enter_Cluster(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_cluster", []c2Scenario{
		{"apps", "cluster prod", true},
		{"apps", "cls prod", true},
		{"apps", "clusters in-cluster", true},
		{"apps", "cluster PROD x", true},
		{"apps", "CLS prod x", true},
		{"apps", "cluster nope", true},
		{"apps", "cluster", true},
		{"scoped", "cluster prod", true},
		{"scoped", "cls", true},
		{"tree", "cluster prod", true},
		{"tree", "clusters", true},
	})
}

func TestChar_C2_Enter_Namespace(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_namespace", []c2Scenario{
		{"apps", "namespace web", true},
		{"apps", "ns jobs", true},
		{"apps", "namespaces api", true},
		{"apps", "ns WEB x", true},
		{"apps", "NS jobs x", true},
		{"apps", "ns nope", true},
		{"apps", "ns", true},
		{"scoped", "ns web", true},
		{"scoped", "ns api", true},
		{"scoped", "namespace", true},
		{"tree", "ns jobs", true},
		{"tree", "namespaces", true},
	})
}

func TestChar_C2_Enter_Project(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_project", []c2Scenario{
		{"apps", "project shop", true},
		{"apps", "proj batch", true},
		{"apps", "projects shop", true},
		{"apps", "proj SHOP x", true},
		{"apps", "PROJECT batch x", true},
		{"apps", "project nope", true},
		{"apps", "project", true},
		{"scoped", "proj shop", true},
		{"scoped", "proj batch", true},
		{"scoped", "projects", true},
		{"tree", "project batch", true},
		{"tree", "proj", true},
	})
}

func TestChar_C2_Enter_App(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_app", []c2Scenario{
		{"apps", "app api", true},
		{"apps", "app web", true},
		{"apps", "apps worker", true},
		{"apps", "application web", true},
		{"apps", "app WEB x", true},
		{"apps", "app WORKER x", true},
		{"apps", "APPS worker x", true},
		{"apps", "app nope", true},
		{"apps", "app", true},
		{"scoped", "app web", true},
		{"scoped", "apps", true},
		{"tree", "app api", true},
		{"tree", "app", true},
	})
}

func TestChar_C2_Enter_AppSet(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_appset", []c2Scenario{
		{"apps", "appset shop-set", true},
		{"apps", "as Batch-Set", true},
		{"apps", "appsets shop-set", true},
		{"apps", "applicationset Batch-Set", true},
		{"apps", "applicationsets shop-set", true},
		{"apps", "as SHOP-SET x", true},
		{"apps", "AS batch-set x", true},
		{"apps", "appset nope", true},
		{"apps", "appset", true},
		{"scoped", "appset Batch-Set", true},
		{"scoped", "as", true},
		{"tree", "appset shop-set", true},
		{"tree", "applicationsets", true},
	})
}

func TestChar_C2_Enter_All(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_all", []c2Scenario{
		{"apps", "all", true},
		{"apps", "all x", true},
		{"apps", "ALL x", true},
		{"apps", "clear x", true},
		{"apps", "reset x", true},
		{"scoped", "all", true},
		{"tree", "all", true},
		{"rollback", "all", true},
	})
}

// The up arm calls handleEscape, which may return the watch-restart timer:
// these commands are never run.
func TestChar_C2_Enter_Up(t *testing.T) {
	c2EnterAll(t, "char_c2_enter_up", []c2Scenario{
		{"apps", "up", false},
		{"apps", "up x", false},
		{"apps", "UP x", false},
		{"apps", ".. x", false},
		{"apps", "back x", false},
		{"scoped", "up", false},
		{"projects", "up", false},
		{"tree", "up", false},
		{"filter-worker", "up", false},
	})
}

// c2PasteKey is a key message named "paste". No key press has that name in
// bubbletea v2 (a paste arrives as tea.PasteMsg), so the paste arm is only
// reached by a direct call.
type c2PasteKey struct{}

func (c2PasteKey) String() string { return "paste" }
func (c2PasteKey) Key() tea.Key   { return tea.Key{} }

// c2Direct calls handleEnhancedCommandModeKeys itself, for the keys that
// handleKeyMsg never passes on (ctrl+c quits there) or no terminal sends.
func c2Direct(t *testing.T, m *Model, key tea.KeyMsg) string {
	t.Helper()
	r := charStepResult{head: fmt.Sprintf("== direct %q\n", key.String()), before: charDump(m), m: m}
	r.next, r.cmd = m.handleEnhancedCommandModeKeys(key)
	return charBlock(t, r, charCmd(t, r.cmd, false))
}

// c2KeyCase is one key press in the command bar from a start state.
type c2KeyCase struct {
	start string
	typed string
	key   string
}

func c2KeyTranscript(t *testing.T, kc c2KeyCase) string {
	t.Helper()
	m := c2Model()
	c2Starts[kc.start](m)
	c2Typed(m, kc.typed)
	m.state.UI.CommandInvalid = true
	m.inputComponents.commandInput.SetCursor(0)
	head := fmt.Sprintf("### %s :%s\n", kc.start, kc.typed)
	switch kc.key {
	case "paste":
		m.state.UI.Command = "stale"
		return head + c2Direct(t, m, c2PasteKey{}) + "\n"
	case "ctrl+c":
		return head + c2Direct(t, m, charKey("ctrl+c")) + "\n"
	}
	return head + charKeyStep(t, m, kc.key) + "\n"
}

func TestChar_C2_Keys(t *testing.T) {
	var b strings.Builder
	for _, kc := range []c2KeyCase{
		{"apps", "cluster pr", "esc"},
		{"rollback", "cluster pr", "esc"},
		{"apps", "cluster pr", "ctrl+c"},
		{"rollback", "cluster pr", "ctrl+c"},
		{"apps", "ns w", "tab"},
		{"apps", ":ns w", "tab"},
		{"apps", "app w", "tab"},
		{"apps", "cluster ", "tab"},
		{"apps", "zzz", "tab"},
		{"apps", "", "tab"},
		{"apps", "sync web", "paste"},
	} {
		b.WriteString(c2KeyTranscript(t, kc))
	}
	compareWithGolden(t, "char_c2_keys", b.String())
}

// An esc that comes too soon after the last one never reaches the arm.
func TestChar_C2_Keys_EscDebounced(t *testing.T) {
	m := c2Model()
	c2Typed(m, "cluster pr")
	m.state.Navigation.LastEscPressed = 1 << 62
	got := charKeyStep(t, m, "esc")
	if got != "== key \"esc\"\nstate: unchanged\ncmd: nil\n" {
		t.Fatalf("got:\n%s", got)
	}
}
