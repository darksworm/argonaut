package main

import (
	"go/ast"
	"go/token"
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

func tandemVisitFuncs(files []*ast.File, visit func(fn string, n ast.Node)) {
	for _, f := range files {
		for _, decl := range f.Decls {
			tandemVisitFunc(decl, visit)
		}
	}
}

func tandemVisitFunc(decl ast.Decl, visit func(fn string, n ast.Node)) {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok || fn.Body == nil {
		return
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		visit(fn.Name.Name, n)
		return true
	})
}

func tandemCallersOf(files []*ast.File, methods ...string) []string {
	callers := map[string]int{}
	tandemVisitFuncs(files, func(fn string, n ast.Node) {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return
		}
		for _, method := range methods {
			if sel.Sel.Name == method {
				callers[fn]++
			}
		}
	})
	return tandemSortedKeys(callers)
}

func TestTandem_AppListAndIndexHaveOneWriter(t *testing.T) {
	_, files := tandemParseAppFiles(t)
	var writes []string
	tandemVisitFuncs(files, func(fn string, n ast.Node) {
		for _, target := range tandemAppListTargets(n) {
			if tandemWritesAppList(target) {
				writes = append(writes, fn+" writes "+tandemExprPath(target))
			}
		}
	})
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
