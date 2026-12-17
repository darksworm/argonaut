package main

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

// s0Model is a fresh model with the standard fixture in the apps view.
func s0Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

// s0Scenario touches every field that reads the clock: gg, esc, an API
// error, a structured error, an update check and a render.
func s0Scenario(t *testing.T, m *Model) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(charStep(t, m, model.SetSearchQueryMsg{Query: "web"}))
	for _, key := range []string{"j", "g", "g", "G", "esc", "/", "w", "e", "enter"} {
		b.WriteString(charKeyStep(t, m, key))
	}
	for _, msg := range s0ClockMessages() {
		b.WriteString(charStep(t, m, msg))
	}
	m.View()
	return b.String() + charDump(m)
}

func s0ClockMessages() []tea.Msg {
	return []tea.Msg{
		model.ApiErrorMsg{Message: "boom", StatusCode: 500},
		model.StructuredErrorMsg{Error: apperrors.New(apperrors.ErrorNetwork, "NET", "down"), AutoHide: true},
		model.UpdateCheckCompletedMsg{UpdateInfo: &model.UpdateInfo{Available: true, LatestVersion: "v9", LastChecked: time.Now()}},
	}
}

func TestChar_S0_DumpIsDeterministic(t *testing.T) {
	first := s0Scenario(t, s0Model())
	time.Sleep(3 * time.Millisecond)
	second := s0Scenario(t, s0Model())
	if first != second {
		t.Fatalf("2 identical runs differ; mask the field in charVolatile:\n%s", charDiff(first, second))
	}
}

// s0Mutation changes one field of a model by plain assignment.
type s0Mutation struct {
	path   string
	mutate func(m *Model)
}

var s0Mutations = []s0Mutation{
	{"state.Mode", func(m *Model) { m.state.Mode = model.ModeSearch }},
	{"state.Terminal.Cols", func(m *Model) { m.state.Terminal.Cols++ }},
	{"state.Navigation.SelectedIdx", func(m *Model) { m.state.Navigation.SelectedIdx = 2 }},
	{"state.Apps[0].AppNamespace", func(m *Model) { *m.state.Apps[0].AppNamespace = "team-z" }},
	{"state.Apps[3].Health", func(m *Model) { m.state.Apps[3].Health = "Healthy" }},
	{"state.Apps.len", func(m *Model) { m.state.Apps = m.state.Apps[:3] }},
	{"state.Selections.ScopeClusters[\"prod\"]", func(m *Model) { m.state.Selections.ScopeClusters["prod"] = true }},
	{"syncPolicyAppliedSeq[{name: \"web\", namespace: \"team-b\"}]", func(m *Model) {
		m.syncPolicyAppliedSeq = map[syncPolicyAppKey]int{{name: "web", namespace: "team-b"}: 3}
	}},
	{"switchEpoch", func(m *Model) { m.switchEpoch++ }},
	{"inPager", func(m *Model) { m.inPager = true }},
	{"watchChan", func(m *Model) { m.watchChan = make(chan services.ArgoApiEvent) }},
	{"appWatchCleanup", func(m *Model) { m.appWatchCleanup = func() {} }},
	{"inputComponents.searchInput", func(m *Model) { m.inputComponents.searchInput.SetValue("x") }},
	{"err", func(m *Model) { m.err = errors.New("boom") }},
	{"state.Server", func(m *Model) { m.state.Server = &model.Server{BaseURL: "https://argo.example"} }},
	{"state.Rollback.Rows[0].DeployedAt", func(m *Model) { *m.state.Rollback.Rows[0].DeployedAt = time.Unix(7, 0) }},
	{"state.Rollback.ConfirmSelected", func(m *Model) { m.state.Rollback.ConfirmSelected = 1 }},
	{"k9sContextOptions", func(m *Model) { m.k9sContextOptions = []string{} }},
	{"state.Modals.RollbackAppName", func(m *Model) { m.state.Modals.RollbackAppName = charStr("web") }},
	{"watchStreamEnded", func(m *Model) { m.watchStreamEnded.Store(true) }},
	{"rollbackNav.cursor", func(m *Model) { m.rollbackNav.SetCursor(1) }},
	{"treeView.selIdx", func(m *Model) { m.treeView.SetSelectedIndex(1) }},
}

// s0SensitivityModel holds a value in each field that s0Mutations changes.
func s0SensitivityModel() *Model {
	m := s0Model()
	deployed := time.Unix(5, 0)
	m.state.Rollback = &model.RollbackState{AppName: "web", Mode: "confirm",
		Rows: []model.RollbackRow{{ID: 1, DeployedAt: &deployed}, {ID: 2}}}
	m.watchStreamEnded = new(atomic.Bool)
	m.rollbackNav.SetItemCount(2)
	return m
}

func TestChar_S0_DumpIsSensitive(t *testing.T) {
	if len(s0Mutations) < 20 {
		t.Fatalf("only %d mutations; the self-test samples at least 20 fields", len(s0Mutations))
	}
	for _, mu := range s0Mutations {
		t.Run(mu.path, func(t *testing.T) {
			m := s0SensitivityModel()
			before := charDump(m)
			mu.mutate(m)
			diff := charDiff(before, charDump(m))
			if !strings.Contains(diff, " "+mu.path) {
				t.Fatalf("changing %s did not show in the dump; diff:\n%s", mu.path, diff)
			}
		})
	}
}

func TestChar_S0_VolatileFieldsAreMasked(t *testing.T) {
	m := s0Model()
	now := time.Now()
	m.state.Navigation = model.NavigationState{LastEscPressed: 1, LastGPressed: 1, LastZPressed: 1}
	m.state.SaveNavigationState()
	m.state.CurrentError = &model.ApiError{Timestamp: 1}
	m.state.ErrorState = &model.ErrorState{Current: apperrors.New(apperrors.ErrorNetwork, "NET", "down"), AutoHideAt: &now}
	m.state.UI.UpdateInfo = &model.UpdateInfo{LastChecked: now, NotificationShownAt: &now}
	m.deltaHintShownAt = now
	m.renderCount = 9
	w := newCharWalker()
	w.walk("", reflect.ValueOf(m).Elem())
	for _, field := range charVolatile {
		if !w.masked[field] {
			t.Errorf("charVolatile entry %s matches no field of the model", field)
		}
	}
	dump := strings.Join(w.lines, "\n") + "\n"
	for _, want := range []string{"state.Navigation.LastEscPressed = <set>\n", "state.Navigation.LastGPressed = <set>\n",
		"state.Navigation.LastZPressed = <set>\n", "state.SavedNavigation[0].LastGPressed = <set>\n",
		"state.CurrentError.Timestamp = <set>\n", "state.ErrorState.Current.Timestamp = <set>\n",
		"state.ErrorState.AutoHideAt = <set>\n", "state.UI.UpdateInfo.LastChecked = <set>\n",
		"state.UI.UpdateInfo.NotificationShownAt = <set>\n", "deltaHintShownAt = <set>\n", "renderCount = <set>\n"} {
		if !strings.Contains(dump, want) {
			t.Errorf("dump has no line %q", strings.TrimSpace(want))
		}
	}
}

func TestChar_S0_DumpPrintsDependencyTypesByName(t *testing.T) {
	m := s0Model()
	m.inputComponents.commandInput.SetValue("sync web")
	m.err = errors.New("boom")
	dump := charDump(m)
	for _, want := range []string{
		"spinner = spinner.Model\n",
		"appsTable = table.Model\n",
		"updateService.httpClient = set *http.Client\n",
		"inputComponents.commandInput = textinput.Model value=\"sync web\" focused=false pos=8\n",
		"now = set\n",
		"program = nil\n",
		"err = error(*errors.errorString) \"boom\"\n",
	} {
		if !strings.Contains(dump, want) {
			t.Errorf("dump has no line %q", strings.TrimSpace(want))
		}
	}
	if strings.Contains(dump, "\nspinner.") {
		t.Error("the dump walks into spinner.Model, a bubbles type")
	}
}

func TestChar_S0_DiffSkipsZeroFieldsInsideNewAndGoneValues(t *testing.T) {
	m := s0Model()
	empty := charDump(m)
	m.state.Rollback = &model.RollbackState{AppName: "web", Rows: []model.RollbackRow{{ID: 4}}}
	m.k9sContextOptions = []string{"", "prod"}
	full := charDump(m)
	wantIn := "~ state.Rollback: nil -> &model.RollbackState\n" +
		"- k9sContextOptions = nil\n" +
		"+ state.Rollback.AppName = \"web\"\n" +
		"+ state.Rollback.Rows.len = 1\n" +
		"+ state.Rollback.Rows[0].ID = 4\n" +
		"+ k9sContextOptions.len = 2\n" +
		"+ k9sContextOptions[0] = \"\"\n" +
		"+ k9sContextOptions[1] = \"prod\""
	if got := charDiff(empty, full); got != wantIn {
		t.Errorf("value appears:\n%s\nwant:\n%s", got, wantIn)
	}
	wantOut := "~ state.Rollback: &model.RollbackState -> nil\n" +
		"+ k9sContextOptions = nil"
	if got := charDiff(full, empty); got != wantOut {
		t.Errorf("value goes:\n%s\nwant:\n%s", got, wantOut)
	}
}

func TestChar_S0_DumpFollowsPointersOnce(t *testing.T) {
	m := s0Model()
	app := &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
	m.state.Navigation.TreeApp = app
	m.state.UI.TreeApp = app
	dump := charDump(m)
	if !strings.Contains(dump, "state.Navigation.TreeApp.Name = \"web\"\n") {
		t.Errorf("first reference is not walked:\n%s", dump)
	}
	if !strings.Contains(dump, "state.UI.TreeApp = &state.Navigation.TreeApp\n") {
		t.Errorf("second reference does not point back to the first")
	}
}

func TestChar_S0_StepShowsMessageDiffAndCommand(t *testing.T) {
	m := s0Model()
	got := charStep(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	want := "== msg tea.WindowSizeMsg 120x40\n" +
		"state:\n" +
		"  ~ state.Terminal.Rows: 30 -> 40\n" +
		"  ~ state.Terminal.Cols: 100 -> 120\n" +
		"  ~ treeView.width: 0 -> 114\n" +
		"  ~ treeView.height: 0 -> 40\n" +
		"cmd: nil\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestChar_S0_ExecStepRunsTheCommand(t *testing.T) {
	m := s0Model()
	m.ready = false
	got := charExecStep(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	want := "== msg tea.WindowSizeMsg 100x30\n" +
		"state:\n" +
		"  ~ ready: false -> true\n" +
		"  ~ treeView.width: 0 -> 94\n" +
		"  ~ treeView.height: 0 -> 30\n" +
		"cmd: ran\n" +
		"  msg model.StatusChangeMsg\n" +
		"    msg.Status = \"Ready\"\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestChar_S0_BlockNotesAReplacedModel(t *testing.T) {
	m := s0Model()
	r := charStepResult{head: "== test\n", before: charDump(m), m: m, next: s0Model()}
	got := charBlock(t, r, "nil")
	if !strings.Contains(got, "model: replaced by *main.Model\n") || !strings.Contains(got, "state: unchanged\n") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestChar_S0_CmdFlattensBatchesAndSequences(t *testing.T) {
	status := func(s string) tea.Cmd { return func() tea.Msg { return model.StatusChangeMsg{Status: s} } }
	if got := charCmd(t, nil, true); got != "nil" {
		t.Errorf("nil cmd: got %q", got)
	}
	if got := charCmd(t, status("a"), false); got != "set" {
		t.Errorf("cmd without exec: got %q", got)
	}
	got := charCmd(t, tea.Batch(status("a"), tea.Sequence(status("b"), status("c")), func() tea.Msg { return nil }), true)
	want := "ran\n" +
		"  -> tea.BatchMsg of 3\n" +
		"  msg model.StatusChangeMsg\n    msg.Status = \"a\"\n" +
		"  -> tea.sequenceMsg of 2\n" +
		"  msg model.StatusChangeMsg\n    msg.Status = \"b\"\n" +
		"  msg model.StatusChangeMsg\n    msg.Status = \"c\"\n" +
		"  msg <nil>"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Every key name a handler in cmd/app compares with must come out of
// charKey, so a new key in a handler needs no change here.
func TestChar_S0_KeyBuildsEveryHandlerName(t *testing.T) {
	for name, where := range s0HandlerKeyNames(t) {
		if _, unreachable := charUnreachableKeys[name]; unreachable {
			continue
		}
		if s0Panics(func() { charKey(name) }) {
			t.Errorf("%s compares a key with %q: charKey cannot build it", where, name)
		}
	}
}

func TestChar_S0_KeyRefusesUnknownNames(t *testing.T) {
	for _, name := range []string{"tabb", "ctrl+", "", " ", "paste", "enterr"} {
		if !s0Panics(func() { charKey(name) }) {
			t.Errorf("charKey(%q) did not fail", name)
		}
	}
}

func s0Panics(f func()) (panicked bool) {
	defer func() { panicked = recover() != nil }()
	f()
	return false
}

// A capital letter must reach the handlers as the terminal sends it, so
// that "R" is not read as "shift+r" or the other way round.
func TestChar_S0_KeyCapitalsCarryText(t *testing.T) {
	k := charKey("R")
	if k.Text != "R" || k.Code != 'r' || k.Mod != tea.ModShift {
		t.Fatalf("charKey(\"R\") = %+v", k)
	}
	if k := charKey("ctrl+d"); k.Text != "" || k.Code != 'd' || k.Mod != tea.ModCtrl {
		t.Fatalf("charKey(\"ctrl+d\") = %+v", k)
	}
}

// s0HandlerKeyNames parses the production files of cmd/app and returns
// every string a key handler compares a key name with, and where.
func s0HandlerKeyNames(t *testing.T) map[string]string {
	t.Helper()
	files, _ := filepath.Glob("*.go")
	names := map[string]string{}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		s0CollectKeyNames(fset, parsed, names)
	}
	return names
}

func s0CollectKeyNames(fset *token.FileSet, file *ast.File, names map[string]string) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || s0KeyParam(fn) == "" {
			continue
		}
		c := &s0KeyCollector{param: s0KeyParam(fn), vars: map[string]bool{}, names: names, fset: fset}
		ast.Inspect(fn.Body, c.visit)
	}
}

// s0KeyParam returns the name of a tea.KeyMsg or tea.KeyPressMsg parameter.
func s0KeyParam(fn *ast.FuncDecl) string {
	for _, field := range fn.Type.Params.List {
		sel, ok := field.Type.(*ast.SelectorExpr)
		if ok && (sel.Sel.Name == "KeyMsg" || sel.Sel.Name == "KeyPressMsg") && len(field.Names) == 1 {
			return field.Names[0].Name
		}
	}
	return ""
}

type s0KeyCollector struct {
	param string
	vars  map[string]bool
	names map[string]string
	fset  *token.FileSet
}

func (c *s0KeyCollector) visit(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.AssignStmt:
		c.addVar(n)
	case *ast.SwitchStmt:
		c.addCases(n)
	case *ast.BinaryExpr:
		c.addComparison(n)
	}
	return true
}

// addVar notes a variable that holds the key name, as in key := msg.String().
func (c *s0KeyCollector) addVar(a *ast.AssignStmt) {
	if len(a.Lhs) != 1 || len(a.Rhs) != 1 || !c.isKey(a.Rhs[0]) {
		return
	}
	if id, ok := a.Lhs[0].(*ast.Ident); ok {
		c.vars[id.Name] = true
	}
}

// isKey reports whether e is the key name: param.String() or a variable
// that holds it.
func (c *s0KeyCollector) isKey(e ast.Expr) bool {
	if id, ok := e.(*ast.Ident); ok {
		return c.vars[id.Name]
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "String" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == c.param
}

func (c *s0KeyCollector) addCases(s *ast.SwitchStmt) {
	if s.Tag == nil || !c.isKey(s.Tag) {
		return
	}
	for _, stmt := range s.Body.List {
		for _, e := range stmt.(*ast.CaseClause).List {
			c.add(e)
		}
	}
}

func (c *s0KeyCollector) addComparison(b *ast.BinaryExpr) {
	if b.Op != token.EQL && b.Op != token.NEQ {
		return
	}
	if c.isKey(b.X) {
		c.add(b.Y)
	} else if c.isKey(b.Y) {
		c.add(b.X)
	}
}

func (c *s0KeyCollector) add(e ast.Expr) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	if s, err := strconv.Unquote(lit.Value); err == nil {
		c.names[s] = c.fset.Position(lit.Pos()).String()
	}
}

func TestChar_S0_KeyCollectorFindsKnownHandlers(t *testing.T) {
	names := s0HandlerKeyNames(t)
	if len(names) < 40 {
		t.Errorf("the scan found only %d key names", len(names))
	}
	for _, want := range []string{"enter", "shift+down", "R", " ", "paste", "y", "Y"} {
		if _, ok := names[want]; !ok {
			t.Errorf("the scan of the handlers missed %q", want)
		}
	}
}

func TestChar_S0_APIRecordsRequestsInOrder(t *testing.T) {
	srv, log := charAPI(t)
	log.answer("POST /api/v1/applications/web/rollback", http.StatusOK, `{}`)
	m := s0Model()
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	req := model.RollbackRequest{ID: 7, Name: "web", AppNamespace: m.state.Apps[0].AppNamespace}
	got := charCmd(t, m.executeRollback(req, false), true)
	if !strings.Contains(got, "msg model.RollbackExecutedMsg\n") || !strings.Contains(got, "msg.Success = true") {
		t.Fatalf("rollback command result:\n%s", got)
	}
	s0Get(t, srv.URL+"/api/v1/nothing-here?x=1")
	want := "POST /api/v1/applications/web/rollback?appNamespace=team-a " +
		"body={\"appNamespace\":\"team-a\",\"id\":7,\"name\":\"web\"}\n" +
		"GET /api/v1/nothing-here?x=1\n"
	if log.String() != want {
		t.Fatalf("log:\n%s\nwant:\n%s", log.String(), want)
	}
}

func s0Get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return strconv.Itoa(resp.StatusCode) + " " + string(body)
}

func TestChar_S0_APIAnswersTheFixtureByDefault(t *testing.T) {
	srv, _ := charAPI(t)
	list := s0Get(t, srv.URL+"/api/v1/applications")
	if !strings.HasPrefix(list, "200 ") || strings.Count(list, `"name":"web"`) != 2 {
		t.Fatalf("application list: %s", list)
	}
	if got := s0Get(t, srv.URL+"/api/v1/unknown"); !strings.HasPrefix(got, "404 ") {
		t.Fatalf("unknown route: %s", got)
	}
}

func TestChar_S0_AppsHoldTwoSameNameApps(t *testing.T) {
	apps := charApps()
	first, last := apps[0], apps[len(apps)-1]
	if first.Name != last.Name || *first.AppNamespace == *last.AppNamespace {
		t.Fatalf("first and last app must share a name in different namespaces: %+v %+v", first, last)
	}
	apps[0].Name = "changed"
	if charApps()[0].Name != "web" {
		t.Fatal("charApps must return a fresh copy")
	}
}

func TestChar_S0_DumpPrintsSharedScalarPointersByValue(t *testing.T) {
	m := s0Model()
	m.state.Modals.ConfirmTargetNamespace = m.state.Apps[0].AppNamespace
	dump := charDump(m)
	for _, want := range []string{"state.Apps[0].AppNamespace = &\"team-a\"\n", "state.Modals.ConfirmTargetNamespace = &\"team-a\"\n"} {
		if !strings.Contains(dump, want) {
			t.Errorf("dump has no line %q", strings.TrimSpace(want))
		}
	}
}

func TestChar_S0_DumpPrintsAScalarInAnInterfaceOnOneLine(t *testing.T) {
	got := charDumpValue("msg", model.StructuredErrorMsg{Context: map[string]interface{}{"code": 7}})
	if !strings.Contains(got, "msg.Context[\"code\"] = (int) 7\n") || strings.Count(got, "msg.Context[\"code\"]") != 1 {
		t.Fatalf("dump:\n%s", got)
	}
}

func TestChar_S0_DiffListsOnlyNonZeroFieldsOfNewElements(t *testing.T) {
	m := s0Model()
	before := charDump(m)
	m.state.Apps = append(m.state.Apps, model.App{Name: "new"})
	m.state.Selections.SelectedApps = map[string]bool{"x": false}
	m.k9sContextOptions = []string{""}
	want := "~ state.Selections.SelectedApps.len: 0 -> 1\n" +
		"~ state.Apps.len: 4 -> 5\n" +
		"- k9sContextOptions = nil\n" +
		"+ state.Selections.SelectedApps[\"x\"] = false\n" +
		"+ state.Apps[4].Name = \"new\"\n" +
		"+ k9sContextOptions.len = 1\n" +
		"+ k9sContextOptions[0] = \"\""
	if got := charDiff(before, charDump(m)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	m.state.SavedSelections = &model.SelectionState{SelectedApps: map[string]bool{"y": false}}
	if got := charDiff(before, charDump(m)); !strings.Contains(got, "+ state.SavedSelections.SelectedApps[\"y\"] = false") {
		t.Fatalf("zero map entry inside a new value is missing:\n%s", got)
	}
	m.state.SavedSelections = nil
	shrunk := charDump(m)
	m.state.Apps = m.state.Apps[:4]
	if got := charDiff(shrunk, charDump(m)); got != "~ state.Apps.len: 5 -> 4\n- state.Apps[4].Name = \"new\"" {
		t.Fatalf("element removed:\n%s", got)
	}
}

func TestChar_S0_PathSegments(t *testing.T) {
	for path, parent := range map[string]string{
		"state.Apps[0].Name":    "state.Apps[0]",
		"state.Apps[0]":         "state.Apps",
		"aliasMap[\"..\"]":      "aliasMap",
		"m[\"a].b\"].Field":     "m[\"a].b\"]",
		"m[{name = \"web\"}].x": "m[{name = \"web\"}]",
		"ready":                 "",
		"m[\"a].b\"]":           "m",
	} {
		if got := charParent(path); got != parent {
			t.Errorf("charParent(%q) = %q, want %q", path, got, parent)
		}
	}
}

func TestChar_S0_ForeignMessagesPrintAWhitelist(t *testing.T) {
	for msg, want := range map[tea.Msg]string{
		tea.WindowSizeMsg{Width: 80, Height: 24}: "== msg tea.WindowSizeMsg 80x24\n",
		tea.PasteMsg{Content: "web"}:             "== msg tea.PasteMsg \"web\"\n",
		tea.MouseClickMsg{X: 3, Y: 4, Button: 1}: "== msg tea.MouseClickMsg x=3 y=4 button=1\n",
		tea.FocusMsg{}:                           "== msg tea.FocusMsg\n",
	} {
		if got := charMsgHead(msg); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// The default answers of charAPI must read back as charApps through the
// real client, or later scenarios start from a different fixture.
func TestChar_S0_APIListReadsBackAsTheFixture(t *testing.T) {
	srv, log := charAPI(t)
	server := &model.Server{BaseURL: srv.URL, Token: "char-token"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	apps, err := services.NewArgoApiService(server).ListApplications(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(apps, charApps()) {
		t.Fatalf("list read back:\n%s\nwant:\n%s", charDumpValue("got", apps), charDumpValue("want", charApps()))
	}
	version, err := services.NewArgoApiService(server).GetAPIVersion(ctx, server)
	if err != nil || version != "v2.13.0" {
		t.Fatalf("version %q, err %v; requests:\n%s", version, err, log)
	}
}

func TestChar_S0_APIUnknownRouteFailsAtOnce(t *testing.T) {
	srv, log := charAPI(t)
	server := &model.Server{BaseURL: srv.URL, Token: "char-token"}
	start := time.Now()
	_, err := services.NewArgoApiService(server).GetApplication(context.Background(), server, "web", charStr("team-a"))
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %s", err, time.Since(start))
	}
	if got := log.String(); got != "GET /api/v1/applications/web?appNamespace=team-a\n" {
		t.Fatalf("requests:\n%s", got)
	}
}

func TestChar_S0_DiffNamesEachEntryOfAStructKeyedMap(t *testing.T) {
	m := s0Model()
	keys := []syncPolicyAppKey{{name: "web", namespace: "team-a"}, {name: "web", namespace: "team-b"}, {name: "api", namespace: "argocd"}}
	m.syncPolicyAppliedSeq = map[syncPolicyAppKey]int{keys[0]: 1, keys[1]: 1, keys[2]: 1}
	for i, k := range keys {
		before := charDump(m)
		m.syncPolicyAppliedSeq[k] = 10 + i
		want := fmt.Sprintf("~ syncPolicyAppliedSeq[{name: %q, namespace: %q}]: 1 -> %d", k.name, k.namespace, 10+i)
		if got := charDiff(before, charDump(m)); got != want {
			t.Errorf("entry %v: got %q, want %q", k, got, want)
		}
	}
}

func TestChar_S0_DiffReadsKeysThatHoldTheSeparator(t *testing.T) {
	m := s0Model()
	m.state.Selections.SelectedApps = map[string]bool{"a = b": true, "a = c": true, "q\"] = x": true}
	before := charDump(m)
	m.state.Selections.SelectedApps["a = b"] = false
	m.state.Selections.SelectedApps["q\"] = x"] = false
	want := "~ state.Selections.SelectedApps[\"a = b\"]: true -> false\n" +
		"~ state.Selections.SelectedApps[\"q\\\"] = x\"]: true -> false"
	if got := charDiff(before, charDump(m)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestChar_S0_MaskedFieldShowsItsReset(t *testing.T) {
	m := s0Model()
	m.state.Navigation.LastGPressed = time.Now().UnixMilli()
	before := charDump(m)
	m.state.Navigation.LastGPressed = 0
	if got := charDiff(before, charDump(m)); got != "~ state.Navigation.LastGPressed: <set> -> <zero>" {
		t.Fatalf("got %q", got)
	}
}

func TestChar_S0_StepNamesAKeySentThroughUpdate(t *testing.T) {
	m := s0Model()
	m.state.Mode = model.ModeRollback
	got := charStep(t, m, charKey("R"))
	if !strings.HasPrefix(got, "== key \"R\"\n") {
		t.Fatalf("got:\n%s", got)
	}
}

type s0Inner struct{ N int }

func TestChar_S0_DumpNamesTheTypeOfAStructInAnInterface(t *testing.T) {
	got := charDumpValue("msg", model.StructuredErrorMsg{Context: map[string]interface{}{"x": s0Inner{N: 2}}})
	if !strings.Contains(got, "msg.Context[\"x\"] = (main.s0Inner)\nmsg.Context[\"x\"].N = 2\n") {
		t.Fatalf("dump:\n%s", got)
	}
}

func TestChar_S0_DumpShowsTextInputFocusAndCursor(t *testing.T) {
	m := s0Model()
	before := charDump(m)
	m.inputComponents.searchInput.SetValue("web")
	m.inputComponents.searchInput.Focus()
	m.inputComponents.searchInput.SetCursor(1)
	want := "~ inputComponents.searchInput: textinput.Model value=\"\" focused=false pos=0 -> textinput.Model value=\"web\" focused=true pos=1"
	if got := charDiff(before, charDump(m)); got != want {
		t.Fatalf("got %q", got)
	}
}

type s0KeyedMsg struct{ Seen map[string]int }

func TestChar_S0_MessageHeadReadsKeysThatHoldTheSeparator(t *testing.T) {
	got := charMsgHead(s0KeyedMsg{Seen: map[string]int{"a = b": 0, "c": 1}})
	want := "== msg main.s0KeyedMsg\n  msg.Seen.len = 2\n  msg.Seen[\"c\"] = 1\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The 2 sample transcripts: one Update arm and one key handler. They avoid
// screens and events that other branches were changing when they were written.

func TestChar_S0_Sample_SetSearchQuery(t *testing.T) {
	m := s0Model()
	var b strings.Builder
	for _, q := range []string{"web", "web", "team-b", ""} {
		b.WriteString(charStep(t, m, model.SetSearchQueryMsg{Query: q}))
	}
	compareWithGolden(t, "char_s0_set_search_query", b.String())
}

// s0RollbackLoaded is the history of the first-listed "web" app (team-a).
func s0RollbackLoaded(epoch int) model.RollbackHistoryLoadedMsg {
	at := func(day int) *time.Time {
		d := time.Date(2026, 12, day, 10, 0, 0, 0, time.UTC)
		return &d
	}
	return model.RollbackHistoryLoadedMsg{
		AppName: "web", AppNamespace: charStr("team-a"), CurrentRevision: "ccc333", SwitchEpoch: epoch,
		Rows: []model.RollbackRow{
			{ID: 3, Revision: "ccc333", DeployedAt: at(3)},
			{ID: 2, Revision: "bbb222", DeployedAt: at(2), InitiatedBy: "alice"},
			{ID: 1, Revision: "aaa111", DeployedAt: at(1), Automated: true},
		},
	}
}

func TestChar_S0_Sample_RollbackKeys(t *testing.T) {
	m := s0Model()
	m.switchEpoch = 3
	m.state.Mode = model.ModeRollback
	m.state.Modals.RollbackAppName = charStr("web")
	var b strings.Builder
	b.WriteString(charStep(t, m, s0RollbackLoaded(2)))
	b.WriteString(charStep(t, m, s0RollbackLoaded(3)))
	for _, key := range []string{"u", "u", "i", "i", "i", "p", "enter", "p", "w", "left", "right",
		"enter", "R", "h", "q", "q"} {
		b.WriteString(charKeyStep(t, m, key))
	}
	compareWithGolden(t, "char_s0_rollback_keys", b.String())
}
