package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

const h4AppJSON = `{
	"metadata": {"name": "web"},
	"spec": {},
	"status": {
		"sync": {"revision": "ccc333"},
		"history": [
			{"id": 1, "revision": "aaa111", "deployedAt": "2026-08-01T10:00:00Z"},
			{"id": 2, "revision": "bbb222", "deployedAt": "2026-08-02T10:00:00Z"},
			{"id": 3, "revision": "ccc333", "deployedAt": "2026-08-03T10:00:00Z"}
		]
	}
}`

func h4API(t *testing.T, m *Model) *charAPILog {
	t.Helper()
	t.Setenv("ARGONAUT_RETRY_MAX_ATTEMPTS", "2")
	t.Setenv("ARGONAUT_RETRY_INITIAL_DELAY", "10ms")
	srv, apiLog := charAPI(t)
	for _, name := range []string{"web", "api", "worker"} {
		base := "/api/v1/applications/" + name
		apiLog.answer("GET "+base, http.StatusOK, h4AppJSON)
		apiLog.answer("PATCH "+base, http.StatusOK, "{}")
		apiLog.answer("POST "+base+"/rollback", http.StatusOK, "{}")
		apiLog.answer("DELETE "+base, http.StatusOK, "{}")
		apiLog.answer("DELETE "+base+"/resource", http.StatusOK, "{}")
	}
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	return apiLog
}

func h4Peek(t *testing.T, m *Model, c h3Call) string {
	t.Helper()
	r := charStepResult{head: "== " + c.head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = c.run()
	return charBlock(t, r, charCmd(t, r.cmd, false))
}

func h4KeyCall(m *Model, handler func(tea.KeyMsg) (tea.Model, tea.Cmd), name, key string) h3Call {
	return h3Call{fmt.Sprintf("%s(%q)", name, key), func() (tea.Model, tea.Cmd) { return handler(charKey(key)) }}
}

type h4Scenario struct {
	name  string
	model func() *Model
	setup func(m *Model)
}

func h4Run(t *testing.T, cases []h4Scenario, call func(m *Model) h3Call) string {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		m := c.model()
		apiLog := h4API(t, m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, call(m)))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	return b.String()
}

func h4NoTreeApp(m *Model) { m.state.UI.TreeApp = nil }

var h4RollbackCases = []h4Scenario{
	{"tree: cursor on the child app web in team-b", h3TreeModel, h3TreeCursor(4)},
	{"tree: cursor on the synthetic root", h3TreeModel, h3TreeCursor(0)},
	{"tree: cursor on the Deployment", h3TreeModel, h3TreeCursor(1)},
	{"tree: cursor on the child app, no tree app", h3TreeModel, h3Both(h3TreeCursor(4), h4NoTreeApp)},
	{"tree: cursor on the Deployment, no tree app", h3TreeModel, h3Both(h3TreeCursor(1), h4NoTreeApp)},
	{"tree: child app without namespace", h3TreeModel, h3NamelessChild},
	{"tree: no tree view", h3TreeModel, func(m *Model) { m.treeView = nil }},
	{"tree: no tree view, no tree app", h3TreeModel, func(m *Model) {
		m.treeView = nil
		m.state.UI.TreeApp = nil
	}},
	{"tree: empty tree", h3TreeModel, h3EmptyTree},
	{"apps: cursor on api", h3Model, h3Cursor(0)},
	{"apps: cursor on web in team-a", h3Model, h3Cursor(1)},
	{"apps: cursor on web in team-b", h3Model, h3Cursor(2)},
	{"apps: 1 app selected, cursor on worker", h3Model, h3Both(h3Selected("api"), h3Cursor(3))},
	{"apps: cursor past the end", h3Model, h3Cursor(99)},
	{"apps: no apps", h3Model, func(m *Model) {
		m.state.Apps = nil
		m.state.Index = nil
	}},
	{"projects view", h3Model, h3InView(model.ViewProjects)},
	{"clusters view with 2 apps selected", h3Model, h3Both(h3InView(model.ViewClusters), h3Selected("api", "worker"))},
}

func TestChar_H4_Rollback(t *testing.T) {
	out := h4Run(t, h4RollbackCases, func(m *Model) h3Call { return h3Call{"handleRollback()", m.handleRollback} })
	compareWithGolden(t, "char_h4_rollback", out)
}

func TestChar_H4_RollbackTwoSelected(t *testing.T) {
	m := h3Model()
	apiLog := h4API(t, m)
	h3Selected("api", "worker")(m)
	out := h4Peek(t, m, h3Call{"handleRollback()", m.handleRollback}) + h3Requests(apiLog)
	compareWithGolden(t, "char_h4_rollback_two_selected", out)
}

func h4Time(day int) *time.Time {
	ts := time.Date(2026, 8, day, 10, 0, 0, 0, time.UTC)
	return &ts
}

func h4RollbackModel() *Model {
	m := h3Model()
	m.state.Mode = model.ModeRollback
	m.state.Modals.RollbackAppName = charStr("web")
	m.state.Rollback = &model.RollbackState{
		AppName:      "web",
		AppNamespace: charStr("team-b"),
		Rows: []model.RollbackRow{
			{ID: 3, Revision: "ccc333", DeployedAt: h4Time(3)},
			{ID: 2, Revision: "bbb222", DeployedAt: h4Time(2)},
			{ID: 1, Revision: "aaa111", DeployedAt: h4Time(1)},
		},
		SelectedIdx:     1,
		CurrentRevision: "ccc333",
		Mode:            "list",
		DetailOffset:    2,
		ConfirmSelected: 1,
	}
	return m
}

func h4ConfirmMode(m *Model) { m.state.Rollback.Mode = "confirm" }

func h4RollbackLoading(m *Model) { m.state.Rollback.Loading = true }

func h4NoRollback(m *Model) { m.state.Rollback = nil }

func h4ListMode(*Model) {}

var h4RollbackStates = []struct {
	name  string
	setup func(m *Model)
}{
	{"list", h4ListMode},
	{"confirm", h4ConfirmMode},
	{"list, loading", h4RollbackLoading},
	{"confirm, loading", h3Both(h4ConfirmMode, h4RollbackLoading)},
	{"no rollback state", h4NoRollback},
}

var h4RollbackKeyNames = []string{
	"esc", "q", "ctrl+c", ":", "u", "shift+down", "i", "shift+up", "p", "w",
	"left", "h", "right", "l", "R", "enter", "y", "x",
}

func h4RollbackKeyCases() []h4KeyScenario {
	var cases []h4KeyScenario
	for _, st := range h4RollbackStates {
		for _, k := range h4RollbackKeyNames {
			cases = append(cases, h4KeyScenario{st.name + ": " + k, st.setup, k})
		}
	}
	return append(cases, h4RollbackExtraCases...)
}

type h4KeyScenario struct {
	name  string
	setup func(m *Model)
	key   string
}

func h4RollbackSel(n int) func(m *Model) {
	return func(m *Model) { m.state.Rollback.ConfirmSelected = n }
}

func h4RollbackNoRows(m *Model) { m.state.Rollback.Rows = nil }

func h4RollbackOffset(n int) func(m *Model) {
	return func(m *Model) { m.state.Rollback.DetailOffset = n }
}

func h4RollbackOptions(m *Model) {
	m.state.Rollback.Prune = true
	m.state.Rollback.Watch = true
	m.state.Rollback.Error = "old error"
}

var h4RollbackExtraCases = []h4KeyScenario{
	{"list, no rows: enter", h4RollbackNoRows, "enter"},
	{"list, no rows: R", h4RollbackNoRows, "R"},
	{"list, no rows: y", h4RollbackNoRows, "y"},
	{"list: u at offset 0", h4RollbackOffset(0), "u"},
	{"list: i at offset 0", h4RollbackOffset(0), "i"},
	{"confirm: enter on Confirm", h3Both(h4ConfirmMode, h4RollbackSel(0)), "enter"},
	{"confirm: enter on Cancel", h3Both(h4ConfirmMode, h4RollbackSel(1)), "enter"},
	{"confirm: enter on a stray index 2", h3Both(h4ConfirmMode, h4RollbackSel(2)), "enter"},
	{"confirm: y on Cancel with prune and watch", h3Both(h4ConfirmMode, h4RollbackOptions), "y"},
	{"confirm: enter on Confirm with prune, auto-sync on", h3Both(h4ConfirmMode, func(m *Model) {
		m.state.Rollback.ConfirmSelected = 0
		m.state.Rollback.Prune = true
		m.state.Rollback.AutoSyncEnabled = true
	}), "enter"},
	{"confirm: y on the first-listed web in team-a", h3Both(h4ConfirmMode, func(m *Model) {
		m.state.Rollback.AppNamespace = charStr("team-a")
		m.state.Rollback.SelectedIdx = 0
	}), "y"},
	{"confirm: y with no namespace", h3Both(h4ConfirmMode, func(m *Model) { m.state.Rollback.AppNamespace = nil }), "y"},
	{"confirm, no rows: y", h3Both(h4ConfirmMode, h4RollbackNoRows), "y"},
	{"confirm, cursor past the rows: enter on Confirm", h3Both(h4ConfirmMode, func(m *Model) {
		m.state.Rollback.SelectedIdx = 3
		m.state.Rollback.ConfirmSelected = 0
	}), "enter"},
	{"confirm: p with prune on", h3Both(h4ConfirmMode, h4RollbackOptions), "p"},
	{"confirm: w with watch on", h3Both(h4ConfirmMode, h4RollbackOptions), "w"},
	{"confirm: left on Cancel", h3Both(h4ConfirmMode, h4RollbackSel(1)), "left"},
	{"confirm: right on Confirm", h3Both(h4ConfirmMode, h4RollbackSel(0)), "right"},
	{"list: d past the last row", func(m *Model) { m.state.Rollback.SelectedIdx = 3 }, "d"},
	{"confirm: d", h4ConfirmMode, "d"},
	{"list, loading: d", h4RollbackLoading, "d"},
	{"no rollback state: d", h4NoRollback, "d"},
}

func TestChar_H4_RollbackKeys(t *testing.T) {
	var b strings.Builder
	for _, c := range h4RollbackKeyCases() {
		m := h4RollbackModel()
		apiLog := h4API(t, m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h4KeyCall(m, m.handleRollbackModeKeys, "handleRollbackModeKeys", c.key)))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h4_rollback_keys", b.String())
}

func TestChar_H4_RollbackDiffKey(t *testing.T) {
	var b strings.Builder
	for _, c := range []h4KeyScenario{
		{"list: d on the second row", h4ListMode, "d"},
		{"list: d on the first row, no namespace", func(m *Model) {
			m.state.Rollback.SelectedIdx = 0
			m.state.Rollback.AppNamespace = nil
		}, "d"},
	} {
		m := h4RollbackModel()
		apiLog := h4API(t, m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h4Peek(t, m, h4KeyCall(m, m.handleRollbackModeKeys, "handleRollbackModeKeys", c.key)))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h4_rollback_diff_key", b.String())
}

var h4FeedKeys = map[string]bool{"R": true, "enter": true, "y": true, "Y": true}

func h4KeyFeed(t *testing.T, m *Model, key string) string {
	t.Helper()
	m.state.Navigation.LastEscPressed = 0
	r := charStepResult{head: fmt.Sprintf("== key %q\n", key), before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey(key))
	out := charBlock(t, r, charCmd(t, r.cmd, false))
	if r.cmd == nil || !h4FeedKeys[key] {
		return out
	}
	return out + charStep(t, m, charRunWithTimeout(t, r.cmd))
}

type h4Flow struct {
	name  string
	model func() *Model
	setup func(m *Model)
	keys  []string
}

func h4RunFlows(t *testing.T, flows []h4Flow) string {
	t.Helper()
	var b strings.Builder
	for _, f := range flows {
		m := f.model()
		apiLog := h4API(t, m)
		f.setup(m)
		fmt.Fprintf(&b, "### %s\n", f.name)
		for _, k := range f.keys {
			b.WriteString(h4KeyFeed(t, m, k))
		}
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	return b.String()
}

var h4RollbackFlows = []h4Flow{
	{"apps: first-listed web, R, enter, p, y", h3Model, h3Cursor(1), []string{"R", "enter", "p", "y"}},
	{"apps: last-listed web, R, down, R, left, enter", h3Model, h3Cursor(2), []string{"R", "down", "R", "left", "enter"}},
	{"apps: api, R, enter, esc, esc", h3Model, h3Cursor(0), []string{"R", "enter", "esc", "esc"}},
	{"tree: child web in team-b, R, enter, y", h3TreeModel, h3TreeCursor(4), []string{"R", "enter", "y"}},
	{"tree: Deployment, R, R, w, y", h3TreeModel, h3TreeCursor(1), []string{"R", "R", "w", "y"}},
}

func TestChar_H4_RollbackFlows(t *testing.T) {
	compareWithGolden(t, "char_h4_rollback_flows", h4RunFlows(t, h4RollbackFlows))
}

func h4AppDeleteModel() *Model {
	m := h3Model()
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = charStr("web")
	m.state.Modals.DeleteAppNamespace = charStr("team-a")
	m.state.Modals.DeleteCascade = true
	m.state.Modals.DeletePropagationPolicy = "foreground"
	return m
}

func h4StaleAppDelete(m *Model) {
	m.state.Modals.DeleteConfirmationKey = "x"
	m.state.Modals.DeleteError = charStr("old error")
	m.state.Modals.DeleteLoading = true
	m.state.Modals.DeleteCascade = false
	m.state.Modals.DeletePropagationPolicy = "orphan"
}

func h4AppDeletePolicy(p string) func(m *Model) {
	return func(m *Model) { m.state.Modals.DeletePropagationPolicy = p }
}

func h4AppDeleteKey(k string) func(m *Model) {
	return func(m *Model) { m.state.Modals.DeleteConfirmationKey = k }
}

var h4ConfirmAppDeleteCases = []h4KeyScenario{
	{"q", h4StaleAppDelete, "q"},
	{"esc", h4StaleAppDelete, "esc"},
	{"ctrl+c", h4StaleAppDelete, "ctrl+c"},
	{"backspace on x", h4AppDeleteKey("x"), "backspace"},
	{"backspace on an empty key", h3NoSetup, "backspace"},
	{"backspace on 2 characters", h4AppDeleteKey("ab"), "backspace"},
	{"c with cascade on", h3NoSetup, "c"},
	{"c with cascade off", func(m *Model) { m.state.Modals.DeleteCascade = false }, "c"},
	{"p on foreground", h4AppDeletePolicy("foreground"), "p"},
	{"p on background", h4AppDeletePolicy("background"), "p"},
	{"p on orphan", h4AppDeletePolicy("orphan"), "p"},
	{"p on an empty policy", h4AppDeletePolicy(""), "p"},
	{"p on an unknown policy", h4AppDeletePolicy("Orphan"), "p"},
	{"space", h3NoSetup, "space"},
	{"space over x", h4AppDeleteKey("x"), "space"},
	{"f", h3NoSetup, "f"},
	{"x", h3NoSetup, "x"},
	{"n over y", h4AppDeleteKey("y"), "n"},
	{"enter", h4AppDeleteKey("x"), "enter"},
	{"tab", h3NoSetup, "tab"},
	{"ctrl+y", h3NoSetup, "ctrl+y"},
	{"y", h3NoSetup, "y"},
	{"Y", h3NoSetup, "Y"},
	{"y with cascade off and orphan", func(m *Model) {
		m.state.Modals.DeleteCascade = false
		m.state.Modals.DeletePropagationPolicy = "orphan"
	}, "y"},
	{"y with background, last-listed web in team-b", func(m *Model) {
		m.state.Modals.DeleteAppNamespace = charStr("team-b")
		m.state.Modals.DeletePropagationPolicy = "background"
	}, "y"},
	{"y with no namespace", func(m *Model) { m.state.Modals.DeleteAppNamespace = nil }, "y"},
	{"y for 2 selected apps", func(m *Model) {
		m.state.Modals.DeleteAppName = charStr("__MULTI__")
		m.state.Modals.DeleteAppNamespace = nil
		m.state.Selections.SelectedApps = map[string]bool{"api": true, "web": true}
		m.state.Modals.DeletePropagationPolicy = "background"
	}, "y"},
	{"y with no app name", func(m *Model) { m.state.Modals.DeleteAppName = nil }, "y"},
}

func TestChar_H4_ConfirmAppDeleteKeys(t *testing.T) {
	var b strings.Builder
	for _, c := range h4ConfirmAppDeleteCases {
		m := h4AppDeleteModel()
		apiLog := h4API(t, m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h4KeyCall(m, m.handleConfirmAppDeleteKeys, "handleConfirmAppDeleteKeys", c.key)))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h4_confirm_app_delete_keys", b.String())
}

func TestChar_H4_ConfirmAppDeleteSpaceText(t *testing.T) {
	m := h4AppDeleteModel()
	h4API(t, m)
	_, _ = m.handleConfirmAppDeleteKeys(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	got := fmt.Sprintf("space with text: key %q\n", m.state.Modals.DeleteConfirmationKey)
	m.state.Modals.DeleteConfirmationKey = ""
	_, _ = m.handleConfirmAppDeleteKeys(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	got += fmt.Sprintf("ctrl+a: key %q\n", m.state.Modals.DeleteConfirmationKey)
	compareWithGolden(t, "char_h4_confirm_app_delete_space", got)
}

var h4AppDeleteCases = []h4Scenario{
	{"cursor on api", h3Model, h3Cursor(0)},
	{"cursor on the first-listed web in team-a", h3Model, h3Cursor(1)},
	{"cursor on the last-listed web in team-b", h3Model, h3Cursor(2)},
	{"cursor past the end", h3Model, h3Cursor(99)},
	{"no apps", h3Model, func(m *Model) {
		m.state.Apps = nil
		m.state.Index = nil
	}},
	{"filter hides every app", h3Model, func(m *Model) { m.state.UI.ActiveFilter = "zzz" }},
	{"cursor on worker over a stale modal", h3Model, h3Both(h3Cursor(3), h4StaleAppDelete)},
	{"app without namespace", h3Model, func(m *Model) { m.state.Apps[1].AppNamespace = nil }},
	{"2 apps selected over a stale modal", h3Model, h3Both(h3Selected("api", "worker"), func(m *Model) {
		h4StaleAppDelete(m)
		m.state.Modals.DeleteAppNamespace = charStr("stale")
	})},
	{"1 app selected, cursor elsewhere", h3Model, h3Both(h3Selected("worker"), h3Cursor(0))},
	{"tree view", h3TreeModel, h3NoSetup},
	{"tree view with 2 apps selected", h3TreeModel, h3Selected("api", "worker")},
	{"projects view, cursor on a project", h3Model, h3InView(model.ViewProjects)},
	{"projects view with 2 apps selected", h3Model, h3Both(h3InView(model.ViewProjects), h3Selected("api", "worker"))},
}

func TestChar_H4_AppDelete(t *testing.T) {
	out := h4Run(t, h4AppDeleteCases, func(m *Model) h3Call { return h3Call{"handleAppDelete()", m.handleAppDelete} })
	compareWithGolden(t, "char_h4_app_delete", out)
}

func h4Panic(run func() (tea.Model, tea.Cmd)) (text string) {
	defer func() {
		if r := recover(); r != nil {
			text = fmt.Sprintf("panic: %v", r)
		}
	}()
	_, cmd := run()
	return fmt.Sprintf("no panic, cmd set: %t", cmd != nil)
}

func TestChar_H4_NegativeCursor(t *testing.T) {
	m := h3Model()
	h4API(t, m)
	m.state.Navigation.SelectedIdx = -1
	out := "handleAppDelete: " + h4Panic(m.handleAppDelete) + "\n"
	out += "handleRollback: " + h4Panic(m.handleRollback) + "\n"
	compareWithGolden(t, "char_h4_negative_cursor", out)
}

var h4AppDeleteFlows = []h4Flow{
	{"first-listed web: ctrl+d, y", h3Model, h3Cursor(1), []string{"ctrl+d", "y"}},
	{"last-listed web: ctrl+d, p, p, c, Y", h3Model, h3Cursor(2), []string{"ctrl+d", "p", "p", "c", "Y"}},
	{"api: ctrl+d, x, backspace, space, esc", h3Model, h3Cursor(0), []string{"ctrl+d", "x", "backspace", "space", "esc"}},
	{"2 selected: ctrl+d, p, y", h3Model, h3Selected("api", "worker"), []string{"ctrl+d", "p", "y"}},
}

func TestChar_H4_AppDeleteFlows(t *testing.T) {
	compareWithGolden(t, "char_h4_app_delete_flows", h4RunFlows(t, h4AppDeleteFlows))
}

func h4SortDeleteTargets(m *Model) {
	ts := m.state.Modals.ResourceDeleteTargets
	sort.Slice(ts, func(i, j int) bool { return ts[i].Kind+"/"+ts[i].Name < ts[j].Kind+"/"+ts[j].Name })
}

func h4MarkMissing(names ...string) func(m *Model) {
	return func(m *Model) {
		missing := "Missing"
		apiNs, teamB := "api", "team-b"
		nodes := []api.ResourceNode{
			{UID: "child-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "web", Namespace: &teamB},
			{UID: "dep-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "api", Namespace: &apiNs},
			{UID: "cm-uid", Version: "v1", Kind: "ConfigMap", Name: "api-config", Namespace: &apiNs, Health: &api.ResourceHealth{Status: &missing}},
			{UID: "svc-uid", Version: "v1", Kind: "Service", Name: "api-svc", Namespace: &apiNs},
		}
		for i := range nodes {
			for _, n := range names {
				if nodes[i].Name == n {
					nodes[i].Health = &api.ResourceHealth{Status: &missing}
				}
			}
		}
		m.treeView.UpsertAppTree("api", &api.ResourceTree{Nodes: nodes})
	}
}

func h4StaleResourceDelete(m *Model) {
	md := &m.state.Modals
	md.ResourceDeleteAppNamespace = charStr("stale-ns")
	md.ResourceDeleteConfirmationKey = "x"
	md.ResourceDeleteError = charStr("old error")
	md.ResourceDeleteLoading = true
	md.ResourceDeleteCascade = false
	md.ResourceDeletePropagationPolicy = "orphan"
	md.ResourceDeleteForce = true
}

func h4ChildResourceSelected(m *Model) {
	h3ChildTree(m)
	for i := 0; i < m.treeView.VisibleCount(); i++ {
		m.treeView.SetSelectedIndex(i)
		if _, kind, _, name, _ := m.treeView.SelectedResource(); kind == "Deployment" && name == "web" {
			m.treeView.ToggleSelection()
		}
	}
	m.treeView.SetSelectedIndex(0)
}

var h4ResourceDeleteCases = []h4Scenario{
	{"apps view", h3TreeModel, h3InView(model.ViewApps)},
	{"apps view with the Service selected in the tree", h3TreeModel, h3Both(h3TreeSelect(3), h3InView(model.ViewApps))},
	{"no tree view", h3TreeModel, func(m *Model) { m.treeView = nil }},
	{"cursor on the Missing ConfigMap", h3TreeModel, h3TreeCursor(2)},
	{"cursor on the app root", h3TreeModel, h3TreeCursor(0)},
	{"cursor on the child app", h3TreeModel, h3TreeCursor(4)},
	{"empty tree", h3TreeModel, h3EmptyTree},
	{"only selection went Missing", h3TreeModel, h3Both(h3TreeSelect(3), h4MarkMissing("api-svc"))},
	{"cursor on the Deployment over a stale modal", h3TreeModel, h3Both(h4StaleResourceDelete, h3TreeCursor(1))},
	{"Deployment and Service selected", h3TreeModel, h3TreeSelect(1, 3)},
	{"Deployment and Service selected, Service went Missing", h3TreeModel, h3Both(h3TreeSelect(1, 3), h4MarkMissing("api-svc"))},
	{"Service selected, cursor on the Missing ConfigMap", h3TreeModel, h3Both(h3TreeSelect(3), h3TreeCursor(2))},
	{"a resource of the child tree selected", h3TreeModel, h4ChildResourceSelected},
	{"no tree app, cursor on the Service", h3TreeModel, h3Both(h4NoTreeApp, h3TreeCursor(3))},
}

func TestChar_H4_ResourceDelete(t *testing.T) {
	var b strings.Builder
	for _, c := range h4ResourceDeleteCases {
		m := c.model()
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		r := charStepResult{head: "== handleResourceDelete()\n", before: charDump(m), m: m}
		r.next, r.cmd = m.handleResourceDelete()
		h4SortDeleteTargets(m)
		b.WriteString(charBlock(t, r, charCmd(t, r.cmd, true)) + "\n")
	}
	compareWithGolden(t, "char_h4_resource_delete", b.String())
}

func h4ResourceDeleteModel() *Model {
	m := h3TreeModel()
	m.state.Mode = model.ModeConfirmResourceDelete
	m.state.Modals.ResourceDeleteAppName = charStr("api")
	m.state.Modals.ResourceDeleteAppNamespace = charStr("argocd")
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{
		{AppName: "api", Group: "apps", Version: "v1", Kind: "Deployment", Namespace: "api", Name: "api"},
		{AppName: "api", Version: "v1", Kind: "Service", Namespace: "api", Name: "api-svc"},
	}
	m.state.Modals.ResourceDeleteCascade = true
	m.state.Modals.ResourceDeletePropagationPolicy = "foreground"
	return m
}

func h4ResourceDeletePolicy(p string) func(m *Model) {
	return func(m *Model) { m.state.Modals.ResourceDeletePropagationPolicy = p }
}

func h4ResourceDeleteKey(k string) func(m *Model) {
	return func(m *Model) { m.state.Modals.ResourceDeleteConfirmationKey = k }
}

var h4ConfirmResourceDeleteCases = []h4KeyScenario{
	{"q", h4StaleResourceDelete, "q"},
	{"esc", h4StaleResourceDelete, "esc"},
	{"ctrl+c", h4StaleResourceDelete, "ctrl+c"},
	{"backspace on x", h4ResourceDeleteKey("x"), "backspace"},
	{"backspace on an empty key", h3NoSetup, "backspace"},
	{"backspace on 2 characters", h4ResourceDeleteKey("ab"), "backspace"},
	{"c with cascade on", h3NoSetup, "c"},
	{"c with cascade off", func(m *Model) { m.state.Modals.ResourceDeleteCascade = false }, "c"},
	{"p on foreground", h4ResourceDeletePolicy("foreground"), "p"},
	{"p on background", h4ResourceDeletePolicy("background"), "p"},
	{"p on orphan", h4ResourceDeletePolicy("orphan"), "p"},
	{"p on an empty policy", h4ResourceDeletePolicy(""), "p"},
	{"p on an unknown policy", h4ResourceDeletePolicy("Orphan"), "p"},
	{"f with force off", h3NoSetup, "f"},
	{"f with force on", func(m *Model) { m.state.Modals.ResourceDeleteForce = true }, "f"},
	{"space", h3NoSetup, "space"},
	{"space over x", h4ResourceDeleteKey("x"), "space"},
	{"x", h3NoSetup, "x"},
	{"n over y", h4ResourceDeleteKey("y"), "n"},
	{"enter", h4ResourceDeleteKey("x"), "enter"},
	{"tab", h3NoSetup, "tab"},
	{"y", h3NoSetup, "y"},
	{"Y", h3NoSetup, "Y"},
	{"y with force", func(m *Model) { m.state.Modals.ResourceDeleteForce = true }, "y"},
	{"y with cascade off", func(m *Model) { m.state.Modals.ResourceDeleteCascade = false }, "y"},
	{"y with orphan and force", func(m *Model) {
		m.state.Modals.ResourceDeletePropagationPolicy = "orphan"
		m.state.Modals.ResourceDeleteForce = true
	}, "y"},
	{"y with background", h4ResourceDeletePolicy("background"), "y"},
	{"y with no app name", func(m *Model) { m.state.Modals.ResourceDeleteAppName = nil }, "y"},
	{"y with no targets", func(m *Model) { m.state.Modals.ResourceDeleteTargets = nil }, "y"},
}

func TestChar_H4_ConfirmResourceDeleteKeys(t *testing.T) {
	var b strings.Builder
	for _, c := range h4ConfirmResourceDeleteCases {
		m := h4ResourceDeleteModel()
		apiLog := h4API(t, m)
		c.setup(m)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString(h3Direct(t, m, h4KeyCall(m, m.handleConfirmResourceDeleteKeys, "handleConfirmResourceDeleteKeys", c.key)))
		b.WriteString(h3Requests(apiLog) + "\n")
	}
	compareWithGolden(t, "char_h4_confirm_resource_delete_keys", b.String())
}

func TestChar_H4_ConfirmResourceDeleteSpaceText(t *testing.T) {
	m := h4ResourceDeleteModel()
	h4API(t, m)
	_, _ = m.handleConfirmResourceDeleteKeys(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	got := fmt.Sprintf("space with text: key %q\n", m.state.Modals.ResourceDeleteConfirmationKey)
	compareWithGolden(t, "char_h4_confirm_resource_delete_space", got)
}

var h4ResourceDeleteFlows = []h4Flow{
	{"Deployment: ctrl+d, f, p, y", h3TreeModel, h3TreeCursor(1), []string{"ctrl+d", "f", "p", "y"}},
	{"Service: ctrl+d, c, Y", h3TreeModel, h3TreeCursor(3), []string{"ctrl+d", "c", "Y"}},
	{"child tree resource: ctrl+d, p, p, y", h3TreeModel, h4ChildResourceSelected, []string{"ctrl+d", "p", "p", "y"}},
	{"Deployment: ctrl+d, x, esc", h3TreeModel, h3TreeCursor(1), []string{"ctrl+d", "x", "esc"}},
}

func TestChar_H4_ResourceDeleteFlows(t *testing.T) {
	compareWithGolden(t, "char_h4_resource_delete_flows", h4RunFlows(t, h4ResourceDeleteFlows))
}

type h4Capture struct {
	name  string
	model func() *Model
	setup func(m *Model)
	key   string
}

var h4Captures = []h4Capture{
	{"rollback: open from the first-listed web", h3Model, h3Cursor(1), "R"},
	{"rollback: y in confirm", func() *Model {
		m := h4RollbackModel()
		h4ConfirmMode(m)
		return m
	}, h3NoSetup, "y"},
	{"app delete: y on web in team-a", h4AppDeleteModel, h3NoSetup, "y"},
	{"app delete: y for 2 selected apps", h4AppDeleteModel, func(m *Model) {
		m.state.Modals.DeleteAppName = charStr("__MULTI__")
		m.state.Selections.SelectedApps = map[string]bool{"worker": true}
	}, "y"},
	{"resource delete: y", h4ResourceDeleteModel, h3NoSetup, "y"},
}

func h4Retarget(m *Model) {
	m.switchEpoch = 4
	m.state.Navigation.SelectedIdx = 0
	m.state.Modals.DeleteAppName = charStr("api")
	m.state.Modals.DeleteAppNamespace = charStr("argocd")
	m.state.Modals.DeleteCascade = false
	m.state.Modals.DeletePropagationPolicy = "orphan"
	m.state.Selections.SelectedApps = map[string]bool{"api": true}
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{{AppName: "api", Kind: "ConfigMap", Name: "other"}}
	m.state.Modals.ResourceDeleteForce = true
	if m.state.Rollback != nil {
		m.state.Rollback.AppName = "api"
		m.state.Rollback.SelectedIdx = 2
		m.state.Rollback.Prune = true
	}
}

func TestChar_H4_CommandsCaptureEpochAndTarget(t *testing.T) {
	var b strings.Builder
	for _, c := range h4Captures {
		m := c.model()
		oldLog := h4API(t, m)
		m.switchEpoch = 3
		c.setup(m)
		m.state.Navigation.LastEscPressed = 0
		_, cmd := m.handleKeyMsg(charKey(c.key))
		newLog := h4API(t, m)
		h4Retarget(m)
		msg := charRunWithTimeout(t, cmd)
		fmt.Fprintf(&b, "### %s\n", c.name)
		b.WriteString("old server " + h3Requests(oldLog))
		b.WriteString("new server " + h3Requests(newLog))
		b.WriteString(charStep(t, m, msg) + "\n")
	}
	compareWithGolden(t, "char_h4_capture", b.String())
}

var h4MultiDeleteFlows = []h4Flow{
	{"2 selected: ctrl+d, c, y", h3Model, h3Selected("api", "worker"), []string{"ctrl+d", "c", "y"}},
	{"2 selected: ctrl+d, c, p, p, Y", h3Model, h3Selected("api", "worker"), []string{"ctrl+d", "c", "p", "p", "Y"}},
	{"2 selected: ctrl+d, p, p, y", h3Model, h3Selected("api", "worker"), []string{"ctrl+d", "p", "p", "y"}},
}

func TestChar_H4_MultiAppDeleteFlags(t *testing.T) {
	compareWithGolden(t, "char_h4_multi_app_delete_flags", h4RunFlows(t, h4MultiDeleteFlows))
}
