package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

func c4Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

func c4Tree(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(m.state.Apps[3])
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("web", "Missing", "OutOfSync")
	ns := "web"
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "roll-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Rollout", Name: "web-rollout", Namespace: &ns},
		{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "web-svc", Namespace: &ns},
	}})
	m.treeNav.SetItemCount(m.treeView.VisibleCount())
	m.treeNav.SetViewportHeight(10)
}

type c4Run int

const (
	c4Keep c4Run = iota
	c4Exec
	c4Last
)

func c4RunCmd(t *testing.T, cmd tea.Cmd, run c4Run) string {
	t.Helper()
	switch run {
	case c4Exec:
		return charCmd(t, cmd, true)
	case c4Last:
		return c4RunLastOfBatch(t, cmd)
	}
	return charCmd(t, cmd, false)
}

func c4RunLastOfBatch(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "nil"
	}
	batch, ok := charRunWithTimeout(t, cmd).(tea.BatchMsg)
	if !ok {
		t.Fatalf("want a batch, got %T", batch)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "batch of %d, only the last ran\n", len(batch))
	charRunCmd(t, batch[len(batch)-1], &b)
	return strings.TrimSuffix(b.String(), "\n")
}

func c4Block(t *testing.T, m *Model, head string, call func() (tea.Model, tea.Cmd), run c4Run) string {
	t.Helper()
	r := charStepResult{head: head, before: charDump(m), m: m}
	r.next, r.cmd = call()
	return charBlock(t, r, c4RunCmd(t, r.cmd, run))
}

type c4PasteKey struct{}

func (c4PasteKey) String() string { return "paste" }
func (c4PasteKey) Key() tea.Key   { return tea.Key{} }

var c4SearchStarts = map[string]func(m *Model){
	"apps":        func(m *Model) {},
	"apps-cursor": func(m *Model) { m.state.Navigation.SelectedIdx = 3 },
	"apps-nav": func(m *Model) {
		m.state.UI.SearchQuery = ""
		m.listNav.SetItemCount(4)
		m.listNav.SetViewportHeight(10)
		m.listNav.SetCursor(2)
		m.state.Navigation.SelectedIdx = 2
	},
	"tree-idx": func(m *Model) {
		c4Tree(m)
		m.state.Navigation.SelectedIdx = 7
	},
	"apps-diff": func(m *Model) {
		m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b"}, Offset: 1, SearchQuery: "old"}
	},
	"diff-mode": func(m *Model) {
		m.state.Mode = model.ModeDiff
		m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b"}, Offset: 7, SearchQuery: "old"}
	},
	"diff-mode-nil": func(m *Model) { m.state.Mode = model.ModeDiff },
	"tree":          c4Tree,
	"tree-filtered": func(m *Model) {
		c4Tree(m)
		m.treeView.SetFilter("svc")
	},
	"tree-filtered-diff": func(m *Model) {
		c4Tree(m)
		m.treeView.SetFilter("svc")
		m.state.Diff = &model.DiffState{Title: "web", Offset: 2}
	},
	"tree-bare": func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.treeView = nil
	},
	"projects": func(m *Model) { m.state.Navigation.View = model.ViewProjects },
	"projects-cursor": func(m *Model) {
		m.state.Navigation.View = model.ViewProjects
		m.state.Navigation.SelectedIdx = 1
	},
}

type c4SearchCase struct {
	start string
	typed string
	key   string
}

func c4SearchKey(name string) tea.KeyMsg {
	if name == "paste" {
		return c4PasteKey{}
	}
	return charKey(name)
}

func c4SearchTranscript(t *testing.T, sc c4SearchCase) string {
	t.Helper()
	m := c4Model()
	m.state.Mode = model.ModeSearch
	m.inputComponents.FocusSearchInput()
	m.inputComponents.SetSearchValue(sc.typed)
	m.state.UI.SearchQuery = "stale"
	c4SearchStarts[sc.start](m)
	head := fmt.Sprintf("### %s /%s\n== direct %q\n", sc.start, sc.typed, sc.key)
	key := c4SearchKey(sc.key)
	body := c4Block(t, m, head, func() (tea.Model, tea.Cmd) { return m.handleEnhancedSearchModeKeys(key) }, c4Keep)
	return body + c4SearchAfter(m) + "\n"
}

func c4SearchAfter(m *Model) string {
	out := fmt.Sprintf("search input: %q focused=%v\n", m.inputComponents.GetSearchValue(), m.inputComponents.searchInput.Focused())
	if m.treeView != nil {
		out += fmt.Sprintf("tree: filter=%q matches=%d selected=%d nav=%d\n",
			m.treeView.GetFilter(), m.treeView.MatchCount(), m.treeView.SelectedIndex(), m.treeNav.Cursor())
	}
	return out
}

func c4SearchAll(t *testing.T, golden string, cases []c4SearchCase) {
	t.Helper()
	var b strings.Builder
	for _, sc := range cases {
		b.WriteString(c4SearchTranscript(t, sc))
	}
	compareWithGolden(t, golden, b.String())
}

func TestChar_C4_SearchKeys_Typing(t *testing.T) {
	c4SearchAll(t, "char_c4_search_typing", []c4SearchCase{
		{"apps", "", "w"},
		{"apps", "wo", "r"},
		{"apps-cursor", "", "a"},
		{"apps-cursor", "", "z"},
		{"apps-cursor", "wor", "backspace"},
		{"tree", "", "s"},
		{"tree", "sv", "c"},
		{"tree", "", "z"},
		{"tree-idx", "", "w"},
		{"tree-bare", "", "w"},
		{"projects-cursor", "", "q"},
		{"apps", "web", "paste"},
		{"apps-cursor", "zzz", "paste"},
		{"tree", "svc", "paste"},
		{"tree-idx", "svc", "paste"},
	})
}

func TestChar_C4_SearchKeys_CloseAndMove(t *testing.T) {
	c4SearchAll(t, "char_c4_search_close", []c4SearchCase{
		{"apps", "web", "ctrl+c"},
		{"apps-diff", "web", "ctrl+c"},
		{"tree-filtered", "svc", "ctrl+c"},
		{"tree-filtered-diff", "svc", "ctrl+c"},
		{"apps", "web", "esc"},
		{"apps-diff", "web", "esc"},
		{"tree-filtered", "svc", "esc"},
		{"tree-filtered-diff", "svc", "esc"},
		{"tree-bare", "x", "esc"},
		{"projects", "x", "esc"},
		{"apps-nav", "", "up"},
		{"apps-nav", "", "down"},
		{"apps-cursor", "", "down"},
		{"tree", "", "up"},
		{"tree", "", "down"},
	})
}

func TestChar_C4_SearchKeys_Enter(t *testing.T) {
	c4SearchAll(t, "char_c4_search_enter", []c4SearchCase{
		{"diff-mode", "needle", "enter"},
		{"diff-mode-nil", "needle", "enter"},
		{"tree", "zzz", "enter"},
		{"tree", "svc", "enter"},
		{"tree", "", "enter"},
		{"tree-bare", "svc", "enter"},
		{"tree-filtered-diff", "roll", "enter"},
		{"apps-cursor", "web", "enter"},
		{"apps-diff", "api", "enter"},
		{"projects", "batch", "enter"},
		{"projects-cursor", "", "enter"},
		{"projects", "zzz", "enter"},
	})
}

func TestChar_C4_SearchKeys_CtrlCKeepsTreeFilterEscClearsIt(t *testing.T) {
	for key, want := range map[string]string{"ctrl+c": "svc", "esc": ""} {
		m := c4Model()
		c4SearchStarts["tree-filtered"](m)
		m.state.Mode = model.ModeSearch
		m.handleEnhancedSearchModeKeys(charKey(key))
		if got := m.treeView.GetFilter(); got != want {
			t.Errorf("%s: tree filter %q, want %q", key, got, want)
		}
	}
}

type c4ConfigKind int

const (
	c4NoFile c4ConfigKind = iota
	c4Valid
	c4Broken
	c4NotDir
	c4Dangling
)

var c4ConfigNames = map[c4ConfigKind]string{
	c4NoFile: "no file", c4Valid: "valid file", c4Broken: "broken file",
	c4NotDir: "directory is a regular file", c4Dangling: "symlink into a missing directory",
}

const c4ValidConfig = "[appearance]\ntheme = \"nord\"\n\n[appearance.overrides]\naccent = \"#123456\"\n\n[sort]\nfield = \"health\"\ndirection = \"desc\"\n\n[events]\nauto_open = true\n"

const c4BrokenConfig = "# mine\n[sort\nfield = \"sync\"\n"

type c4Config struct {
	dir  string
	path string
}

func c4SetConfig(t *testing.T, kind c4ConfigKind) c4Config {
	t.Helper()
	dir := t.TempDir()
	cfg := c4Config{dir: dir, path: filepath.Join(dir, "config.toml")}
	t.Setenv("ARGONAUT_LOG_FILE", filepath.Join(t.TempDir(), "argonaut.log"))
	var err error
	switch kind {
	case c4Valid:
		err = os.WriteFile(cfg.path, []byte(c4ValidConfig), 0o644)
	case c4Broken:
		err = os.WriteFile(cfg.path, []byte(c4BrokenConfig), 0o644)
	case c4NotDir:
		plain := filepath.Join(dir, "plain")
		err = os.WriteFile(plain, []byte("x"), 0o644)
		cfg.path = filepath.Join(plain, "config.toml")
	case c4Dangling:
		err = os.Symlink(filepath.Join(dir, "missing", "config.toml"), cfg.path)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGONAUT_CONFIG", cfg.path)
	return cfg
}

func (c c4Config) after() string {
	data, err := os.ReadFile(c.path)
	if err != nil {
		return "config after: " + c.mask(err.Error()) + "\n"
	}
	return "config after:\n" + charIndent(string(data))
}

func (c c4Config) mask(text string) string {
	return strings.ReplaceAll(text, c.dir, "$DIR")
}

func c4TakeLogs(l *h1LogBuffer, cfg c4Config) string {
	text := strings.TrimSpace(l.buf.String())
	l.buf.Reset()
	if text == "" {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(cfg.mask(text)+"\n")
}

type c4CommandCase struct {
	start string
	arg   string
	cfg   c4ConfigKind
	run   c4Run
}

type c4Target func(m *Model, arg string) (tea.Model, tea.Cmd)

func c4CommandTranscript(t *testing.T, name string, target c4Target, starts map[string]func(m *Model), cc c4CommandCase) string {
	t.Helper()
	logs := h1Logs(t)
	cfg := c4SetConfig(t, cc.cfg)
	m := c4Model()
	c4StaleThemeOptions(m)
	starts[cc.start](m)
	head := fmt.Sprintf("### %s, %s\n== direct %s(%q)\n", cc.start, c4ConfigNames[cc.cfg], name, cc.arg)
	c4ThemeNote = ""
	body := c4Block(t, m, head, func() (tea.Model, tea.Cmd) { return target(m, cc.arg) }, cc.run)
	return cfg.mask(body) + c4ThemeNote + cfg.after() + c4TakeLogs(logs, cfg)
}

var c4EventsStarts = map[string]func(m *Model){
	"apps": func(m *Model) {},
	"tree": c4Tree,
	"tree-pane-open": func(m *Model) {
		c4Tree(m)
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "web"}, LoadSeq: 4}
		m.paneLoadSeq = 4
	},
	"apps-pane-open": func(m *Model) {
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "web"}, LoadSeq: 4}
	},
}

func c4Events(m *Model, arg string) (tea.Model, tea.Cmd) { return m.handleEventsCommand(arg) }

func c4CommandAll(t *testing.T, golden, name string, target c4Target, starts map[string]func(m *Model), cases []c4CommandCase) {
	t.Helper()
	var b strings.Builder
	for _, cc := range cases {
		b.WriteString(c4CommandTranscript(t, name, target, starts, cc) + "\n")
	}
	compareWithGolden(t, golden, b.String())
}

func TestChar_C4_EventsCommand_Forms(t *testing.T) {
	c4CommandAll(t, "char_c4_events_forms", "handleEventsCommand", c4Events, c4EventsStarts, []c4CommandCase{
		{"apps", "on", c4NoFile, c4Exec},
		{"apps", "off", c4NoFile, c4Exec},
		{"apps", "ON", c4NoFile, c4Exec},
		{"apps", "  Off  ", c4NoFile, c4Exec},
		{"apps", "on always", c4NoFile, c4Exec},
		{"apps", "  OFF   Always ", c4Valid, c4Exec},
		{"apps", "", c4NoFile, c4Exec},
		{"apps", "maybe", c4NoFile, c4Exec},
		{"apps", "always", c4NoFile, c4Exec},
		{"apps", "on never", c4NoFile, c4Exec},
		{"apps", "on always now", c4Valid, c4Exec},
		{"apps-pane-open", "off", c4NoFile, c4Exec},
		{"apps-pane-open", "on", c4NoFile, c4Exec},
	})
}

func TestChar_C4_EventsCommand_Pane(t *testing.T) {
	c4CommandAll(t, "char_c4_events_pane", "handleEventsCommand", c4Events, c4EventsStarts, []c4CommandCase{
		{"tree", "on", c4NoFile, c4Last},
		{"tree", "on always", c4Valid, c4Last},
		{"tree", "off", c4NoFile, c4Exec},
		{"tree-pane-open", "off", c4NoFile, c4Exec},
		{"tree-pane-open", "on", c4NoFile, c4Exec},
		{"tree-pane-open", "off always", c4NoFile, c4Exec},
	})
}

func TestChar_C4_EventsCommand_ConfigErrors(t *testing.T) {
	c4CommandAll(t, "char_c4_events_config", "handleEventsCommand", c4Events, c4EventsStarts, []c4CommandCase{
		{"apps", "on always", c4Broken, c4Keep},
		{"apps-pane-open", "off always", c4Broken, c4Keep},
		{"tree", "on always", c4Broken, c4Keep},
		{"apps", "off always", c4NotDir, c4Keep},
		{"apps", "on always", c4Dangling, c4Exec},
		{"tree-pane-open", "off always", c4Dangling, c4Exec},
		{"tree", "on always", c4Dangling, c4Exec},
	})
}

var c4ThemeNote string

func c4PaletteName() string {
	for _, name := range theme.Names() {
		if p, _ := theme.Get(name); reflect.DeepEqual(p, currentPalette) {
			return name
		}
	}
	return fmt.Sprintf("custom (accent %v)", currentPalette.Accent)
}

var c4ThemeStarts = map[string]func(m *Model){
	"apps":       func(m *Model) {},
	"no-session": func(m *Model) { m.config = nil },
	"command": func(m *Model) {
		m.state.Mode = model.ModeCommand
		m.inputComponents.FocusCommandInput()
		m.inputComponents.SetCommandValue("theme")
		m.state.UI.Command = "theme"
	},
	"session-nord": func(m *Model) {
		m.config = config.GetDefaultConfig()
		m.config.Appearance.Theme = "nord"
	},
	"session-empty": func(m *Model) {
		m.config = config.GetDefaultConfig()
		m.config.Appearance.Theme = ""
	},
	"short-terminal": func(m *Model) { m.state.Terminal.Rows = 12 },
	"tree":           c4Tree,
}

func c4Theme(m *Model, arg string) (tea.Model, tea.Cmd) {
	applyTheme(theme.Default())
	m.treeView.ApplyTheme(theme.Default())
	treeBefore := m.treeView.Render()
	before := c4PaletteName()
	next, cmd := m.handleThemeCommand(arg)
	c4ThemeNote = fmt.Sprintf("palette: %s -> %s\ntree render changed: %v\n", before, c4PaletteName(), m.treeView.Render() != treeBefore)
	return next, cmd
}

func c4StaleThemeOptions(m *Model) {
	m.themeOptions = buildThemeOptions()
	m.themeOptions[3] = themeOption{Name: "stale", Display: "stale"}
}

func TestChar_C4_ThemeCommand_Bare(t *testing.T) {
	v10Theme(t)
	c4CommandAll(t, "char_c4_theme_bare", "handleThemeCommand", c4Theme, c4ThemeStarts, []c4CommandCase{
		{"command", "", c4NoFile, c4Keep},
		{"no-session", "", c4NoFile, c4Keep},
		{"no-session", "", c4Valid, c4Keep},
		{"apps", "", c4Valid, c4Keep},
		{"session-nord", "", c4Valid, c4Keep},
		{"session-empty", "", c4Valid, c4Keep},
		{"no-session", "", c4Broken, c4Keep},
		{"session-nord", "", c4Broken, c4Keep},
		{"short-terminal", "", c4NoFile, c4Keep},
		{"tree", "", c4Valid, c4Keep},
	})
}

func TestChar_C4_ThemeCommand_BareThemeNotInList(t *testing.T) {
	v10Theme(t)
	logs := h1Logs(t)
	cfg := c4SetConfig(t, c4NoFile)
	if err := os.WriteFile(cfg.path, []byte("[appearance]\ntheme = \"no-such-theme\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := c4Model()
	m.config = nil
	c4StaleThemeOptions(m)
	m.state.UI.ThemeSelectedIndex = 5
	head := "### apps, file theme not in the list\n== direct handleThemeCommand(\"\")\n"
	body := c4Block(t, m, head, func() (tea.Model, tea.Cmd) { return c4Theme(m, "") }, c4Keep)
	compareWithGolden(t, "char_c4_theme_not_in_list", cfg.mask(body)+c4ThemeNote+cfg.after()+c4TakeLogs(logs, cfg))
}

func TestChar_C4_ThemeCommand_Apply(t *testing.T) {
	v10Theme(t)
	c4CommandAll(t, "char_c4_theme_apply", "handleThemeCommand", c4Theme, c4ThemeStarts, []c4CommandCase{
		{"command", "zzz", c4Valid, c4Exec},
		{"apps", "dracula", c4NoFile, c4Keep},
		{"no-session", "dracula", c4NoFile, c4Keep},
		{"no-session", "monokai", c4Valid, c4Keep},
		{"session-nord", "Dracula", c4Valid, c4Keep},
		{"tree", "dracula", c4Valid, c4Keep},
		{"session-nord", "dracula", c4Broken, c4Keep},
		{"apps", "dracula", c4NotDir, c4Keep},
		{"tree", "dracula", c4Broken, c4Keep},
		{"session-nord", "dracula", c4Dangling, c4Exec},
	})
}

var c4SortStarts = map[string]func(m *Model){
	"apps": func(m *Model) {},
	"apps-health-desc": func(m *Model) {
		m.state.UI.Sort = model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortDesc}
	},
	"tree": c4Tree,
}

func c4Sort(m *Model, arg string) (tea.Model, tea.Cmd) { return m.handleSortCommand(arg) }

func TestChar_C4_SortCommand_Args(t *testing.T) {
	c4CommandAll(t, "char_c4_sort_args", "handleSortCommand", c4Sort, c4SortStarts, []c4CommandCase{
		{"apps", "", c4NoFile, c4Exec},
		{"apps-health-desc", "", c4NoFile, c4Exec},
		{"apps", "name", c4NoFile, c4Exec},
		{"apps", "name asc extra", c4NoFile, c4Exec},
		{"apps", "size asc", c4NoFile, c4Exec},
		{"apps", "name up", c4NoFile, c4Exec},
		{"apps", "Name DESC", c4NoFile, c4Exec},
		{"apps-health-desc", "SYNC asc", c4Valid, c4Exec},
		{"apps", "  health   Desc ", c4NoFile, c4Exec},
		{"tree", "sync desc", c4NoFile, c4Exec},
		{"tree", "health asc", c4Valid, c4Exec},
	})
}

func TestChar_C4_SortCommand_ConfigErrors(t *testing.T) {
	c4CommandAll(t, "char_c4_sort_config", "handleSortCommand", c4Sort, c4SortStarts, []c4CommandCase{
		{"apps", "sync desc", c4Broken, c4Keep},
		{"tree", "Health Asc", c4Broken, c4Keep},
		{"apps", "name desc", c4NotDir, c4Keep},
		{"apps", "sync desc", c4Dangling, c4Exec},
		{"tree", "health desc", c4Dangling, c4Exec},
	})
}
