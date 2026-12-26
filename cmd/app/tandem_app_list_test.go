package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

var (
	tandemAppListField   = regexp.MustCompile(`\.(Apps|Index)$`)
	tandemIndexContent   = regexp.MustCompile(`\.Index\.`)
	tandemListedApp      = regexp.MustCompile(`\.Apps\[\]$`)
	tandemIndexedAppPart = regexp.MustCompile(`\.Apps\[\]\.(Name|ClusterLabel|Namespace|Project|ApplicationSet)$`)
)

func tandemWritesAppList(target ast.Expr) bool {
	path := tandemExprPath(target)
	return tandemAppListField.MatchString(path) || tandemIndexContent.MatchString(path) ||
		tandemListedApp.MatchString(path) || tandemIndexedAppPart.MatchString(path)
}

func tandemAppListTargets(n ast.Node) []ast.Expr {
	switch x := n.(type) {
	case *ast.AssignStmt:
		return x.Lhs
	case *ast.IncDecStmt:
		return []ast.Expr{x.X}
	case *ast.UnaryExpr:
		if x.Op == token.AND && tandemAppListField.MatchString(tandemExprPath(x.X)) {
			return []ast.Expr{x.X}
		}
	}
	return nil
}

func tandemVisitFuncsAndVars(files []*ast.File, visit func(name string, n ast.Node)) {
	for _, f := range files {
		for _, decl := range f.Decls {
			tandemVisitDecl(decl, visit)
		}
	}
}

func tandemVisitDecl(decl ast.Decl, visit func(name string, n ast.Node)) {
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		tandemVisitUnder(decl.Name.Name, decl, visit)
	case *ast.GenDecl:
		tandemVisitVars(decl.Specs, visit)
	}
}

func tandemVisitVars(specs []ast.Spec, visit func(name string, n ast.Node)) {
	for _, spec := range specs {
		if value, ok := spec.(*ast.ValueSpec); ok {
			tandemVisitUnder(value.Names[0].Name, value, visit)
		}
	}
}

func tandemVisitUnder(name string, root ast.Node, visit func(name string, n ast.Node)) {
	ast.Inspect(root, func(n ast.Node) bool {
		visit(name, n)
		return true
	})
}

func tandemCallersOf(files []*ast.File, methods ...string) []string {
	callers := map[string]int{}
	tandemVisitFuncsAndVars(files, func(name string, n ast.Node) {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return
		}
		for _, method := range methods {
			if sel.Sel.Name == method {
				callers[name]++
			}
		}
	})
	return tandemSortedKeys(callers)
}

func tandemAppListWrites(files []*ast.File) []string {
	var writes []string
	tandemVisitFuncsAndVars(files, func(name string, n ast.Node) {
		for _, target := range tandemAppListTargets(n) {
			if tandemWritesAppList(target) {
				writes = append(writes, name+" writes "+tandemExprPath(target))
			}
		}
	})
	return writes
}

func tandemParsePkgFiles(t *testing.T) []*ast.File {
	t.Helper()
	var files []*ast.File
	err := filepath.WalkDir(filepath.Join("..", "..", "pkg"), func(path string, _ fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		files = append(files, f)
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("parsed %d files under pkg: %v", len(files), err)
	}
	return files
}

func TestTandem_PkgOnlyReadsTheAppList(t *testing.T) {
	if writes := tandemAppListWrites(tandemParsePkgFiles(t)); len(writes) != 0 {
		t.Errorf("code under pkg changes the app list without its index:\n%s", strings.Join(writes, "\n"))
	}
}

func TestTandem_AppListAndIndexHaveOneWriter(t *testing.T) {
	_, files := tandemParseAppFiles(t)
	writes := tandemAppListWrites(files)
	want := []string{"setAppsWithIndex writes m.state.Apps", "setAppsWithIndex writes m.state.Index"}
	if !reflect.DeepEqual(writes, want) {
		t.Errorf("the app list and its index are written by:\n%s\nwant only:\n%s", strings.Join(writes, "\n"), strings.Join(want, "\n"))
	}
}

func TestTandem_OnlyBatchStepsKeepTheOldIndex(t *testing.T) {
	_, files := tandemParseAppFiles(t)
	if got, want := tandemCallersOf(files, "setAppsWithIndex"), []string{"applyBatchAppDelete", "applyBatchAppUpdate", "setApps"}; !reflect.DeepEqual(got, want) {
		t.Errorf("setAppsWithIndex is used by %q, want only %q; other code calls setApps", got, want)
	}
	steps := tandemCallersOf(files, "applyBatchAppDelete", "applyBatchAppUpdate")
	if want := []string{"applyAppsBatchFallback", "applyAppsBatchOperation", "onAppDeleteSuccess"}; !reflect.DeepEqual(steps, want) {
		t.Errorf("batch steps are used by %q, want only %q, whose messages end with setApps", steps, want)
	}
}
