package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// u1Model is a fresh, ready model with the standard fixture in the apps
// view at 100x30.
func u1Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

// u1TreeModel shows the tree of api in argocd.
func u1TreeModel() *Model {
	m := u1Model()
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "api", AppNamespace: charStr("argocd")}
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("api", "Degraded", "OutOfSync")
	m.treeLoading = true
	return m
}

// u1Case is a named start state and the message sent to it.
type u1Case struct {
	name  string
	setup func(m *Model)
	msg   tea.Msg
}

// u1Run sends each case's message to a fresh model from start and writes
// the transcripts, each under its name. Commands are never run.
func u1Run(t *testing.T, start func() *Model, cases []u1Case) string {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		m := start()
		if c.setup != nil {
			c.setup(m)
		}
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(charStep(t, m, c.msg))
		b.WriteString("\n")
	}
	return b.String()
}

// u1RunLogged is u1Run with the log lines of each step.
func u1RunLogged(t *testing.T, start func() *Model, cases []u1Case) string {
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
		b.WriteString(charStep(t, m, c.msg))
		b.WriteString(u1LogLines(logs))
		b.WriteString("\n")
	}
	return b.String()
}

// u1LogLines returns the log lines of the model and ui components since
// the last call, and empties the buffer.
func u1LogLines(l *h1LogBuffer) string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		if strings.Contains(line, "component=model") || strings.Contains(line, "component=ui") {
			out = append(out, line)
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

func TestChar_U1_WindowSize(t *testing.T) {
	var b strings.Builder
	noTree := func() *Model {
		m := u1Model()
		m.treeView = nil
		return m
	}
	for _, s := range []struct {
		name  string
		start func() *Model
	}{{"no tree view", noTree}, {"tree view", u1TreeModel}} {
		m := s.start()
		m.ready = false
		fmt.Fprintf(&b, "### first size, %s (the Ready command runs)\n", s.name)
		b.WriteString(charExecStep(t, m, tea.WindowSizeMsg{Width: 120, Height: 40}))
		fmt.Fprintf(&b, "\n### later size, %s\n", s.name)
		b.WriteString(charStep(t, m, tea.WindowSizeMsg{Width: 80, Height: 24}))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_u1_window_size", b.String())
}

// The key arm only delegates to handleKeyMsg: a press and a release.
func TestChar_U1_KeyMsg(t *testing.T) {
	var b strings.Builder
	m := u1Model()
	b.WriteString("### key press down in the apps view\n")
	b.WriteString(charStep(t, m, charKey("down")))
	b.WriteString("\n### key release : in the apps view\n")
	b.WriteString(charStep(t, u1Model(), tea.KeyReleaseMsg{Code: ':', Text: ":"}))
	compareWithGolden(t, "char_u1_key", b.String())
}

func TestChar_U1_Paste(t *testing.T) {
	cases := []u1Case{
		{"search mode: appends to the query and clamps the cursor", func(m *Model) {
			m.state.Mode = model.ModeSearch
			m.inputComponents.FocusSearchInput()
			m.inputComponents.SetSearchValue("w")
			m.state.UI.SearchQuery = "w"
			m.state.Navigation.SelectedIdx = 3
		}, tea.PasteMsg{Content: "eb"}},
		{"command mode: appends to the command and clears invalid", func(m *Model) {
			m.state.Mode = model.ModeCommand
			m.inputComponents.FocusCommandInput()
			m.inputComponents.SetCommandValue("sy")
			m.state.UI.Command = "sy"
			m.state.UI.CommandInvalid = true
			m.state.Navigation.SelectedIdx = 3
		}, tea.PasteMsg{Content: "nc"}},
		{"normal mode: ignored", func(m *Model) {
			m.state.UI.SearchQuery = "w"
			m.state.UI.Command = "sy"
			m.state.UI.CommandInvalid = true
			m.state.Navigation.SelectedIdx = 3
		}, tea.PasteMsg{Content: "eb"}},
	}
	compareWithGolden(t, "char_u1_paste", u1Run(t, u1Model, cases))
}

// The mouse arms only delegate: a click, a drag and a release in turn.
func TestChar_U1_Mouse(t *testing.T) {
	var b strings.Builder
	m := u1Model()
	m.lastRenderedLines = []string{"line zero", "line one", "line two"}
	b.WriteString(charStep(t, m, tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft}))
	b.WriteString(charStep(t, m, tea.MouseMotionMsg{X: 4, Y: 1, Button: tea.MouseLeft}))
	b.WriteString(charStep(t, m, tea.MouseReleaseMsg{X: 4, Y: 1, Button: tea.MouseLeft}))
	compareWithGolden(t, "char_u1_mouse", b.String())
}

func TestChar_U1_StatusMessages(t *testing.T) {
	cases := []u1Case{
		{"clear copied status", func(m *Model) { m.state.UI.SelectionCopied = true }, clearCopiedStatusMsg{}},
		{"clear footer notice: the armed notice", func(m *Model) { m.state.UI.FooterNotice = "Saved" },
			clearFooterNoticeMsg{notice: "Saved"}},
		{"clear footer notice: a newer notice stays", func(m *Model) { m.state.UI.FooterNotice = "Newer" },
			clearFooterNoticeMsg{notice: "Saved"}},
		{"clipboard copy done", func(m *Model) { m.state.UI.SelectionCopied = true },
			clipboard.CopyMsg{Success: true, Text: "web"}},
	}
	compareWithGolden(t, "char_u1_status", u1Run(t, u1Model, cases))
}

// u1TreeJSON is a tree with 1 Service of the last-listed web app.
const u1TreeJSON = `{"nodes":[{"kind":"Service","name":"web-svc","namespace":"web","version":"v1","uid":"svc-uid"}]}`

// u1TreeStreamCases are the tree stream messages: the listed apps, an app
// not in the list, an empty and a broken tree, and the views that drop it.
func u1TreeStreamCases() []u1Case {
	withSyncOps := func(m *Model) {
		m.state.Apps[0].SyncOp = &model.SyncOpSummary{Phase: "Succeeded", Revision: "aaa111"}
		m.state.Apps[3].SyncOp = &model.SyncOpSummary{Phase: "Running", Revision: "bbb222"}
	}
	valid := model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-b", TreeJSON: []byte(u1TreeJSON)}
	return []u1Case{
		{"tree view, valid tree of the last-listed web (team-b)", withSyncOps, valid},
		{"tree view, valid tree of the first-listed web (team-a)", withSyncOps,
			model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-a", TreeJSON: []byte(u1TreeJSON)}},
		{"tree view, valid tree of an app not in the list", nil,
			model.ResourceTreeStreamMsg{AppName: "gone", AppNamespace: "argocd", TreeJSON: []byte(u1TreeJSON)}},
		{"tree view, empty tree", nil, model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-b"}},
		{"tree view, broken JSON", nil,
			model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-b", TreeJSON: []byte("{not json")}},
		{"apps view, valid tree: dropped", func(m *Model) { m.state.Navigation.View = model.ViewApps }, valid},
		{"tree view without a tree view model", func(m *Model) { m.treeView = nil }, valid},
	}
}

func TestChar_U1_TreeStream(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range u1TreeStreamCases() {
		m := u1TreeModel()
		if c.setup != nil {
			c.setup(m)
		}
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(u1TreeStep(t, m, c.msg.(model.ResourceTreeStreamMsg)))
		b.WriteString(u1LogLines(logs))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_u1_tree_stream", b.String())
}

// u1TreeStep is charStep with the tree JSON printed as text, not as bytes.
func u1TreeStep(t *testing.T, m *Model, msg model.ResourceTreeStreamMsg) string {
	t.Helper()
	head := fmt.Sprintf("== msg model.ResourceTreeStreamMsg app=%q namespace=%q json=%q\n",
		msg.AppName, msg.AppNamespace, msg.TreeJSON)
	r := charStepResult{head: head, before: charDump(m), m: m}
	r.next, r.cmd = m.Update(msg)
	return charBlock(t, r, charCmd(t, r.cmd, false))
}

func TestChar_U1_TreeWatchStarted(t *testing.T) {
	called := 0
	cases := []u1Case{
		{"no cleanup: ignored", nil, treeWatchStartedMsg{}},
		{"cleanup: stored, status set", nil, treeWatchStartedMsg{cleanup: func() { called++ }}},
	}
	got := u1Run(t, u1TreeModel, cases)
	got += fmt.Sprintf("cleanup calls: %d\n", called)
	compareWithGolden(t, "char_u1_tree_watch_started", got)
}

// The spinner is a bubbles type the dump does not walk: the transcript
// says whether its frame changed.
func TestChar_U1_SpinnerTick(t *testing.T) {
	var b strings.Builder
	for _, inPager := range []bool{true, false} {
		m := u1Model()
		m.inPager = inPager
		before := m.spinner.View()
		fmt.Fprintf(&b, "### in pager: %t\n", inPager)
		b.WriteString(charStep(t, m, spinner.TickMsg{}))
		fmt.Fprintf(&b, "spinner frame changed: %t\n\n", m.spinner.View() != before)
	}
	compareWithGolden(t, "char_u1_spinner_tick", b.String())
}

func TestChar_U1_Navigation(t *testing.T) {
	tree := model.ViewTree
	at2 := func(m *Model) { m.state.Navigation.SelectedIdx = 2 }
	cases := []u1Case{
		{"set view", nil, model.SetViewMsg{View: model.ViewProjects}},
		{"set selected index in range", nil, model.SetSelectedIdxMsg{SelectedIdx: 2}},
		{"set selected index past the end: clamped", nil, model.SetSelectedIdxMsg{SelectedIdx: 10}},
		{"set selected index below 0: clamped", at2, model.SetSelectedIdxMsg{SelectedIdx: -1}},
		{"reset navigation without a view", at2, model.ResetNavigationMsg{}},
		{"reset navigation to the tree view", at2, model.ResetNavigationMsg{View: &tree}},
	}
	compareWithGolden(t, "char_u1_navigation", u1Run(t, u1Model, cases))
}

func TestChar_U1_Selections(t *testing.T) {
	scoped := func(m *Model) {
		m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
		m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"web"})
		m.watchScopeProjects = []string{"shop"}
	}
	unscoped := func(m *Model) {
		m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"web"})
	}
	cases := []u1Case{
		{"set selected apps", nil, model.SetSelectedAppsMsg{Apps: map[string]bool{"api": true, "worker": true}}},
		{"clear all selections, watch scope changes: restart scheduled", scoped, model.ClearAllSelectionsMsg{}},
		{"clear all selections, watch scope unchanged", unscoped, model.ClearAllSelectionsMsg{}},
	}
	compareWithGolden(t, "char_u1_selections", u1Run(t, u1Model, cases))
}

func TestChar_U1_UIMessages(t *testing.T) {
	filtered := func(m *Model) {
		m.state.UI.SearchQuery = "web"
		m.state.UI.ActiveFilter = "web"
		m.state.UI.Command = "sync"
	}
	cases := []u1Case{
		{"set search query", nil, model.SetSearchQueryMsg{Query: "api"}},
		{"set active filter", nil, model.SetActiveFilterMsg{Filter: "api"}},
		{"set command", nil, model.SetCommandMsg{Command: "sync"}},
		{"clear filters", filtered, model.ClearFiltersMsg{}},
	}
	compareWithGolden(t, "char_u1_ui", u1Run(t, u1Model, cases))
}

func TestChar_U1_APIVersion(t *testing.T) {
	server := &model.Server{BaseURL: "https://argocd.example"}
	other := &model.Server{BaseURL: "https://other.example"}
	start := func() *Model {
		m := u1Model()
		m.state.Server = server
		m.state.APIVersion = "v2.12.0"
		m.switchEpoch = 2
		return m
	}
	cases := []u1Case{
		{"current epoch and server: applied", nil, model.SetAPIVersionMsg{Version: "v2.13.0", Server: server, SwitchEpoch: 2}},
		{"stale epoch: dropped", nil, model.SetAPIVersionMsg{Version: "v2.13.0", Server: server, SwitchEpoch: 1}},
		{"no server: dropped", func(m *Model) { m.state.Server = nil },
			model.SetAPIVersionMsg{Version: "v2.13.0", Server: server, SwitchEpoch: 2}},
		{"other server: dropped", nil, model.SetAPIVersionMsg{Version: "v2.13.0", Server: other, SwitchEpoch: 2}},
	}
	compareWithGolden(t, "char_u1_api_version", u1RunLogged(t, start, cases))
}

// u1ModeCase is a start mode and view, the diff state, and the new mode.
type u1ModeCase struct {
	name string
	from model.Mode
	view model.View
	diff *model.DiffState
	to   model.Mode
}

// u1ModeCases are the branches of SetModeMsg in the contexts picker and
// elsewhere, and the known startup race.
func u1ModeCases() []u1ModeCase {
	loadingDiff := func() *model.DiffState {
		return &model.DiffState{Title: "web", Content: []string{"-a", "+b"}, Loading: true}
	}
	return []u1ModeCase{
		{"contexts picker: loading from normal", model.ModeNormal, model.ViewContexts, loadingDiff(), model.ModeLoading},
		{"contexts picker: loading again", model.ModeLoading, model.ViewContexts, loadingDiff(), model.ModeLoading},
		{"contexts picker: connection error suppressed", model.ModeNormal, model.ViewContexts, loadingDiff(), model.ModeConnectionError},
		{"contexts picker: auth required suppressed", model.ModeNormal, model.ViewContexts, loadingDiff(), model.ModeAuthRequired},
		{"contexts picker: error suppressed", model.ModeNormal, model.ViewContexts, loadingDiff(), model.ModeError},
		{"contexts picker: another mode", model.ModeLoading, model.ViewContexts, loadingDiff(), model.ModeNormal},
		{"apps view: loading from normal", model.ModeNormal, model.ViewApps, loadingDiff(), model.ModeLoading},
		{"apps view: loading again", model.ModeLoading, model.ViewApps, loadingDiff(), model.ModeLoading},
		{"apps view: plain change without a diff", model.ModeLoading, model.ViewApps, nil, model.ModeNormal},
		{"apps view: change clears diff loading", model.ModeNormal, model.ViewApps, loadingDiff(), model.ModeHelp},
		{"apps view: diff with content opens the pager", model.ModeNormal, model.ViewApps, loadingDiff(), model.ModeDiff},
		{"apps view: diff without content", model.ModeNormal, model.ViewApps, &model.DiffState{Title: "web"}, model.ModeDiff},
		{"apps view: diff without a diff state", model.ModeNormal, model.ViewApps, nil, model.ModeDiff},
		{"known startup race: normal overwrites an open command bar", model.ModeCommand, model.ViewApps, nil, model.ModeNormal},
	}
}

// No command of SetModeMsg runs: ModeLoading starts the API load and
// ModeDiff opens a pager.
func TestChar_U1_SetMode(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range u1ModeCases() {
		m := u1Model()
		m.state.Mode = c.from
		m.state.Navigation.View = c.view
		m.state.Diff = c.diff
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(charStep(t, m, model.SetModeMsg{Mode: c.to}))
		b.WriteString(u1LogLines(logs))
		b.WriteString("\n")
	}
	compareWithGolden(t, "char_u1_set_mode", b.String())
}

func TestChar_U1_Data(t *testing.T) {
	var b strings.Builder
	m := u1Model()
	b.WriteString("### set apps\n")
	b.WriteString(charStep(t, m, model.SetAppsMsg{Apps: charApps()[1:3]}))

	closedPortServer := &model.Server{BaseURL: "http://127.0.0.1:1"}
	cleanups := 0
	m = u1Model()
	m.state.APIVersion = "v2.12.0"
	m.appWatchCleanup = func() { cleanups++ }
	b.WriteString("\n### set server: stops the old watch, starts a new one, fetches the version\n")
	r := charStepResult{head: charMsgHead(model.SetServerMsg{Server: closedPortServer}), before: charDump(m), m: m}
	r.next, r.cmd = m.Update(model.SetServerMsg{Server: closedPortServer})
	b.WriteString(charBlock(t, r, u1BatchSize(t, r.cmd)))
	fmt.Fprintf(&b, "old watch cleanup calls: %d\n", cleanups)
	compareWithGolden(t, "char_u1_data", b.String())
}

// u1BatchSize runs only the outer command of a tea.Batch: it returns the
// batched commands at once and runs none of them.
func u1BatchSize(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "nil"
	}
	msg := charRunWithTimeout(t, cmd)
	if batch, ok := msg.(tea.BatchMsg); ok {
		return fmt.Sprintf("batch of %d commands, not run", len(batch))
	}
	return fmt.Sprintf("not a batch: returned %T", msg)
}
