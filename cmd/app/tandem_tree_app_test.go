package main

import (
	"go/ast"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var tandemTreeAppTarget = regexp.MustCompile(`\.UI\.TreeApp(\.|$)`)

func tandemExprPath(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return tandemExprPath(x.X) + "." + x.Sel.Name
	case *ast.StarExpr:
		return tandemExprPath(x.X)
	case *ast.ParenExpr:
		return tandemExprPath(x.X)
	case *ast.IndexExpr:
		return tandemExprPath(x.X) + "[]"
	}
	return "?"
}

func tandemIsCall(call *ast.CallExpr, pkg, name string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func tandemSortedKeys(set map[string]int) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

type tandemTreeAppUse struct {
	writers  map[string]int
	builders map[string]int
	aliases  map[string]bool
}

func tandemTreeAppAliases(body *ast.BlockStmt) map[string]bool {
	aliases := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for i, rhs := range as.Rhs {
				tandemNoteAlias(aliases, as.Lhs[i], rhs)
			}
		}
		return true
	})
	return aliases
}

func tandemNoteAlias(aliases map[string]bool, lhs, rhs ast.Expr) {
	id, ok := lhs.(*ast.Ident)
	if ok && strings.HasSuffix(tandemExprPath(rhs), ".UI.TreeApp") {
		aliases[id.Name] = true
	}
}

func tandemWritesTreeApp(target ast.Expr, aliases map[string]bool) bool {
	path := tandemExprPath(target)
	root, _, nested := strings.Cut(path, ".")
	return tandemTreeAppTarget.MatchString(path) || nested && aliases[root]
}

func (u *tandemTreeAppUse) visit(fn string, n ast.Node) {
	switch x := n.(type) {
	case *ast.AssignStmt:
		for _, lhs := range x.Lhs {
			u.noteWrite(fn, lhs)
		}
	case *ast.IncDecStmt:
		u.noteWrite(fn, x.X)
	case *ast.CallExpr:
		if tandemIsCall(x, "treeview", "NewTreeView") {
			u.builders[fn]++
		}
	}
}

func (u *tandemTreeAppUse) noteWrite(fn string, target ast.Expr) {
	if tandemWritesTreeApp(target, u.aliases) {
		u.writers[fn]++
	}
}

func (u *tandemTreeAppUse) visitDecl(decl ast.Decl) {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok || fn.Body == nil {
		return
	}
	u.aliases = tandemTreeAppAliases(fn.Body)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		u.visit(fn.Name.Name, n)
		return true
	})
}

func tandemFindTreeAppUse(files []*ast.File) *tandemTreeAppUse {
	u := &tandemTreeAppUse{writers: map[string]int{}, builders: map[string]int{}}
	for _, f := range files {
		for _, decl := range f.Decls {
			u.visitDecl(decl)
		}
	}
	return u
}

func TestTandem_TreeAppHasTwoWriters(t *testing.T) {
	_, files := tandemParseAppFiles(t)
	u := tandemFindTreeAppUse(files)
	if got, want := tandemSortedKeys(u.writers), []string{"clearTreeApp", "setTreeApp"}; !reflect.DeepEqual(got, want) {
		t.Errorf("UI.TreeApp is written by %s, want only by %s", strings.Join(got, ", "), strings.Join(want, ", "))
	}
	if got, want := tandemSortedKeys(u.builders), []string{"initModelNavigation", "newTreeView"}; !reflect.DeepEqual(got, want) {
		t.Errorf("treeview.NewTreeView is called by %s, want only by %s", strings.Join(got, ", "), strings.Join(want, ", "))
	}
	if writes := u.writers["setTreeApp"] + u.writers["clearTreeApp"]; writes < 2 || len(u.builders) < 2 {
		t.Fatalf("found %d writes of UI.TreeApp in its setters and %d callers of treeview.NewTreeView, want at least 2 of each", writes, len(u.builders))
	}
}
