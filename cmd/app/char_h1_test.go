package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// h1Model is a fresh model with the standard fixture in the apps view.
func h1Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

// h1LogBuffer holds what the default logger wrote during a test.
type h1LogBuffer struct {
	buf bytes.Buffer
}

// h1Logs sends the default logger to a buffer at debug level until the
// test ends, so the transcripts pin the log calls too.
func h1Logs(t *testing.T) *h1LogBuffer {
	t.Helper()
	logs := &h1LogBuffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(&logs.buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return logs
}

// take returns the log lines of the resource-action and terminate
// components since the last call, and empties the buffer.
func (l *h1LogBuffer) take() string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		if strings.Contains(line, "component=resource-action") || strings.Contains(line, "component=terminate") {
			out = append(out, line)
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

// h1Call is one direct call of a target, with the head its transcript shows.
type h1Call struct {
	head string
	run  func() (tea.Model, tea.Cmd)
}

// h1Step makes the call and returns a transcript block. The command is
// not run.
func h1Step(t *testing.T, m *Model, c h1Call) string {
	t.Helper()
	r := charStepResult{head: "== " + c.head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = c.run()
	return charBlock(t, r, charCmd(t, r.cmd, false))
}

// h1ExecStep is h1Step that also runs the command. Use it only for a
// command that returns at once or calls the fake API.
func h1ExecStep(t *testing.T, m *Model, c h1Call) string {
	t.Helper()
	r := charStepResult{head: "== " + c.head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = c.run()
	return charBlock(t, r, charCmd(t, r.cmd, true))
}

// h1ActionKey calls handleResourceActionKeys directly. handleKeyMsg would
// turn ctrl+c into a quit and drop an esc within 100 ms of the last one.
func h1ActionKey(m *Model, key string) h1Call {
	return h1Call{head: fmt.Sprintf("key %q", key), run: func() (tea.Model, tea.Cmd) {
		return m.handleResourceActionKeys(charKey(key))
	}}
}

// h1Actions are the actions of the standard modal: mixed case, and each
// rune class the type-ahead accepts.
var h1Actions = []string{"abort", "pause-rollout", "Promote-Full", "promote", "restart", "resume", "scale_2", "v1.2", "9lives"}

func h1ActionTarget() model.ResourceActionTarget {
	return model.ResourceActionTarget{AppName: "web", AppNamespace: charStr("team-b"), Group: "argoproj.io",
		Version: "v1alpha1", Kind: "Rollout", Namespace: "web", Name: "web-rollout"}
}

// h1ActionModel has the resource actions modal open on web-rollout of web
// in team-b, with the actions loaded.
func h1ActionModel() *Model {
	m := h1Model()
	m.state.Navigation.View = model.ViewTree
	m.state.Mode = model.ModeResourceAction
	m.state.Modals.ResourceAction = &model.ResourceActionState{
		Target:  h1ActionTarget(),
		Actions: append([]string(nil), h1Actions...),
	}
	return m
}

// h1KeyScenario is a fresh modal, a change to it, and keys in order. The
// command of enter runs (no server, so it returns at once); the type-ahead
// timer never does.
type h1KeyScenario struct {
	name  string
	setup func(st *model.ResourceActionState)
	keys  []string
}

func h1Loading(st *model.ResourceActionState)   { st.Loading = true }
func h1Executing(st *model.ResourceActionState) { st.Executing = true }
func h1NoActions(st *model.ResourceActionState) {
	st.Actions = nil
	st.Error = "No actions available for this resource"
}

var h1KeyScenarios = []h1KeyScenario{
	{"no modal state", nil, []string{"x"}},
	{"loading: keys do nothing, q closes", h1Loading, []string{"down", "enter", "x", "backspace", "q"}},
	{"loading: esc closes", h1Loading, []string{"esc"}},
	{"loading: ctrl+c closes", h1Loading, []string{"ctrl+c"}},
	{"executing: keys do nothing, q closes", h1Executing, []string{"enter", "p", "right", "q"}},
	{"executing: esc closes", h1Executing, []string{"esc"}},
	{"executing: ctrl+c closes", h1Executing, []string{"ctrl+c"}},
	{"no actions: keys do nothing, enter closes", h1NoActions, []string{"x", "down", "backspace", "enter"}},
	{"no actions: esc closes", h1NoActions, []string{"esc"}},
	{"no actions: q closes", h1NoActions, []string{"q"}},
	{"no actions: ctrl+c closes", h1NoActions, []string{"ctrl+c"}},
	{"arrows stop at the last action", func(st *model.ResourceActionState) { st.SelectedIdx = 7 },
		[]string{"down", "down", "right", "up", "left"}},
	{"arrows stop at the first action", func(st *model.ResourceActionState) { st.SelectedIdx = 1 },
		[]string{"left", "up", "up", "right", "down"}},
	{"arrows and backspace clear the filter but not its sequence", nil,
		[]string{"p", "right", "p", "left", "p", "up", "p", "down", "p", "backspace"}},
	{"type-ahead jumps to the first prefix match, any case", nil,
		[]string{"p", "a", "u", "s", "e", "-", "r", "x", "backspace", "P", "r", "o", "m", "o", "t", "e", "esc", "esc"}},
	{"type-ahead takes digits, underscore and dot", nil,
		[]string{"a", "backspace", "9", "backspace", "s", "c", "a", "l", "e", "_", "backspace", "v", "1", ".", "2"}},
	{"type-ahead drops other keys", nil, []string{"/", "space", "tab", "é", "!", "home", "ctrl+a", "-"}},
	{"type-ahead drops other runes even when an action starts with one", func(st *model.ResourceActionState) {
		st.Actions = []string{"abort", "@reboot", "/scale", "!pin", "Ärger"}
	}, []string{"@", "/", "!", "Ä", "ä", "space"}},
	{"esc without a filter closes", func(st *model.ResourceActionState) { st.SelectedIdx = 3 }, []string{"esc"}},
	{"ctrl+c closes with a filter", func(st *model.ResourceActionState) { st.Filter = "pa"; st.FilterSeq = 4 },
		[]string{"ctrl+c"}},
	{"q closes when no action starts with q", func(st *model.ResourceActionState) { st.Filter = "re"; st.SelectedIdx = 4 },
		[]string{"q"}},
	{"q types when an action starts with Q", func(st *model.ResourceActionState) {
		st.Actions = []string{"", "abort", "Quiesce", "quit"}
	}, []string{"q", "u", "i", "t", "backspace", "q", "esc", "q"}},
	{"enter runs the selected action", func(st *model.ResourceActionState) {
		st.SelectedIdx = 1
		st.Error = "the last run failed"
		st.Filter = "pa"
		st.FilterSeq = 2
	}, []string{"enter", "x", "esc"}},
	{"enter runs the first action", nil, []string{"enter"}},
	{"enter runs the last action", func(st *model.ResourceActionState) { st.SelectedIdx = 8 }, []string{"enter"}},
}

func TestChar_H1_HandleResourceActionKeys(t *testing.T) {
	srv, apiLog := charAPI(t)
	apiLog.answer("POST /api/v1/applications/web/resource/actions/v2", http.StatusOK, "{}")
	var b strings.Builder
	for _, sc := range h1KeyScenarios {
		m := h1ActionModel()
		m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
		m.switchEpoch = 3
		if sc.setup != nil {
			sc.setup(m.state.Modals.ResourceAction)
		}
		if sc.name == "no modal state" {
			m.state.Modals.ResourceAction = nil
		}
		fmt.Fprintf(&b, "### %s\n", sc.name)
		for _, key := range sc.keys {
			if key == "enter" {
				b.WriteString(h1ExecStep(t, m, h1ActionKey(m, key)))
				continue
			}
			b.WriteString(h1Step(t, m, h1ActionKey(m, key)))
		}
		b.WriteString("\n")
	}
	b.WriteString("requests:\n" + charIndent(apiLog.String()))
	compareWithGolden(t, "char_h1_resource_action_keys", b.String())
}

// Without a server, enter fails at once with the target and epoch of the
// key press.
func TestChar_H1_ResourceActionEnterWithoutAServer(t *testing.T) {
	m := h1ActionModel()
	m.switchEpoch = 3
	m.state.Modals.ResourceAction.SelectedIdx = 5
	got := h1ExecStep(t, m, h1ActionKey(m, "enter"))
	compareWithGolden(t, "char_h1_resource_action_enter_offline", got)
}

// h1FarFuture is a stored key time that reads as "just now".
const h1FarFuture = int64(1) << 62

// The routing through handleKeyMsg: ctrl+c quits before the modal sees it,
// esc goes through the debounce, and the navigation keys reach the modal.
func TestChar_H1_ResourceActionKeysThroughTheRouter(t *testing.T) {
	var b strings.Builder
	m := h1ActionModel()
	for _, key := range []string{"down", "j", "k", "g", "up", "p", "ctrl+c", "esc"} {
		b.WriteString(charKeyStep(t, m, key))
	}
	// An esc "just now" (a stored time in the future) drops this one.
	m.state.Navigation.LastEscPressed = h1FarFuture
	b.WriteString(charKeyStep(t, m, "esc"))
	m = h1ActionModel()
	m.state.Navigation.LastEscPressed = 0
	b.WriteString(charKeyStep(t, m, "p"))
	b.WriteString(charKeyStep(t, m, "esc"))
	m.state.Navigation.LastEscPressed = 0
	b.WriteString(charKeyStep(t, m, "esc"))
	compareWithGolden(t, "char_h1_resource_action_router", b.String())
}

// The type-ahead timer carries the target, the epoch and the sequence of
// the key press, not the values when it fires (ADR-0003).
func TestChar_H1_ResourceActionFilterDecayCapturesTheKeyPress(t *testing.T) {
	var b strings.Builder
	m := h1ActionModel()
	m.switchEpoch = 3
	m.state.Modals.ResourceAction.FilterSeq = 6
	_, cmd := m.handleResourceActionKeys(charKey("p"))
	st := m.state.Modals.ResourceAction
	m.switchEpoch = 4
	st.Target.Name = "other-rollout"
	st.FilterSeq = 9
	b.WriteString("cmd: " + charCmd(t, cmd, true) + "\n")

	m = h1ActionModel()
	m.switchEpoch = 3
	_, first := m.handleResourceActionKeys(charKey("r"))
	start := time.Now()
	firstMsg := first()
	if waited := time.Since(start); waited < 800*time.Millisecond {
		t.Errorf("the type-ahead timer fired after %s, want 800ms", waited)
	}
	_, second := m.handleResourceActionKeys(charKey("e"))
	secondMsg := second()
	m.switchEpoch = 4
	b.WriteString(charStep(t, m, firstMsg))
	b.WriteString(charStep(t, m, secondMsg))
	m.switchEpoch = 3
	target := &m.state.Modals.ResourceAction.Target
	ns := target.AppNamespace
	target.AppNamespace = charStr("team-a")
	b.WriteString(charStep(t, m, secondMsg))
	target.AppNamespace = charStr("team-b")
	b.WriteString(charStep(t, m, secondMsg))
	target.AppNamespace = ns
	b.WriteString(charStep(t, m, firstMsg))
	b.WriteString(charStep(t, m, secondMsg))
	compareWithGolden(t, "char_h1_resource_action_decay", b.String())
}

// Enter sends the selected action for the modal's target to the API, with
// the values of the key press.
func TestChar_H1_ResourceActionEnterCallsTheAPI(t *testing.T) {
	srv, apiLog := charAPI(t)
	apiLog.answer("POST /api/v1/applications/web/resource/actions/v2", http.StatusOK, "{}")
	var b strings.Builder
	m := h1ActionModel()
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	m.switchEpoch = 3
	m.state.Modals.ResourceAction.SelectedIdx = 2
	r := charStepResult{head: "== key \"enter\"\n", before: charDump(m), m: m}
	r.next, r.cmd = m.handleResourceActionKeys(charKey("enter"))
	st := m.state.Modals.ResourceAction
	st.SelectedIdx = 4
	st.Target.Name = "other-rollout"
	m.switchEpoch = 4
	b.WriteString(charBlock(t, r, charCmd(t, r.cmd, true)))
	b.WriteString("requests:\n" + charIndent(apiLog.String()))
	compareWithGolden(t, "char_h1_resource_action_enter_api", b.String())
}

// h1TreeModel shows the trees of api and web in the tree view, opened for
// web in team-b. Rows: 0 api, 1 api Deployment, 2 web, 3 web Rollout,
// 4 web Service. The cursor is on row 3.
func h1TreeModel() *Model {
	m := h1Model()
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("web", "Missing", "OutOfSync")
	webNs, apiNs := "web", "api"
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "roll-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Rollout", Name: "web-rollout", Namespace: &webNs},
		{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "web-svc", Namespace: &webNs},
	}})
	m.treeView.UpsertAppTree("api", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "api", Namespace: &apiNs},
	}})
	m.treeView.SetSelectedIndex(3)
	return m
}

type h1TreeScenario struct {
	name  string
	setup func(m *Model)
}

var h1TreeScenarios = []h1TreeScenario{
	{"apps view", func(m *Model) { m.state.Navigation.View = model.ViewApps }},
	{"no tree", func(m *Model) { m.treeView = nil }},
	{"cursor on an app row", func(m *Model) { m.treeView.SetSelectedIndex(2) }},
	{"2 resources selected", func(m *Model) {
		m.treeView.ToggleSelection()
		m.treeView.SetSelectedIndex(4)
		m.treeView.ToggleSelection()
	}},
	{"1 resource selected, cursor elsewhere", func(m *Model) {
		m.treeView.SetSelectedIndex(4)
		m.treeView.ToggleSelection()
		m.treeView.SetSelectedIndex(2)
	}},
	{"tree app web in team-b", nil},
	{"tree app web in team-a", func(m *Model) { m.state.UI.TreeApp.AppNamespace = charStr("team-a") }},
	{"tree app web without a namespace: first listed web", func(m *Model) { m.state.UI.TreeApp.AppNamespace = nil }},
	{"no tree app: first listed web", func(m *Model) { m.state.UI.TreeApp = nil }},
	{"resource of another app in the tree", func(m *Model) { m.treeView.SetSelectedIndex(1) }},
	{"tree app web, no web in the list", func(m *Model) {
		m.state.UI.TreeApp.AppNamespace = nil
		m.state.Apps = m.state.Apps[1:3]
	}},
	{"listed web without a namespace", func(m *Model) {
		m.state.UI.TreeApp = nil
		m.state.Apps[0].AppNamespace = nil
	}},
	{"switch epoch 7", func(m *Model) { m.switchEpoch = 7 }},
}

// handleResourceAction opens the modal and loads the actions. Without a
// server the load fails at once with the target and epoch it captured.
func TestChar_H1_HandleResourceAction(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	for _, sc := range h1TreeScenarios {
		m := h1TreeModel()
		if sc.setup != nil {
			sc.setup(m)
		}
		logs.take()
		fmt.Fprintf(&b, "### %s\n", sc.name)
		b.WriteString(h1ExecStep(t, m, h1Call{head: "handleResourceAction", run: m.handleResourceAction}))
		b.WriteString(logs.take() + "\n")
	}
	compareWithGolden(t, "char_h1_resource_action_open", b.String())
}

// The a key in the tree reaches handleResourceAction, and the load asks the
// API for the actions of the resource in the app's namespace.
func TestChar_H1_ResourceActionLoadsFromTheAPI(t *testing.T) {
	srv, apiLog := charAPI(t)
	apiLog.answer("GET /api/v1/applications/web/resource/actions", http.StatusOK,
		`{"actions":[{"name":"restart"},{"name":"pause","disabled":true},{"name":"resume"}]}`)
	logs := h1Logs(t)
	var b strings.Builder
	m := h1TreeModel()
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	m.switchEpoch = 5
	r := charStepResult{head: "== key \"a\"\n", before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey("a"))
	m.switchEpoch = 6
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "api", AppNamespace: charStr("argocd")}
	b.WriteString(charBlock(t, r, charCmd(t, r.cmd, true)))
	b.WriteString(logs.take())
	b.WriteString("requests:\n" + charIndent(apiLog.String()))
	compareWithGolden(t, "char_h1_resource_action_load_api", b.String())
}

// A failed load from before a context switch is dropped; one from the
// current epoch lands in the modal.
func TestChar_H1_ResourceActionLoadErrorFromAnOldEpochIsDropped(t *testing.T) {
	var b strings.Builder
	m := h1TreeModel()
	m.switchEpoch = 2
	_, cmd := m.handleResourceAction()
	msg := cmd()
	m.switchEpoch = 3
	b.WriteString(charStep(t, m, msg))
	m.switchEpoch = 2
	b.WriteString(charStep(t, m, msg))
	compareWithGolden(t, "char_h1_resource_action_load_epoch", b.String())
}

func h1Phase(phase string) *model.SyncOpSummary { return &model.SyncOpSummary{Phase: phase} }

// h1TerminateModel lists the standard fixture with an operation on most
// apps: web in team-a Succeeded, api Terminating, worker none, web in
// team-b Running.
func h1TerminateModel() *Model {
	m := h1Model()
	m.state.Apps[0].SyncOp = h1Phase("Succeeded")
	m.state.Apps[1].SyncOp = h1Phase("Terminating")
	m.state.Apps[3].SyncOp = h1Phase("Running")
	return m
}

func h1Pane(name, namespace, phase string) *model.EventsState {
	return &model.EventsState{Target: model.EventsTarget{AppName: name, AppNamespace: namespace},
		Details: &model.SyncStatusDetails{Phase: phase}}
}

func h1TreeApp(name string, namespace *string) func(m *Model) {
	return func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: name, AppNamespace: namespace}
	}
}

func h1Cursor(idx int) func(m *Model) {
	return func(m *Model) { m.state.Navigation.SelectedIdx = idx }
}

type h1TerminateCase struct {
	name  string
	setup func(m *Model)
}

var h1TerminateCases = []h1TerminateCase{
	{"pane on web in team-b, list says Succeeded", func(m *Model) {
		m.state.Apps[3].SyncOp = h1Phase("Succeeded")
		m.state.Events = h1Pane("web", "team-b", "Running")
	}},
	{"pane without a namespace", func(m *Model) { m.state.Events = h1Pane("zzz", "", "Running") }},
	{"pane with a finished phase", func(m *Model) { m.state.Events = h1Pane("api", "argocd", "Succeeded") }},
	{"pane in the clusters view", func(m *Model) {
		m.state.Navigation.View = model.ViewClusters
		m.state.Events = h1Pane("web", "team-a", "Running")
	}},
	{"pane without an app name: the cursor counts", func(m *Model) {
		m.state.Events = h1Pane("", "team-a", "Running")
		m.state.Navigation.SelectedIdx = 3
	}},
	{"pane without details: the cursor counts", func(m *Model) {
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "api", AppNamespace: "argocd"}}
		m.state.Navigation.SelectedIdx = 3
	}},
	{"apps view, cursor 0", h1Cursor(0)},
	{"apps view, cursor 1", h1Cursor(1)},
	{"apps view, cursor 2", h1Cursor(2)},
	{"apps view, cursor 3", h1Cursor(3)},
	{"apps view, cursor past the end", h1Cursor(4)},
	{"apps view, empty list", func(m *Model) {
		m.state.Apps = nil
		m.state.Index = model.BuildAppIndex(nil)
	}},
	{"tree of web in team-b", h1TreeApp("web", charStr("team-b"))},
	{"tree of web in team-a", h1TreeApp("web", charStr("team-a"))},
	{"tree of worker: no operation", h1TreeApp("worker", charStr("argocd"))},
	{"tree of web without a namespace: no match", h1TreeApp("web", nil)},
	{"tree of an app not in the list", h1TreeApp("ghost", charStr("argocd"))},
	{"tree of api in the wrong namespace", h1TreeApp("api", charStr("team-a"))},
	{"tree with no app", func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.state.UI.TreeApp = nil
	}},
	{"tree app namespace empty, listed namespace nil", func(m *Model) {
		h1TreeApp("worker", charStr(""))(m)
		m.state.Apps[2].AppNamespace = nil
		m.state.Apps[2].SyncOp = h1Phase("Running")
	}},
	{"tree app namespace nil, listed namespace empty", func(m *Model) {
		h1TreeApp("worker", nil)(m)
		m.state.Apps[2].AppNamespace = charStr("")
		m.state.Apps[2].SyncOp = h1Phase("Running")
	}},
	{"clusters view", func(m *Model) { m.state.Navigation.View = model.ViewClusters }},
	{"projects view", func(m *Model) { m.state.Navigation.View = model.ViewProjects }},
}

// h1Namespace prints a namespace pointer and whether it is the pointer of
// a listed app, the tree app or the pane.
func h1Namespace(m *Model, ns *string) string {
	if ns == nil {
		return "nil"
	}
	from := "new"
	for i := range m.state.Apps {
		if m.state.Apps[i].AppNamespace == ns {
			from = fmt.Sprintf("Apps[%d]", i)
		}
	}
	if m.state.UI.TreeApp != nil && m.state.UI.TreeApp.AppNamespace == ns {
		from = "TreeApp"
	}
	return fmt.Sprintf("%q (%s)", *ns, from)
}

func TestChar_H1_TerminateTarget(t *testing.T) {
	var b strings.Builder
	for _, c := range h1TerminateCases {
		m := h1TerminateModel()
		c.setup(m)
		before := charDump(m)
		name, ns, phase := m.terminateTarget()
		fmt.Fprintf(&b, "%s\n  name=%q namespace=%s phase=%q\n", c.name, name, h1Namespace(m, ns), phase)
		if diff := charDiff(before, charDump(m)); diff != "" {
			b.WriteString("  state:\n" + charIndent(charIndent(diff)))
		}
	}
	compareWithGolden(t, "char_h1_terminate_target", b.String())
}

// The t key opens the confirmation only for a Running operation, on the
// app terminateTarget picked.
func TestChar_H1_TerminateKey(t *testing.T) {
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range h1TerminateCases {
		m := h1TerminateModel()
		c.setup(m)
		if m.state.Navigation.View == model.ViewClusters || m.state.Navigation.View == model.ViewProjects {
			continue
		}
		logs.take()
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(charKeyStep(t, m, "t"))
		b.WriteString(logs.take() + "\n")
	}
	compareWithGolden(t, "char_h1_terminate_key", b.String())
}
