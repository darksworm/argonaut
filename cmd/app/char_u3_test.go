package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

type u3Case struct {
	name  string
	setup func(m *Model)
	msg   tea.Msg
	exec  bool
}

func u3Run(t *testing.T, cases []u3Case, components ...string) string {
	t.Helper()
	logs := h1Logs(t)
	var b strings.Builder
	for _, c := range cases {
		m := u2Model()
		if c.setup != nil {
			c.setup(m)
		}
		logs.buf.Reset()
		fmt.Fprintf(&b, "### %s\n", c.name)
		r := charStepResult{head: charMsgHead(c.msg), before: charDump(m), m: m}
		r.next, r.cmd = m.Update(c.msg)
		b.WriteString(charBlock(t, r, charCmd(t, r.cmd, c.exec)))
		b.WriteString(u2LogLines(logs, components...))
		b.WriteString("\n")
	}
	return b.String()
}

type u3Watchers struct {
	app, tree int
	treeDone  chan struct{}
}

func (w *u3Watchers) install(m *Model) {
	m.appWatchCleanup = func() { w.app++ }
	m.treeWatchCleanups = []func(){func() { w.tree++ }, nil}
	w.treeDone = make(chan struct{})
	m.treeStreamDone = w.treeDone
}

func (w *u3Watchers) String() string {
	closed := false
	if w.treeDone != nil {
		select {
		case <-w.treeDone:
			closed = true
		default:
		}
	}
	return fmt.Sprintf("app watch cleanups: %d, tree watch cleanups: %d, old tree stream done closed: %t\n", w.app, w.tree, closed)
}

func u3RunWatched(t *testing.T, cases []u3Case, components ...string) string {
	t.Helper()
	var b strings.Builder
	for _, c := range cases {
		w := &u3Watchers{}
		setup := c.setup
		c.setup = func(m *Model) {
			w.install(m)
			if setup != nil {
				setup(m)
			}
		}
		b.WriteString(strings.TrimSuffix(u3Run(t, []u3Case{c}, components...), "\n"))
		b.WriteString(w.String() + "\n")
	}
	return b.String()
}

func u3Err(category apperrors.ErrorCategory, severity apperrors.ErrorSeverity, action string) *apperrors.ArgonautError {
	return &apperrors.ArgonautError{Category: category, Severity: severity, Code: "E42",
		Message: "server said no", Details: "detail text", UserAction: action}
}

func u3Mode(mode model.Mode) func(m *Model) {
	return func(m *Model) { m.state.Mode = mode }
}

func u3All(setups ...func(m *Model)) func(m *Model) {
	return func(m *Model) {
		for _, s := range setups {
			s(m)
		}
	}
}

func u3DiffLoading(m *Model) {
	m.state.Diff = &model.DiffState{Title: "diff of web", Content: []string{"+a"}, Loading: true}
}

func u3ConfirmSyncLoading(m *Model) {
	m.state.Modals.ConfirmSyncLoading = true
	m.state.Modals.ConfirmTarget = charStr("web")
}

func u3InitialLoading(m *Model) { m.state.Modals.InitialLoading = true }

func u3ContextsView(m *Model) { m.state.Navigation.View = model.ViewContexts }

func u3StructuredCases() []u3Case {
	network := u3Err(apperrors.ErrorNetwork, apperrors.SeverityMedium, "")
	withAction := u3Err(apperrors.ErrorNetwork, apperrors.SeverityMedium, "check the server")
	low := u3Err(apperrors.ErrorNetwork, apperrors.SeverityLow, "")
	auth := u3Err(apperrors.ErrorAuth, apperrors.SeverityMedium, "")
	high := u3Err(apperrors.ErrorNetwork, apperrors.SeverityHigh, "")
	highAuth := u3Err(apperrors.ErrorAuth, apperrors.SeverityHigh, "")
	msg := func(e *apperrors.ArgonautError) model.StructuredErrorMsg {
		return model.StructuredErrorMsg{Error: e, SwitchEpoch: 2}
	}
	loading := u3All(u3DiffLoading, u3ConfirmSyncLoading, u3InitialLoading, u3Mode(model.ModeLoading))
	return []u3Case{
		{"stale epoch: dropped", loading, model.StructuredErrorMsg{Error: high, SwitchEpoch: 1}, false},
		{"nil error, normal mode: nothing to clear", nil, msg(nil), false},
		{"nil error with every loading state: loading cleared, confirm-sync sets error mode", loading, msg(nil), false},
		{"error without user action, normal mode", nil, msg(network), false},
		{"error with user action, normal mode", nil, msg(withAction), false},
		{"low severity error: auto hide armed", nil, msg(low), false},
		{"error on top of an earlier error", func(m *Model) {
			m.state.ErrorState = &model.ErrorState{History: []apperrors.ArgonautError{*low}, Current: low}
		}, msg(network), false},
		{"diff loading", u3DiffLoading, msg(network), false},
		{"confirm-sync loading", u3ConfirmSyncLoading, msg(network), false},
		{"initial loading modal", u3InitialLoading, msg(network), false},
		{"category auth, normal mode", nil, msg(auth), false},
		{"category auth, loading mode", u3Mode(model.ModeLoading), msg(auth), false},
		{"mode loading, network error", u3Mode(model.ModeLoading), msg(network), false},
		{"another mode (search), network error: mode kept", u3Mode(model.ModeSearch), msg(network), false},
		{"high severity, normal mode", nil, msg(high), false},
		{"high severity and category auth: high severity wins", nil, msg(highAuth), false},
		{"confirm-sync loading and category auth: auth wins", u3ConfirmSyncLoading, msg(auth), false},
		{"confirm-sync loading and high severity", u3ConfirmSyncLoading, msg(high), false},
		{"contexts view, category auth: mode kept", u3ContextsView, msg(auth), false},
		{"contexts view, loading mode: mode kept", u3All(u3ContextsView, u3Mode(model.ModeLoading)), msg(network), false},
		{"contexts view, high severity: mode kept", u3ContextsView, msg(high), false},
		{"contexts view, confirm-sync loading: error mode all the same", u3All(u3ContextsView, u3ConfirmSyncLoading), msg(highAuth), false},
		{"contexts view, nil error with every loading state", u3All(u3ContextsView, loading), msg(nil), false},
	}
}

func TestChar_U3_StructuredError(t *testing.T) {
	compareWithGolden(t, "char_u3_structured_error", u3Run(t, u3StructuredCases(), "status", "tui"))
}

func u3TreeView(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "api", AppNamespace: charStr("argocd")}
	m.state.Events = &model.EventsState{Loading: true}
}

func u3Rollback(loading bool) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = model.ModeRollback
		m.state.Modals.RollbackAppName = charStr("web")
		m.state.Rollback = &model.RollbackState{AppName: "web", Loading: loading, Mode: "confirm", Error: "old"}
	}
}

func u3RollbackNoState(m *Model) {
	m.state.Mode = model.ModeRollback
	m.state.Modals.RollbackAppName = charStr("web")
}

func u3ApiCases() []u3Case {
	plain := model.ApiErrorMsg{Message: "boom", SwitchEpoch: 2}
	full := model.ApiErrorMsg{Message: "unavailable", StatusCode: 503, ErrorCode: 14, Details: "upstream down", SwitchEpoch: 2}
	return []u3Case{
		{"stale epoch: dropped, the watch keeps running", u3All(u3DiffLoading, u3InitialLoading), model.ApiErrorMsg{Message: "boom", SwitchEpoch: 1}, false},
		{"auth-required mode: suppressed, the watch stops", u3All(u3Mode(model.ModeAuthRequired), u3DiffLoading, u3InitialLoading, u3TreeView), plain, false},
		{"no status code", nil, plain, true},
		{"status code, error code and details", nil, full, true},
		{"diff loading", u3DiffLoading, plain, true},
		{"confirm-sync loading in confirm-sync mode", u3All(u3ConfirmSyncLoading, u3Mode(model.ModeConfirmSync)), plain, true},
		{"confirm-sync loading in loading mode: mode kept", u3All(u3ConfirmSyncLoading, u3Mode(model.ModeLoading)), plain, true},
		{"confirm-sync mode without confirm-sync loading: mode kept", u3Mode(model.ModeConfirmSync), plain, true},
		{"initial loading modal", u3InitialLoading, plain, true},
		{"tree view: tree watchers stop, pane closes, back to apps", u3TreeView, plain, true},
		{"rollback mode, state not loading: error inline", u3Rollback(false), full, true},
		{"rollback mode, state not loading, in the tree view", u3All(u3TreeView, u3Rollback(false)), plain, true},
		{"rollback mode, state loading: generic error", u3Rollback(true), full, true},
		{"rollback mode, no state but an app name: generic error", u3RollbackNoState, plain, true},
		{"rollback mode, no state and no app name: generic error", u3Mode(model.ModeRollback), plain, true},
	}
}

func TestChar_U3_ApiError(t *testing.T) {
	compareWithGolden(t, "char_u3_api_error", u3RunWatched(t, u3ApiCases(), "status"))
}

func TestChar_U3_RenderingAndTip(t *testing.T) {
	cases := []u3Case{
		{"pause rendering", nil, pauseRenderingMsg{}, false},
		{"resume rendering", func(m *Model) { m.inPager = true }, resumeRenderingMsg{}, false},
		{"delta tip expired", func(m *Model) { m.inPager = true; m.deltaHintOffered = true }, deltaHintExpiredMsg{}, false},
	}
	compareWithGolden(t, "char_u3_rendering", u3Run(t, cases))
}

func u3DeltaSeams(t *testing.T, onPath bool) {
	t.Helper()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	origOnPath, origEnv := deltaOnPath, detectInstallEnv
	t.Cleanup(func() { deltaOnPath, detectInstallEnv = origOnPath, origEnv })
	deltaOnPath = func() bool { return onPath }
	detectInstallEnv = func() installEnv { return installEnv{GOOS: "linux", OSID: "debian"} }
}

func u3InPager(m *Model) { m.inPager = true; m.state.Mode = model.ModeDiff }

func TestChar_U3_PagerDone(t *testing.T) {
	u3DeltaSeams(t, false)
	cases := []u3Case{
		{"error: error state and a SetModeMsg command", u3All(u3InPager, u3DiffLoading),
			pagerDoneMsg{Err: errors.New("less: not found"), Diff: true}, true},
		{"no error, no diff state", u3InPager, pagerDoneMsg{}, false},
		{"no error, diff state loading", u3All(u3InPager, u3DiffLoading), pagerDoneMsg{}, false},
		{"no error, diff shown: the delta tip is offered", u3All(u3InPager, u3DiffLoading), pagerDoneMsg{Diff: true}, false},
		{"no error, diff shown, tip already offered this session", u3All(u3InPager, func(m *Model) { m.deltaHintOffered = true }),
			pagerDoneMsg{Diff: true}, false},
	}
	compareWithGolden(t, "char_u3_pager_done", u3Run(t, cases, "pager", "diff"))
}

func TestChar_U3_PagerDoneDeltaInstalled(t *testing.T) {
	u3DeltaSeams(t, true)
	cases := []u3Case{{"no error, diff shown, delta installed: no tip", u3InPager, pagerDoneMsg{Diff: true}, false}}
	compareWithGolden(t, "char_u3_pager_done_delta_installed", u3Run(t, cases, "pager", "diff"))
}

func TestChar_U3_K9sDone(t *testing.T) {
	inK9s := func(m *Model) { m.inPager = true; m.state.Mode = model.ModeLoading }
	cases := []u3Case{
		{"error: k9s error popup", inK9s, k9sDoneMsg{Err: errors.New("exit status 1")}, false},
		{"no error: normal mode", inK9s, k9sDoneMsg{}, false},
	}
	compareWithGolden(t, "char_u3_k9s_done", u3Run(t, cases, "k9s"))
}

func u3AuthCases() []u3Case {
	msg := model.AuthErrorMsg{Error: errors.New("token expired"), SwitchEpoch: 2}
	asked := &model.RollbackState{AppName: "web", Loading: true, Mode: "confirm", Error: "old"}
	ofTheRollback := model.AuthErrorMsg{Error: msg.Error, SwitchEpoch: 2, AskedRollback: asked}
	askedRollbackOpen := func(m *Model) {
		u3Rollback(true)(m)
		m.state.Rollback = asked
	}
	return []u3Case{
		{"stale epoch: dropped, the watch keeps running", u3All(u3InitialLoading, u3Rollback(true)),
			model.AuthErrorMsg{Error: errors.New("token expired"), SwitchEpoch: 1}, false},
		{"rollback mode, the rollback's own request: auth error inline", u3All(u3InitialLoading, askedRollbackOpen), ofTheRollback, false},
		{"rollback mode, another request: held", u3All(u3InitialLoading, u3Rollback(true)), msg, false},
		{"rollback mode, no state: held", u3RollbackNoState, msg, false},
		{"another mode: auth-required batch", u3All(u3InitialLoading, u3DiffLoading), msg, true},
		{"another mode in the tree view: view kept", u3TreeView, msg, false},
	}
}

func TestChar_U3_AuthError(t *testing.T) {
	got := u3RunWatched(t, u3AuthCases(), "status")
	m := u2Model()
	_, cmd := m.Update(model.AuthErrorMsg{Error: errors.New("token expired"), SwitchEpoch: 2})
	got += "### the outer command of the batch, run once\n"
	if cmd == nil {
		got += "nil\n"
	} else {
		got += fmt.Sprintf("%T\n", charRunWithTimeout(t, cmd))
	}
	got += fmt.Sprintf("model err: %v\n", m.err)
	compareWithGolden(t, "char_u3_auth_error", got)
}

func u3View(v model.View) *model.View { return &v }

func u3NavCases() []u3Case {
	clusters := map[string]bool{"in-cluster": true}
	namespaces := map[string]bool{"team-a": true}
	projects := map[string]bool{"shop": true, "batch": true, "off": false}
	apps := map[string]bool{"web": true}
	withScope := func(m *Model) {
		m.state.Navigation.View = model.ViewApps
		m.state.Navigation.SelectedIdx = 3
		m.listNav.SetItemCount(10)
		m.listNav.SetViewportHeight(3)
		m.listNav.SetCursor(6)
		m.state.Selections.ScopeClusters = map[string]bool{"old": true}
		m.state.Selections.SelectedApps = charCheckSet("api")
		m.scopeVersion = 5
	}
	same := func(m *Model) {
		withScope(m)
		m.watchScopeProjects = []string{"batch", "shop"}
	}
	return []u3Case{
		{"none set", withScope, model.NavigationUpdateMsg{}, false},
		{"view alone", withScope, model.NavigationUpdateMsg{NewView: u3View(model.ViewNamespaces)}, false},
		{"clusters alone", withScope, model.NavigationUpdateMsg{ScopeClusters: clusters}, false},
		{"empty clusters map: set, not skipped", withScope, model.NavigationUpdateMsg{ScopeClusters: map[string]bool{}}, false},
		{"namespaces alone", withScope, model.NavigationUpdateMsg{ScopeNamespaces: namespaces}, false},
		{"projects alone, scope changes: restart scheduled", withScope, model.NavigationUpdateMsg{ScopeProjects: projects}, false},
		{"projects alone, scope unchanged: no restart", same, model.NavigationUpdateMsg{ScopeProjects: projects}, false},
		{"projects with only false entries, no watch scope: no restart", withScope,
			model.NavigationUpdateMsg{ScopeProjects: map[string]bool{"off": false}}, false},
		{"selected apps alone", withScope, model.NavigationUpdateMsg{SelectedApps: apps}, false},
		{"reset navigation alone", withScope, model.NavigationUpdateMsg{ShouldResetNavigation: true}, false},
		{"clear lower level selections alone: ignored", withScope, model.NavigationUpdateMsg{ShouldClearLowerLevelSelections: true}, false},
		{"all set", withScope, model.NavigationUpdateMsg{NewView: u3View(model.ViewProjects), ScopeClusters: clusters,
			ScopeNamespaces: namespaces, ScopeProjects: projects, SelectedApps: apps,
			ShouldResetNavigation: true, ShouldClearLowerLevelSelections: true}, false},
	}
}

func TestChar_U3_NavigationUpdate(t *testing.T) {
	compareWithGolden(t, "char_u3_navigation_update", u3Run(t, u3NavCases(), "watch"))
}

func TestChar_U3_WatchScopeDebounce(t *testing.T) {
	scoped := func(m *Model) {
		m.scopeVersion = 7
		m.state.Selections.ScopeProjects = map[string]bool{"shop": true}
		m.lastResourceVersion = "rv-9"
	}
	cases := []u3Case{
		{"stale version: dropped", scoped, watchScopeDebounceMsg{version: 6}, false},
		{"current version: the watch restarts with the scope", scoped, watchScopeDebounceMsg{version: 7}, false},
		{"current version without a server: nothing to start", func(m *Model) { scoped(m); m.state.Server = nil },
			watchScopeDebounceMsg{version: 7}, false},
	}
	compareWithGolden(t, "char_u3_watch_scope_debounce", u3Run(t, cases, "watch", "api_integration"))
}
