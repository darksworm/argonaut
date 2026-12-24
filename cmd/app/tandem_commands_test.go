package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/autocomplete"
)

func tandemOfferedCommands() map[string]bool {
	offered := map[string]bool{}
	for _, c := range autocomplete.NewAutocompleteEngine().GetAllCommands() {
		offered[c.Command] = true
		for _, a := range c.Aliases {
			offered[a] = true
		}
	}
	return offered
}

func tandemParseAppFiles(t *testing.T) (*token.FileSet, []*ast.File) {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return fset, files
}

func tandemClauseStrings(clause *ast.CaseClause) []string {
	var out []string
	for _, expr := range clause.List {
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, _ := strconv.Unquote(lit.Value)
			out = append(out, s)
		}
	}
	return out
}

func tandemCaseStrings(sw *ast.SwitchStmt) []string {
	var out []string
	for _, stmt := range sw.Body.List {
		if clause, ok := stmt.(*ast.CaseClause); ok {
			out = append(out, tandemClauseStrings(clause)...)
		}
	}
	return out
}

func tandemMapKeys(lit *ast.CompositeLit) []string {
	var out []string
	for _, elt := range lit.Elts {
		pair, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := pair.Key.(*ast.BasicLit); ok && key.Kind == token.STRING {
			s, _ := strconv.Unquote(key.Value)
			out = append(out, s)
		}
	}
	return out
}

func tandemSwitchOrTableStrings(n ast.Node) []string {
	switch n := n.(type) {
	case *ast.SwitchStmt:
		return tandemCaseStrings(n)
	case *ast.CompositeLit:
		return tandemMapKeys(n)
	}
	return nil
}

type tandemCommandList struct {
	pos   string
	names []string
}

func tandemAreCommands(names []string, offered map[string]bool) bool {
	known := 0
	for _, name := range names {
		if offered[name] {
			known++
		}
	}
	return known >= 3 && known*2 > len(names)
}

func tandemCommandSwitchesAndTables(t *testing.T, offered map[string]bool) []tandemCommandList {
	t.Helper()
	fset, files := tandemParseAppFiles(t)
	var found []tandemCommandList
	visit := func(n ast.Node) bool {
		if names := tandemSwitchOrTableStrings(n); tandemAreCommands(names, offered) {
			found = append(found, tandemCommandList{pos: fset.Position(n.Pos()).String(), names: names})
		}
		return true
	}
	for _, f := range files {
		ast.Inspect(f, visit)
	}
	return found
}

func tandemCheckOffered(t *testing.T, list tandemCommandList, offered map[string]bool) {
	t.Helper()
	for _, name := range list.names {
		if !offered[name] {
			t.Errorf("%s handles command %q, which the autocomplete engine does not offer", list.pos, name)
		}
	}
}

func TestTandem_EveryHandledCommandIsOffered(t *testing.T) {
	offered := tandemOfferedCommands()
	seen := 0
	for _, list := range tandemCommandSwitchesAndTables(t, offered) {
		seen += len(list.names)
		tandemCheckOffered(t, list, offered)
	}
	if seen < 40 {
		t.Fatalf("found %d names in command switches and tables, want at least 40", seen)
	}
}

type tandemFuncSpan struct {
	file       string
	start, end int
}

func tandemHoldsText(body ast.Node, text string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if s, ok := n.(*ast.BasicLit); ok && s.Kind == token.STRING && strings.Contains(s.Value, text) {
			found = true
		}
		return !found
	})
	return found
}

func tandemUnknownCommandClosures(t *testing.T) []tandemFuncSpan {
	t.Helper()
	fset, files := tandemParseAppFiles(t)
	var spans []tandemFuncSpan
	visit := func(n ast.Node) bool {
		lit, ok := n.(*ast.FuncLit)
		if ok && tandemHoldsText(lit.Body, "Unknown command") {
			start, end := fset.Position(lit.Pos()), fset.Position(lit.End())
			spans = append(spans, tandemFuncSpan{file: filepath.Base(start.Filename), start: start.Line, end: end.Line})
		}
		return true
	}
	for _, f := range files {
		ast.Inspect(f, visit)
	}
	return spans
}

func tandemIsUnknownCommandCmd(cmd tea.Cmd, spans []tandemFuncSpan) bool {
	if cmd == nil {
		return false
	}
	fn := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer())
	if fn == nil {
		return false
	}
	file, line := fn.FileLine(fn.Entry())
	for _, s := range spans {
		if filepath.Base(file) == s.file && line >= s.start && line <= s.end {
			return true
		}
	}
	return false
}

func tandemPress(key string) tea.KeyPressMsg {
	if key == " " {
		return tea.KeyPressMsg{Code: ' ', Text: " "}
	}
	return charKey(key)
}

func tandemTypeCommand(t *testing.T, m *Model, command string) (*Model, tea.Cmd) {
	t.Helper()
	var next tea.Model = m
	var cmd tea.Cmd
	for _, key := range append(append([]string{":"}, strings.Split(command, "")...), "enter") {
		next, cmd = next.(*Model).handleKeyMsg(tandemPress(key))
	}
	return next.(*Model), cmd
}

func tandemCommandLine(engine *autocomplete.AutocompleteEngine, name string) string {
	m := tandemModel()
	if m.validateCommand(name) {
		return name
	}
	if sugg := engine.GetCommandAutocomplete(":"+name+" ", m.state); len(sugg) > 0 {
		return strings.TrimPrefix(sugg[0], ":")
	}
	return name
}

func tandemSortedOffered() []string {
	var names []string
	for name := range tandemOfferedCommands() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func TestTandem_EveryOfferedCommandRuns(t *testing.T) {
	tandemNoExternalTools(t)
	tandemKeepTheme(t)
	tandemTempHome(t)
	spans := tandemUnknownCommandClosures(t)
	if len(spans) == 0 {
		t.Fatal("found no closure that reports an unknown command")
	}
	engine := autocomplete.NewAutocompleteEngine()
	names := tandemSortedOffered()
	for _, name := range names {
		m, cmd := tandemTypeCommand(t, tandemModel(), tandemCommandLine(engine, name))
		if m.state.UI.CommandInvalid || strings.Contains(stripANSI(m.View().Content), "unknown command") {
			t.Errorf(":%s is offered but the command bar marks it unknown", name)
		}
		if tandemIsUnknownCommandCmd(cmd, spans) {
			t.Errorf(":%s is offered but no case handles it", name)
		}
	}
	if len(names) < 40 {
		t.Fatalf("the engine offers %d commands and aliases, want at least 40", len(names))
	}
}

func tandemTypeKeys(m *Model, keys ...string) {
	for _, key := range keys {
		m.handleKeyMsg(charKey(key))
	}
}

func TestTandem_CommandBarAsksTheEngineWithColon(t *testing.T) {
	cases := []struct{ typed, want string }{
		{"ev", "events"},
		{"resou", "resources"},
		{"them", "theme"},
		{"chang", "changelog"},
		{"sor", "sort"},
	}
	for _, c := range cases {
		m := tandemModel()
		tandemTypeKeys(m, append([]string{":"}, strings.Split(c.typed, "")...)...)
		bar := stripANSI(m.renderCommandInputWithAutocomplete(80))
		if !strings.Contains(bar, "> "+c.want) {
			t.Errorf("command bar for %q shows %q, want the suggestion %q", c.typed, strings.TrimSpace(bar), c.want)
		}
		tandemTypeKeys(m, "tab")
		if m.state.UI.Command != c.want {
			t.Errorf("tab after %q completes to %q, want %q", c.typed, m.state.UI.Command, c.want)
		}
	}
	if len(cases) < 5 {
		t.Fatalf("checked %d prefixes, want at least 5", len(cases))
	}
}
