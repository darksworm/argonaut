package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/autocomplete"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/tui/listnav"
)

// Characterization of slice M3: NewModel, validateDefaultViewScope,
// validateAuthentication (model_init.go), getNavigatorContext and
// executeNavigation (nav_router.go), performContextSwitch and
// handleContextSwitchResult (context_switch.go). Nothing here drives the help
// modal, renders the apps list or the startup warning modal, or pins what a
// context switch does to the app watch (rule 7, PR 300).

// m3LogBuffer collects the log lines written while a test runs.
type m3LogBuffer struct {
	buf bytes.Buffer
}

// m3Logs sends the default logger to a buffer at debug level until the test ends.
func m3Logs(t *testing.T) *m3LogBuffer {
	t.Helper()
	logs := &m3LogBuffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(&logs.buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return logs
}

// take returns the log lines of the auth, context-switch and status
// components since the last call, with r applied, and empties the buffer.
func (l *m3LogBuffer) take(r *strings.Replacer) string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		if m3SliceComponent(line) {
			out = append(out, r.Replace(line))
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

// m3SliceComponent reports whether a log line comes from a component the
// M3 targets log through.
func m3SliceComponent(line string) bool {
	for _, c := range []string{"component=auth", "component=context-switch", "component=status"} {
		if strings.Contains(line, c) {
			return true
		}
	}
	return false
}

// m3Diff is a transcript block for the change between 2 dumps.
func m3Diff(label, before, after string) string {
	diff := charDiff(before, after)
	if diff == "" {
		return label + ": unchanged\n"
	}
	return label + ":\n" + charIndent(diff+"\n")
}

// m3Theme starts the test on the default palette and puts back the one it found:
// theme navigation and context switches write package-level styles.
func m3Theme(t *testing.T) {
	t.Helper()
	charKeepTheme(t)
	applyTheme(theme.Default())
}

// ---------------------------------------------------------------- NewModel

func TestChar_M3_NewModelFromNil(t *testing.T) {
	m := NewModel(nil)
	got := m3Diff("NewModel(nil) against a zero Model", charDump(&Model{}), charDump(m))
	compareWithGolden(t, "char_m3_new_model", m3DropAutocomplete(got))
	if !reflect.DeepEqual(m.autocompleteEngine, autocomplete.NewAutocompleteEngine()) {
		t.Errorf("autocompleteEngine is not a fresh engine")
	}
}

// m3DropAutocomplete leaves the command list of the autocomplete engine out
// of a transcript: it belongs to the command bar, not to NewModel.
func m3DropAutocomplete(transcript string) string {
	var out []string
	for _, line := range strings.SplitAfter(transcript, "\n") {
		if !strings.HasPrefix(line, "  + autocompleteEngine.") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "")
}

// The dump prints only the type name of library values, so these fields of
// NewModel are checked one by one.
func TestChar_M3_NewModelLibraryFields(t *testing.T) {
	cfg := config.GetDefaultConfig()
	cfg.DefaultView = "apps"
	m := NewModel(cfg)
	if m.config != cfg {
		t.Errorf("NewModel(cfg) keeps a copy of cfg instead of the pointer")
	}
	if !reflect.DeepEqual(NewModel(nil).config, config.GetDefaultConfig()) {
		t.Errorf("NewModel(nil) config = %+v, want the default config", NewModel(nil).config)
	}
	if !reflect.DeepEqual(m.spinner.Spinner, spinner.Dot) {
		t.Errorf("spinner = %+v, want spinner.Dot", m.spinner.Spinner)
	}
	if got := m.spinner.Style.GetForeground(); got != magentaBright {
		t.Errorf("spinner foreground = %v, want magentaBright %v", got, magentaBright)
	}
	if cap(m.treeStream) != 64 || len(m.treeStream) != 0 {
		t.Errorf("treeStream cap %d len %d, want an empty channel of 64", cap(m.treeStream), len(m.treeStream))
	}
	if now := unpinnedModelClock(); time.Since(now) > time.Minute || time.Until(now) > time.Minute || now.Location() != time.Local {
		t.Errorf("the app starts models with the clock %v, want the wall clock in local time", now)
	}
}

func TestChar_M3_NewModelTables(t *testing.T) {
	m := NewModel(nil)
	if !reflect.DeepEqual(m.appsTable.Columns(), newAppsTable().Columns()) {
		t.Errorf("appsTable columns = %+v, want newAppsTable's", m.appsTable.Columns())
	}
	simple := newSimpleTable().Columns()
	for name, tbl := range map[string][]any{
		"clustersTable":   {m.clustersTable.Columns()},
		"namespacesTable": {m.namespacesTable.Columns()},
		"projectsTable":   {m.projectsTable.Columns()},
	} {
		if !reflect.DeepEqual(tbl[0], simple) {
			t.Errorf("%s columns = %+v, want newSimpleTable's %+v", name, tbl[0], simple)
		}
	}
	if reflect.DeepEqual(newAppsTable().Columns(), simple) {
		t.Fatalf("the table check cannot tell the 2 table kinds apart")
	}
}

var m3DefaultViews = []string{
	"", "   ", "bogus", "bogus prod", "apps", "app web", "clusters", "cluster prod", "cls prod extra",
	"ns", "ns web", "namespace web", "proj shop", "project shop", "appsets", "appset fleet", "as fleet",
}

func TestChar_M3_NewModelDefaultView(t *testing.T) {
	base := charDump(NewModel(nil))
	var b strings.Builder
	for _, dv := range m3DefaultViews {
		cfg := config.GetDefaultConfig()
		cfg.DefaultView = dv
		m := NewModel(cfg)
		b.WriteString(m3Diff(fmt.Sprintf("== default_view %q, against NewModel(nil)", dv), base, charDump(m)))
	}
	compareWithGolden(t, "char_m3_new_model_default_view", b.String())
}

// -------------------------------------------------- validateDefaultViewScope

// m3ScopeModel has the standard apps loaded, 2 application sets in the index,
// a scoped selection and a cursor away from the top, so a reset shows.
func m3ScopeModel() *Model {
	m := NewModel(nil)
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Index.ApplicationSets = []string{"alpha", "fleet"}
	m.state.Navigation.View = model.ViewProjects
	m.state.Navigation.SelectedIdx = 2
	m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{"prod"})
	m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{"web"})
	return m
}

type m3ScopeCase struct {
	name    string
	pending *defaultViewScope
	noIndex bool
}

var m3ScopeCases = []m3ScopeCase{
	{name: "no pending scope"},
	{name: "index not built yet", pending: &defaultViewScope{scopeType: "cluster", scopeValue: "nowhere"}, noIndex: true},
	{name: "cluster found (last)", pending: &defaultViewScope{scopeType: "cluster", scopeValue: "prod"}},
	{name: "cluster found (first)", pending: &defaultViewScope{scopeType: "cluster", scopeValue: "in-cluster"}},
	{name: "cluster missing", pending: &defaultViewScope{scopeType: "cluster", scopeValue: "nowhere"}},
	{name: "namespace found", pending: &defaultViewScope{scopeType: "namespace", scopeValue: "web"}},
	{name: "namespace missing", pending: &defaultViewScope{scopeType: "namespace", scopeValue: "prod"}},
	{name: "project found", pending: &defaultViewScope{scopeType: "project", scopeValue: "shop"}},
	{name: "project missing", pending: &defaultViewScope{scopeType: "project", scopeValue: "web"}},
	{name: "appset found", pending: &defaultViewScope{scopeType: "appset", scopeValue: "fleet"}},
	{name: "appset missing", pending: &defaultViewScope{scopeType: "appset", scopeValue: "shop"}},
	{name: "unknown scope type (not reachable from config)", pending: &defaultViewScope{scopeType: "team", scopeValue: "web"}},
}

func TestChar_M3_ValidateDefaultViewScope(t *testing.T) {
	idx := m3ScopeModel().state.Index
	var b strings.Builder
	fmt.Fprintf(&b, "index: clusters=%q namespaces=%q projects=%q appsets=%q\n",
		idx.Clusters, idx.Namespaces, idx.Projects, idx.ApplicationSets)
	for _, c := range m3ScopeCases {
		m := m3ScopeModel()
		m.pendingDefaultViewScope = c.pending
		if c.noIndex {
			m.state.Index = nil
		}
		before := charDump(m)
		m.validateDefaultViewScope()
		b.WriteString(m3Diff("== "+c.name, before, charDump(m)))
	}
	compareWithGolden(t, "char_m3_validate_default_view_scope", b.String())
}

// The pending scope survives a call without an index and is used by the next one.
func TestChar_M3_ValidateDefaultViewScopeWaitsForTheIndex(t *testing.T) {
	m := m3ScopeModel()
	index := m.state.Index
	m.state.Index = nil
	m.pendingDefaultViewScope = &defaultViewScope{scopeType: "project", scopeValue: "nowhere"}
	m.validateDefaultViewScope()
	m.state.Index = index
	m.validateDefaultViewScope()
	if m.pendingDefaultViewScope != nil || m.state.Modals.DefaultViewWarning == nil {
		t.Fatalf("second call did not validate: pending=%v warning=%v", m.pendingDefaultViewScope, m.state.Modals.DefaultViewWarning)
	}
	want := "Project \"nowhere\" from default_view not found.\nFalling back to default view."
	if *m.state.Modals.DefaultViewWarning != want {
		t.Fatalf("warning = %q, want %q", *m.state.Modals.DefaultViewWarning, want)
	}
}

// ---------------------------------------------------- validateAuthentication

type m3AuthCase struct {
	name   string
	status int    // canned answer for the user info route; 0 keeps the last one
	body   string // its body
	server string // "api" (the fake API), "closed" (a closed port) or "" (nil)
	mode   model.Mode
}

func m3AuthCases() []m3AuthCase {
	cases := []m3AuthCase{
		{name: "no server, core detected", mode: model.ModeCoreDetected},
		{name: "no server, loading", mode: model.ModeLoading},
		{name: "no server, auth required", mode: model.ModeAuthRequired},
		{name: "user info ok", server: "api", status: http.StatusOK, body: "{\"loggedIn\":true,\"username\":\"char-user\"}", mode: model.ModeLoading},
		{name: "user info ok, no username", server: "api", status: http.StatusOK, body: "{\"loggedIn\":true}", mode: model.ModeLoading},
		{name: "401", server: "api", status: http.StatusUnauthorized, body: "{\"error\":\"invalid session\",\"code\":16}", mode: model.ModeLoading},
		{name: "403 neutral text", server: "api", status: http.StatusForbidden, body: "{\"error\":\"permission denied\",\"code\":7}", mode: model.ModeLoading},
		{name: "400 neutral text", server: "api", status: http.StatusBadRequest, body: "{\"error\":\"boom\",\"code\":3}", mode: model.ModeLoading},
		{name: "closed port", server: "closed", mode: model.ModeLoading},
	}
	for _, s := range []string{"connection refused", "no such host", "network is unreachable", "timeout",
		"dial tcp", "tls:", "x509:", "certificate"} {
		cases = append(cases, m3AuthCase{name: "400 with " + s, server: "api", status: http.StatusBadRequest,
			body: fmt.Sprintf("{\"error\":\"upstream says %s here\",\"code\":3}", s), mode: model.ModeLoading})
	}
	return cases
}

// m3Requests returns the API requests after the first *seen, and moves *seen on.
func m3Requests(api *charAPILog, seen *int) string {
	reqs := api.Requests()
	var b strings.Builder
	for _, r := range reqs[*seen:] {
		fmt.Fprintf(&b, "%s %s\n", r.Method, r.Path)
	}
	*seen = len(reqs)
	if b.Len() == 0 {
		return "requests: none\n"
	}
	return "requests:\n" + charIndent(b.String())
}

func TestChar_M3_ValidateAuthentication(t *testing.T) {
	logs := m3Logs(t)
	srv, api := charAPI(t)
	closed := m3ClosedURL(t)
	r := strings.NewReplacer(srv.URL, "SERVER", closed, "CLOSED", strings.TrimPrefix(closed, "http://"), "CLOSED-HOST")
	seen := 0
	var b strings.Builder
	for i, c := range m3AuthCases() {
		if c.status != 0 {
			api.answer("GET /api/v1/session/userinfo", c.status, c.body)
		}
		m := NewModel(nil)
		m.switchEpoch = 3 + i
		m.state.Mode = c.mode
		switch c.server {
		case "api":
			m.state.Server = &model.Server{BaseURL: srv.URL, Token: "tok"}
		case "closed":
			m.state.Server = &model.Server{BaseURL: closed, Token: "tok"}
		}
		cmd := m.validateAuthentication()
		m3Scramble(m)
		fmt.Fprintf(&b, "== %s (epoch %d)\n", c.name, 3+i)
		b.WriteString(r.Replace(charCmd(t, cmd, true)) + "\n")
		b.WriteString(m3Requests(api, &seen))
		b.WriteString(logs.take(r))
	}
	compareWithGolden(t, "char_m3_validate_authentication", b.String())
}

// m3Scramble changes everything validateAuthentication reads, after its
// command was built: the command must use what it captured (ADR-0003).
func m3Scramble(m *Model) {
	m.switchEpoch += 100
	m.state.Server = &model.Server{BaseURL: "http://127.0.0.1:1", Token: "other"}
	m.state.Mode = model.ModeCoreDetected
}

// m3ClosedURL is the URL of a server that was closed: connecting to it fails.
func m3ClosedURL(t *testing.T) string {
	t.Helper()
	srv, _ := charAPI(t)
	url := srv.URL
	srv.Close()
	return url
}

// A result from before a context switch is dropped (ADR-0003).
func TestChar_M3_StaleAuthValidationResultIsDropped(t *testing.T) {
	m := s0Model()
	m.switchEpoch = 5
	m.state.Mode = model.ModeLoading
	got := charStep(t, m, model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, Username: "old", SwitchEpoch: 4})
	want := "== msg model.AuthValidationResultMsg\n" +
		"  msg.Mode = \"auth-required\"\n" +
		"  msg.Username = \"old\"\n" +
		"  msg.SwitchEpoch = 4\n" +
		"state: unchanged\n" +
		"cmd: nil\n"
	if got != want {
		t.Fatalf("stale result:\n%s\nwant:\n%s", got, want)
	}
}

// ------------------------------------------------------ performContextSwitch

var m3ArgoConfig = strings.Join([]string{
	"contexts:",
	"- name: prod", "  server: prod.example:443", "  user: prod-user",
	"- name: dev", "  server: dev.example", "  user: dev-user",
	"- name: pf", "  server: port-forward", "  user: pf-user",
	"- name: core", "  server: kubernetes", "  user: core-user",
	"- name: notoken", "  server: dev.example", "  user: ghost",
	"- name: nouser", "  server: dev.example", "  user: \"\"",
	"- name: noserver", "  server: \"\"", "  user: dev-user",
	"- name: noservercfg", "  server: unknown.example", "  user: dev-user",
	"servers:",
	"- server: prod.example:443", "  insecure: true",
	"- server: dev.example", "  plain-text: true", "  grpc-web-root-path: /argo",
	"- server: port-forward", "  core: true",
	"- server: kubernetes", "  core: true",
	"users:",
	"- name: prod-user", "  auth-token: prod-token",
	"- name: dev-user", "  auth-token: dev-token",
	"current-context: prod",
	"",
}, "\n")

// m3WriteFile writes content to path and returns the path.
func m3WriteFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type m3SwitchCase struct {
	current, target, file string
}

var m3SwitchCases = []m3SwitchCase{
	{current: "prod", target: "prod", file: "missing.yaml"},
	{current: "", target: "", file: "missing.yaml"},
	{current: "prod", target: "dev", file: "missing.yaml"},
	{current: "prod", target: "dev", file: "broken.yaml"},
	{current: "prod", target: "pf", file: "config.yaml"},
	{current: "prod", target: "core", file: "config.yaml"},
	{current: "prod", target: "ghost", file: "config.yaml"},
	{current: "prod", target: "notoken", file: "config.yaml"},
	{current: "prod", target: "nouser", file: "config.yaml"},
	{current: "prod", target: "noserver", file: "config.yaml"},
	{current: "prod", target: "noservercfg", file: "config.yaml"},
	{current: "prod", target: "dev", file: "config.yaml"},
	{current: "dev", target: "prod", file: "config.yaml"},
	{current: "", target: "prod", file: "config.yaml"},
}

func TestChar_M3_PerformContextSwitch(t *testing.T) {
	dir := t.TempDir()
	m3WriteFile(t, filepath.Join(dir, "config.yaml"), m3ArgoConfig)
	m3WriteFile(t, filepath.Join(dir, "broken.yaml"), "contexts: [\n")
	r := strings.NewReplacer(dir, "TMP")
	var b strings.Builder
	for _, c := range m3SwitchCases {
		m := NewModel(nil)
		m.argoConfigPath = filepath.Join(dir, c.file)
		m.currentContextName = c.current
		before := charDump(m)
		cmd := m.performContextSwitch(c.target)
		fmt.Fprintf(&b, "== from %q to %q, %s\n", c.current, c.target, c.file)
		b.WriteString(m3Diff("state", before, charDump(m)))
		m.argoConfigPath = filepath.Join(dir, "config.yaml")
		m.currentContextName = c.target + "-moved"
		b.WriteString(r.Replace(charCmd(t, cmd, true)) + "\n")
	}
	compareWithGolden(t, "char_m3_perform_context_switch", b.String())
}

// The config path and the current context are read when the command is
// built; the file itself is read when it runs (tokens may have changed).
func TestChar_M3_PerformContextSwitchReadsTheFileWhenRun(t *testing.T) {
	dir := t.TempDir()
	path := m3WriteFile(t, filepath.Join(dir, "config.yaml"), m3ArgoConfig)
	m := NewModel(nil)
	m.argoConfigPath = path
	m.currentContextName = "prod"
	cmd := m.performContextSwitch("dev")
	m.argoConfigPath = filepath.Join(dir, "missing.yaml")
	m.currentContextName = "dev"
	m3WriteFile(t, path, strings.Replace(m3ArgoConfig, "auth-token: dev-token", "auth-token: fresh-token", 1))
	msg, ok := cmd().(model.ContextSwitchResultMsg)
	if !ok || msg.Error != nil || msg.Server == nil {
		t.Fatalf("result = %#v", msg)
	}
	if msg.Server.Token != "fresh-token" || msg.ContextName != "dev" {
		t.Fatalf("token %q context %q, want fresh-token and dev", msg.Server.Token, msg.ContextName)
	}
}

// ------------------------------------------------- handleContextSwitchResult

// m3SwitchModel is a model in the middle of a session: a program, a
// terminal size, a server, an epoch, the delta tip offered, apps, a scope and
// 2 tree watchers. It has no app watch (PR 300 changes that path).
func m3SwitchModel(calls *[]string) *Model {
	m := s0Model()
	m.program = &tea.Program{}
	m.state.Terminal.Cols = 123
	m.state.Terminal.Rows = 45
	m.argoConfigPath = "/cfg/argocd/config"
	m.currentContextName = "old"
	m.state.Server = &model.Server{BaseURL: "https://old.example", Token: "old-token"}
	m.state.ContextNames = []string{"new", "old"}
	m.switchEpoch = 6
	m.deltaHintOffered = true
	m.state.Mode = model.ModeTheme
	m.state.Navigation.View = model.ViewClusters
	m.state.Navigation.SelectedIdx = 3
	m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"shop"})
	m.state.APIVersion = "v2.12.0"
	m.treeWatchCleanups = []func(){
		func() { *calls = append(*calls, "tree watcher 1 stopped") },
		func() { *calls = append(*calls, "tree watcher 2 stopped") },
	}
	return m
}

func TestChar_M3_HandleContextSwitchResultFailure(t *testing.T) {
	logs := m3Logs(t)
	var calls []string
	m := m3SwitchModel(&calls)
	before := charDump(m)
	next, cmd := m.handleContextSwitchResult(model.ContextSwitchResultMsg{Error: errors.New("context \"x\" not found")})
	var b strings.Builder
	if next != tea.Model(m) {
		b.WriteString("model: replaced\n")
	}
	b.WriteString(m3Diff("state", before, charDump(m)))
	b.WriteString("cmd: " + charCmd(t, cmd, true) + "\n")
	fmt.Fprintf(&b, "calls: %q\n", calls)
	b.WriteString(logs.take(strings.NewReplacer()))
	compareWithGolden(t, "char_m3_context_switch_failure", b.String())
}

func TestChar_M3_HandleContextSwitchResultSuccess(t *testing.T) {
	m3Theme(t)
	logs := m3Logs(t)
	srv, api := charAPI(t)
	r := strings.NewReplacer(srv.URL, "SERVER")
	var calls []string
	m := m3SwitchModel(&calls)
	applyTheme(theme.FromName("dracula"))
	oldDone, before := m.treeStreamDone, charDump(m)
	msg := model.ContextSwitchResultMsg{Server: &model.Server{BaseURL: srv.URL, Token: "new-token"},
		ContextName: "new", ContextNames: []string{"a", "new", "z"}}
	next, cmd := m.handleContextSwitchResult(msg)
	newM, ok := next.(*Model)
	if !ok || newM == m {
		t.Fatalf("handleContextSwitchResult returned %T (same model: %t)", next, newM == m)
	}
	m3Switch{old: m, newM: newM, msg: msg, oldDone: oldDone}.check(t)
	var b strings.Builder
	b.WriteString(m3Diff("old model", before, charDump(m)))
	fmt.Fprintf(&b, "calls: %q\n", calls)
	b.WriteString(r.Replace(m3Diff("new model, against NewModel(old config)", charDump(NewModel(m.config)), charDump(newM))))
	b.WriteString(logs.take(r))
	b.WriteString(r.Replace("cmd: "+charCmd(t, cmd, true)) + "\n")
	seen := 0
	b.WriteString(m3Requests(api, &seen))
	b.WriteString(logs.take(r))
	compareWithGolden(t, "char_m3_context_switch_success", b.String())
}

// m3Switch is one context switch: the model before, the model after, the
// result message and the old model's tree stream done channel.
type m3Switch struct {
	old, newM *Model
	msg       model.ContextSwitchResultMsg
	oldDone   chan struct{}
}

// check checks what the dump cannot show: the old tree stream is closed,
// the new tree view uses the current theme, and pointers cross over.
func (s m3Switch) check(t *testing.T) {
	t.Helper()
	if !reflect.DeepEqual(m3TreePalette(s.newM), currentPalette) {
		t.Errorf("the new tree view does not use the current theme")
	}
	if reflect.DeepEqual(m3TreePalette(NewModel(s.old.config)), currentPalette) {
		t.Fatalf("the theme check cannot tell a fresh tree view from a themed one")
	}
	select {
	case <-s.oldDone:
	default:
		t.Errorf("the old tree stream done channel is still open")
	}
	s.checkTransfers(t)
}

// checkTransfers checks the pointers that cross into the new model, which
// the dump prints by value only.
func (s m3Switch) checkTransfers(t *testing.T) {
	t.Helper()
	old, newM, msg := s.old, s.newM, s.msg
	if newM.program != old.program {
		t.Errorf("program pointer not carried over")
	}
	if newM.config != old.config {
		t.Errorf("config pointer not carried over")
	}
	if newM.state.Server != msg.Server {
		t.Errorf("server is not the result's pointer")
	}
	if len(newM.state.ContextNames) == 0 || &newM.state.ContextNames[0] != &msg.ContextNames[0] {
		t.Errorf("context names are not the result's slice")
	}
	if newM.state == old.state || newM.treeView == old.treeView {
		t.Errorf("new model shares state or tree view with the old one")
	}
}

// m3TreePalette reads the palette the model's tree view draws with.
func m3TreePalette(m *Model) theme.Palette {
	f := reflect.ValueOf(m.treeView).Elem().FieldByName("palette")
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface().(theme.Palette)
}

// ------------------------------------------------------ getNavigatorContext

// m3NavModel is a model in the apps view with the standard apps at 100x30.
func m3NavModel() *Model {
	return s0Model()
}

// m3NavigatorName names which of the model's navigators n is.
func m3NavigatorName(m *Model, n *listnav.ListNavigator) string {
	switch {
	case n == nil:
		return "nil"
	case n == m.listNav:
		return "listNav"
	case n == m.treeNav:
		return "treeNav"
	case n == m.themeNav:
		return "themeNav"
	case n == m.rollbackNav:
		return "rollbackNav"
	}
	return "another navigator"
}

// m3OffsetName names the field a direct offset points at.
func m3OffsetName(m *Model, p *int) string {
	switch {
	case p == nil:
		return "nil"
	case m.state.Diff != nil && p == &m.state.Diff.Offset:
		return "state.Diff.Offset"
	}
	return "another int"
}

// m3NilOrSet prints whether a func value is nil.
func m3NilOrSet(v any) string {
	if v == nil || reflect.ValueOf(v).IsNil() {
		return "nil"
	}
	return "set"
}

// m3DescribeNav prints a navigator context: which navigator and offset it
// uses, the item count, and which callbacks it has.
func m3DescribeNav(m *Model, ctx *NavigatorContext) string {
	var b strings.Builder
	fmt.Fprintf(&b, "context: supports=%t navigator=%s directOffset=%s\n", ctx.SupportsNavigation,
		m3NavigatorName(m, ctx.Navigator), m3OffsetName(m, ctx.DirectOffset))
	items := "nil"
	if ctx.GetItemCount != nil {
		items = fmt.Sprint(ctx.GetItemCount())
	}
	fmt.Fprintf(&b, "  items=%s viewport=%s pageSize=%s maxOffset=%s onNavigate=%s afterNavigate=%s\n", items,
		m3NilOrSet(ctx.GetViewportHeight), m3NilOrSet(ctx.PageSize), m3NilOrSet(ctx.MaxOffset),
		m3NilOrSet(ctx.OnNavigate), m3NilOrSet(ctx.AfterNavigate))
	return b.String()
}

// m3PaletteName names the preset theme the package styles hold now.
func m3PaletteName() string {
	if reflect.DeepEqual(currentPalette, theme.Default()) {
		return "default"
	}
	for _, name := range theme.Names() {
		if reflect.DeepEqual(currentPalette, theme.FromName(name)) {
			return name
		}
	}
	return "custom"
}

// m3Probe calls the context's callbacks, unchanged then changed, after
// moving its navigator to row 1, and records what each call did.
func m3Probe(t *testing.T, m *Model, ctx *NavigatorContext) string {
	t.Helper()
	var b strings.Builder
	if ctx.Navigator != nil {
		ctx.Navigator.SetItemCount(ctx.GetItemCount())
		ctx.Navigator.SetCursor(1)
	}
	for _, changed := range []bool{false, true} {
		if ctx.OnNavigate != nil {
			b.WriteString(m3Observe(m, fmt.Sprintf("OnNavigate(%t)", changed), func() { ctx.OnNavigate(changed) }))
		}
		if ctx.AfterNavigate != nil {
			var cmd tea.Cmd
			b.WriteString(m3Observe(m, fmt.Sprintf("AfterNavigate(%t)", changed), func() { cmd = ctx.AfterNavigate(changed) }))
			fmt.Fprintf(&b, "  cmd: %s\n", charCmd(t, cmd, false))
		}
	}
	return b.String()
}

// m3Observe runs call and returns the state diff it made, and the theme
// change when it previewed another theme.
func m3Observe(m *Model, label string, call func()) string {
	before, palette := charDump(m), m3PaletteName()
	call()
	out := m3Diff(label, before, charDump(m))
	if p := m3PaletteName(); p != palette {
		out += fmt.Sprintf("  palette: %s -> %s\n", palette, p)
	}
	return out
}

type m3NavCase struct {
	name     string
	setup    func(m *Model)
	viewport func(m *Model) int // the sizing function the context must use
	grow     func(m *Model)     // changes the item count after the context was built
}

func m3RollbackState(mode string) *model.RollbackState {
	return &model.RollbackState{AppName: "web", AppNamespace: charStr("team-a"), Mode: mode,
		SelectedIdx: 2, DetailOffset: 4, Notice: "stale", LoadSeq: 7,
		Rows: []model.RollbackRow{{ID: 3, Revision: "c3"}, {ID: 2, Revision: "b2"}, {ID: 1, Revision: "a1"}}}
}

var m3NavCases = []m3NavCase{
	{name: "theme, options not loaded", setup: func(m *Model) { m.state.Mode = model.ModeTheme },
		viewport: (*Model).themePageSize,
		grow:     func(m *Model) { m.themeOptions = append(m.themeOptions, themeOption{Name: "extra"}) }},
	{name: "theme, 3 options loaded", setup: func(m *Model) {
		m.state.Mode = model.ModeTheme
		m.themeOptions = buildThemeOptions()[:3]
	}, viewport: (*Model).themePageSize, grow: func(m *Model) { m.themeOptions = m.themeOptions[:2] }},
	{name: "rollback, no session", setup: func(m *Model) { m.state.Mode = model.ModeRollback }},
	{name: "rollback, loading", setup: func(m *Model) {
		m.state.Mode = model.ModeRollback
		m.state.Rollback = m3RollbackState("list")
		m.state.Rollback.Loading = true
	}},
	{name: "rollback, confirm", setup: func(m *Model) {
		m.state.Mode = model.ModeRollback
		m.state.Rollback = m3RollbackState("confirm")
	}},
	{name: "rollback, list with a stale navigator", setup: func(m *Model) {
		m.state.Mode = model.ModeRollback
		m.state.Rollback = m3RollbackState("list")
	}, viewport: (*Model).rollbackPageSize,
		grow: func(m *Model) { m.state.Rollback.Rows = append(m.state.Rollback.Rows, model.RollbackRow{ID: 0}) }},
	{name: "diff, no diff loaded", setup: func(m *Model) { m.state.Mode = model.ModeDiff }},
	{name: "diff, loaded", setup: func(m *Model) {
		m.state.Mode = model.ModeDiff
		m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b"}, Offset: 5}
	}},
	{name: "normal, tree view", setup: func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.treeNav.SetItemCount(5)
		m.treeNav.SetCursor(3)
	}, viewport: (*Model).treeViewportHeight},
	{name: "normal, apps view", viewport: (*Model).listViewportHeight,
		grow: func(m *Model) { m.state.Apps = m.state.Apps[:3] }},
	{name: "normal, clusters view", setup: func(m *Model) { m.state.Navigation.View = model.ViewClusters },
		viewport: (*Model).listViewportHeight},
	{name: "search", setup: func(m *Model) { m.state.Mode = model.ModeSearch }},
	{name: "command", setup: func(m *Model) { m.state.Mode = model.ModeCommand }},
	{name: "confirm sync", setup: func(m *Model) { m.state.Mode = model.ModeConfirmSync }},
	{name: "loading", setup: func(m *Model) { m.state.Mode = model.ModeLoading }},
}

func TestChar_M3_GetNavigatorContext(t *testing.T) {
	m3Theme(t)
	var b strings.Builder
	for _, c := range m3NavCases {
		m := m3NavModel()
		if c.setup != nil {
			c.setup(m)
		}
		before := charDump(m)
		ctx := m.getNavigatorContext()
		b.WriteString("== " + c.name + "\n")
		b.WriteString(m3Diff("get", before, charDump(m)))
		b.WriteString(m3DescribeNav(m, ctx))
		m3NavRun{c: c, m: m, ctx: ctx}.checkSizing(t)
		if c.grow != nil {
			c.grow(m)
			fmt.Fprintf(&b, "  items after a change=%d\n", ctx.GetItemCount())
		}
		b.WriteString(m3Probe(t, m, ctx))
		applyTheme(theme.Default())
	}
	compareWithGolden(t, "char_m3_navigator_context", b.String())
}

// m3NavRun is one navigator context case: the case, its model and the
// context the model returned.
type m3NavRun struct {
	c   m3NavCase
	m   *Model
	ctx *NavigatorContext
}

// checkSizing checks the context sizes pages with the case's function and,
// for a direct offset, with the diff page size and no cap.
func (r m3NavRun) checkSizing(t *testing.T) {
	t.Helper()
	c, m, ctx := r.c, r.m, r.ctx
	if c.viewport != nil && ctx.GetViewportHeight() != c.viewport(m) {
		t.Errorf("%s: viewport height %d, want %d", c.name, ctx.GetViewportHeight(), c.viewport(m))
	}
	if ctx.DirectOffset != nil && (ctx.PageSize() != m.diffPageSize() || ctx.MaxOffset != nil) {
		t.Errorf("%s: page size %d (want %d), max offset set: %t", c.name, ctx.PageSize(), m.diffPageSize(), ctx.MaxOffset != nil)
	}
}

// -------------------------------------------------------- executeNavigation

// m3Recorder counts the calls a fake navigator context gets.
type m3Recorder struct {
	items, viewport int
	calls           []string
}

// m3Marker is the message of the command a fake AfterNavigate returns.
type m3Marker struct{ changed bool }

func m3FakeContext(nav *listnav.ListNavigator, rec *m3Recorder) *NavigatorContext {
	return &NavigatorContext{
		Navigator:         nav,
		GetItemCount:      func() int { rec.items++; return 10 },
		GetViewportHeight: func() int { rec.viewport++; return 4 },
		OnNavigate:        func(changed bool) { rec.calls = append(rec.calls, fmt.Sprintf("on(%t)", changed)) },
		AfterNavigate: func(changed bool) tea.Cmd {
			rec.calls = append(rec.calls, fmt.Sprintf("after(%t)", changed))
			return func() tea.Msg { return m3Marker{changed: changed} }
		},
		SupportsNavigation: true,
	}
}

// m3FarFuture is a stored g time that reads as "just now" (PLAN 8.3).
const m3FarFuture = int64(1) << 62

type m3ExecCase struct {
	key   string
	from  int
	lastG int64 // LastGPressed before the key; -1 means 10 s ago
	edit  func(ctx *NavigatorContext)
}

var m3ExecCases = []m3ExecCase{
	{key: "up", from: 3}, {key: "k", from: 3}, {key: "up", from: 0},
	{key: "down", from: 3}, {key: "j", from: 3}, {key: "j", from: 9},
	{key: "pgup", from: 8}, {key: "pgup", from: 0}, {key: "pgdown", from: 2}, {key: "pgdown", from: 9},
	{key: "G", from: 2}, {key: "G", from: 9},
	{key: "g", from: 7, lastG: 0}, {key: "g", from: 7, lastG: 1}, {key: "g", from: 7, lastG: -1},
	{key: "g", from: 7, lastG: m3FarFuture}, {key: "g", from: 0, lastG: m3FarFuture},
	{key: "x", from: 3}, {key: "enter", from: 3, lastG: m3FarFuture},
	{key: "j", from: 3, edit: func(ctx *NavigatorContext) { ctx.OnNavigate = nil }},
	{key: "j", from: 3, edit: func(ctx *NavigatorContext) { ctx.AfterNavigate = nil }},
	{key: "j", from: 3, edit: func(ctx *NavigatorContext) { ctx.OnNavigate, ctx.AfterNavigate = nil, nil }},
	{key: "j", from: 3, edit: func(ctx *NavigatorContext) { ctx.SupportsNavigation = false }},
	{key: "g", from: 3, lastG: m3FarFuture, edit: func(ctx *NavigatorContext) { ctx.SupportsNavigation = false }},
}

func (c m3ExecCase) label() string {
	var extra string
	switch {
	case c.lastG == -1:
		extra = " lastG=10s-ago"
	case c.lastG == m3FarFuture:
		extra = " lastG=far-future"
	case c.key == "g":
		extra = fmt.Sprintf(" lastG=%d", c.lastG)
	}
	return fmt.Sprintf("key %q from %d%s", c.key, c.from, extra)
}

// m3LastG prints a stored g time: 0, unchanged, the time of the key, or the value.
func m3LastG(got, before, start int64) string {
	switch {
	case got == 0:
		return "0"
	case got == before:
		return "unchanged"
	case got >= start && got <= time.Now().UnixMilli():
		return "now"
	}
	return fmt.Sprint(got)
}

// m3EditName says which change a case made to the fake context.
func m3EditName(ctx *NavigatorContext) string {
	var parts []string
	if !ctx.SupportsNavigation {
		parts = append(parts, "unsupported")
	}
	if ctx.OnNavigate == nil {
		parts = append(parts, "no OnNavigate")
	}
	if ctx.AfterNavigate == nil {
		parts = append(parts, "no AfterNavigate")
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// m3ExecuteCase runs one key through executeNavigation on a fake context.
func m3ExecuteCase(t *testing.T, c m3ExecCase) string {
	t.Helper()
	m := m3NavModel()
	rec := &m3Recorder{}
	nav := listnav.New()
	nav.SetItemCount(10)
	nav.SetViewportHeight(4)
	nav.SetCursor(c.from)
	ctx := m3FakeContext(nav, rec)
	if c.edit != nil {
		c.edit(ctx)
	}
	m.state.Navigation.LastGPressed = c.lastG
	if c.lastG == -1 {
		m.state.Navigation.LastGPressed = time.Now().UnixMilli() - 10_000
	}
	before, start := m.state.Navigation.LastGPressed, time.Now().UnixMilli()
	next, cmd := m.executeNavigation(ctx, charKey(c.key))
	if next != tea.Model(m) {
		t.Errorf("%s: executeNavigation returned another model", c.label())
	}
	result := "nil"
	if cmd != nil {
		result = fmt.Sprintf("%+v", cmd())
	}
	return fmt.Sprintf("== %s%s\n  cursor=%d scroll=%d itemCalls=%d viewportCalls=%d calls=%q cmd=%s lastG=%s\n",
		c.label(), m3EditName(ctx), nav.Cursor(), nav.ScrollOffset(), rec.items, rec.viewport, rec.calls, result,
		m3LastG(m.state.Navigation.LastGPressed, before, start))
}

func TestChar_M3_ExecuteNavigation(t *testing.T) {
	var b strings.Builder
	for _, c := range m3ExecCases {
		b.WriteString(m3ExecuteCase(t, c))
	}
	compareWithGolden(t, "char_m3_execute_navigation", b.String())
}

// A direct offset context (the diff view) goes to the offset code: the
// navigator and the list callbacks are never touched.
func TestChar_M3_ExecuteNavigationDirectOffset(t *testing.T) {
	m := m3NavModel()
	rec := &m3Recorder{}
	offset := 3
	ctx := m3FakeContext(nil, rec)
	ctx.DirectOffset = &offset
	ctx.PageSize = func() int { return 5 }
	var b strings.Builder
	for _, key := range []string{"j", "pgdown", "k"} {
		next, cmd := m.executeNavigation(ctx, charKey(key))
		fmt.Fprintf(&b, "%s: offset=%d same=%t cmd=%s calls=%q items=%d viewport=%d\n", key, offset,
			next == tea.Model(m), m3NilOrSet(cmd), rec.calls, rec.items, rec.viewport)
	}
	want := "j: offset=4 same=true cmd=nil calls=[] items=0 viewport=0\n" +
		"pgdown: offset=9 same=true cmd=nil calls=[] items=0 viewport=0\n" +
		"k: offset=8 same=true cmd=nil calls=[] items=0 viewport=0\n"
	if b.String() != want {
		t.Fatalf("direct offset:\n%s\nwant:\n%s", b.String(), want)
	}
}

// Key transcripts through handleKeyMsg for the modes the router serves
// (the rollback pane's keys are in the S0 sample).
func TestChar_M3_NavigationKeys(t *testing.T) {
	m3Theme(t)
	var b strings.Builder
	b.WriteString("=== apps view\n")
	m := m3NavModel()
	for _, key := range []string{"j", "j", "G", "k", "pgup", "pgdown", "g"} {
		b.WriteString(charKeyStep(t, m, key))
	}
	m.state.Navigation.LastGPressed = m3FarFuture
	b.WriteString(charKeyStep(t, m, "g"))
	b.WriteString("=== theme picker\n")
	m = m3NavModel()
	m.state.Mode = model.ModeTheme
	m.themeOptions = buildThemeOptions()[:4]
	for _, key := range []string{"j", "j", "k"} {
		b.WriteString(charKeyStep(t, m, key))
		fmt.Fprintf(&b, "palette: %s\n", m3PaletteName())
	}
	b.WriteString("=== diff view\n")
	m = m3NavModel()
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "web", Content: []string{"a", "b", "c"}}
	for _, key := range []string{"j", "pgdown", "k"} {
		b.WriteString(charKeyStep(t, m, key))
	}
	compareWithGolden(t, "char_m3_navigation_keys", b.String())
}
