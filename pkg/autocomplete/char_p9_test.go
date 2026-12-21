package autocomplete

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func p9CompareGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p9_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	if string(want) != got {
		t.Errorf("golden %s differs\n%s", path, p9FirstDiff(string(want), got))
	}
}

func p9FirstDiff(want, got string) string {
	wl := strings.Split(want, "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			return fmt.Sprintf("line %d\nwant: %s\ngot:  %s", i+1, w, g)
		}
	}
	return "lengths differ"
}

func p9Str(s string) *string { return &s }

type p9AppSpec struct {
	name, cluster, namespace, project, appset string
}

func p9App(s p9AppSpec) model.App {
	app := model.App{Name: s.name}
	if s.cluster != "" {
		app.ClusterLabel = p9Str(s.cluster)
	}
	if s.namespace != "" {
		app.Namespace = p9Str(s.namespace)
	}
	if s.project != "" {
		app.Project = p9Str(s.project)
	}
	if s.appset != "" {
		app.ApplicationSet = p9Str(s.appset)
	}
	return app
}

func p9Apps() []model.App {
	specs := []p9AppSpec{
		{"frontend", "prod", "web", "ecommerce", "web-set"},
		{"backend", "prod", "api", "ecommerce", ""},
		{"database", "staging", "data", "ecommerce", "Data-Set"},
		{"cache", "Prod", "Web", "Platform", "web-set"},
		{"analytics", "analytics", "metrics", "platform", ""},
		{"orphan", "", "orphan-ns", "orphan-proj", "orphan-set"},
		{"nons", "prod", "", "ecommerce", ""},
		{"noproj", "prod", "web", "", ""},
		{"Billing", "staging", "api", "platform", "DATA-SET"},
		{"frontend", "staging", "web2", "platform", ""},
	}
	apps := make([]model.App, 0, len(specs))
	for _, s := range specs {
		apps = append(apps, p9App(s))
	}
	return apps
}

func p9State(clusters, namespaces, projects []string) *model.AppState {
	sel := *model.NewSelectionState()
	sel.ScopeClusters = p9Set(clusters)
	sel.ScopeNamespaces = p9Set(namespaces)
	sel.ScopeProjects = p9Set(projects)
	return &model.AppState{
		Apps:         p9Apps(),
		Selections:   sel,
		ContextNames: []string{"staging", "Prod-ctx", "dev", "prod"},
	}
}

func p9Set(items []string) map[string]bool {
	set := map[string]bool{}
	for _, it := range items {
		set[it] = true
	}
	return set
}

func p9Format(res []string) string {
	if res == nil {
		return "nil"
	}
	return fmt.Sprintf("%d %q", len(res), res)
}

func p9Aliases(e *AutocompleteEngine) []string {
	var out []string
	for _, cmd := range e.GetAllCommands() {
		out = append(out, cmd.Aliases...)
	}
	return out
}

func TestChar_P9_EngineDump(t *testing.T) {
	e := NewAutocompleteEngine()
	var b strings.Builder
	cmds := e.GetAllCommands()
	fmt.Fprintf(&b, "commands: %d\n", len(cmds))
	for i, cmd := range cmds {
		fmt.Fprintf(&b, "%02d %#v\n", i, cmd)
	}
	keys := make([]string, 0, len(e.aliasMap))
	for k := range e.aliasMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(&b, "aliasMap: %d\n", len(keys))
	for _, k := range keys {
		fmt.Fprintf(&b, "%q -> %q\n", k, e.aliasMap[k])
	}
	p9CompareGolden(t, "engine", b.String())
}

func TestChar_P9_EngineFreshEachCall(t *testing.T) {
	a := NewAutocompleteEngine()
	a.GetAllCommands()[0].Aliases[0] = "mutated"
	a.GetAllCommands()[1].Command = "mutated"
	b := NewAutocompleteEngine()
	if got := b.GetAllCommands()[0].Aliases[0]; got != "cluster" {
		t.Fatalf("aliases shared between engines: %q", got)
	}
	if got := b.GetAllCommands()[1].Command; got != "namespace" {
		t.Fatalf("commands shared between engines: %q", got)
	}
}

func p9CommandInputs(e *AutocompleteEngine) []string {
	inputs := []string{"", ":", " :", ": ", "  :  ", "::", "x", "zzz", ":zzz", ":zzz ", ":zzz a", ":zzz a ", ":zzz a b", ":zzz a b ", ":a b c d", ":sort name asc x"}
	for _, alias := range p9Aliases(e) {
		for i := 1; i <= len(alias); i++ {
			cut := alias[:i]
			inputs = append(inputs, cut, ":"+cut, ":"+strings.ToUpper(cut))
		}
	}
	return inputs
}

var p9FirstArgs = []string{"a", "d", "f", "n", "o", "p", "s", "w", "on", "off", "ON", "name", "Name", "sync", "health", "PROD", "web", "frontend", "zz", "always"}

var p9SecondFirsts = []string{"name", "SYNC", "health", "on", "Off", "x", "always"}

var p9SecondArgs = []string{"a", "as", "asc", "D", "desc", "al", "always", "ALWAYS", "z", "s", "sc", "w", "ays"}

var p9ShortSecondFirsts = []string{"name", "on", "x"}

var p9ShortSecondArgs = []string{"a", "al"}

func p9ArgumentInputs(e *AutocompleteEngine, alias string) []string {
	base := ":" + alias
	inputs := []string{base + " ", " " + base + "  "}
	for _, a := range p9FirstArgs {
		inputs = append(inputs, base+" "+a, base+" "+a+" ")
	}
	firsts, seconds := p9ShortSecondFirsts, p9ShortSecondArgs
	if canonical := e.ResolveAlias(alias); canonical == "sort" || canonical == "events" {
		firsts, seconds = p9SecondFirsts, p9SecondArgs
	}
	for _, f := range firsts {
		for _, s := range seconds {
			inputs = append(inputs, base+" "+f+" "+s, base+" "+f+" "+s+" ")
		}
	}
	return inputs
}

func p9Answers(e *AutocompleteEngine, state *model.AppState, inputs []string) string {
	var b strings.Builder
	for _, in := range inputs {
		fmt.Fprintf(&b, "%q => %s\n", in, p9Format(e.GetCommandAutocomplete(in, state)))
	}
	return b.String()
}

func TestChar_P9_CommandCompletion(t *testing.T) {
	e := NewAutocompleteEngine()
	var b strings.Builder
	b.WriteString(p9Answers(e, p9State(nil, nil, nil), p9CommandInputs(e)))
	p9CompareGolden(t, "command_completion", b.String())
}

func TestChar_P9_ArgumentCompletion(t *testing.T) {
	e := NewAutocompleteEngine()
	state := p9State(nil, nil, nil)
	var b strings.Builder
	for _, alias := range p9Aliases(e) {
		b.WriteString(p9Answers(e, state, p9ArgumentInputs(e, alias)))
	}
	p9CompareGolden(t, "argument_completion", b.String())
}

var p9ScopedPrefixes = []string{"", "a", "b", "c", "d", "e", "f", "n", "o", "p", "s", "w", "PROD", "Data"}

func p9ScopedInputs() []string {
	var inputs []string
	for _, cmd := range []string{"cluster", "ns", "project", "app", "appset", "sync", "context"} {
		for _, p := range p9ScopedPrefixes {
			inputs = append(inputs, ":"+cmd+" "+p)
		}
	}
	return inputs
}

func TestChar_P9_ScopedCompletion(t *testing.T) {
	scopes := []struct {
		name                           string
		clusters, namespaces, projects []string
	}{
		{"none", nil, nil, nil},
		{"cluster prod", []string{"prod"}, nil, nil},
		{"cluster Prod+staging", []string{"Prod", "staging"}, nil, nil},
		{"namespace web", nil, []string{"web"}, nil},
		{"project ecommerce", nil, nil, []string{"ecommerce"}},
		{"cluster prod, namespace web", []string{"prod"}, []string{"web"}, nil},
		{"cluster prod, namespace web+api, project ecommerce", []string{"prod"}, []string{"web", "api"}, []string{"ecommerce"}},
		{"cluster staging, project platform", []string{"staging"}, nil, []string{"platform"}},
		{"namespace orphan-ns", nil, []string{"orphan-ns"}, nil},
		{"project orphan-proj", nil, nil, []string{"orphan-proj"}},
	}
	e := NewAutocompleteEngine()
	var b strings.Builder
	for _, sc := range scopes {
		fmt.Fprintf(&b, "## scope: %s\n", sc.name)
		state := p9State(sc.clusters, sc.namespaces, sc.projects)
		b.WriteString(p9Answers(e, state, p9ScopedInputs()))
	}
	p9CompareGolden(t, "scoped_completion", b.String())
}

func TestChar_P9_EmptyState(t *testing.T) {
	e := NewAutocompleteEngine()
	state := &model.AppState{Selections: *model.NewSelectionState()}
	var b strings.Builder
	for _, cmd := range []string{"cluster", "namespace", "project", "app", "appset", "context", "theme", "sort", "events", "delta-hint", "logs"} {
		b.WriteString(p9Answers(e, state, []string{":" + cmd + " ", ":" + cmd + " x", ":" + cmd + " on ", ":" + cmd + " name a"}))
	}
	p9CompareGolden(t, "empty_state", b.String())
}

func TestChar_P9_GetArgumentSuggestions(t *testing.T) {
	e := NewAutocompleteEngine()
	state := p9State(nil, nil, nil)
	var b strings.Builder
	for _, cmd := range []string{"cls", "NS", "proj", "apps", "as", "s", "theme", "sort", "events", "delta-hint", "ctx", "logs", "zzz", ""} {
		for _, p := range []string{"", "p", "D", "on"} {
			fmt.Fprintf(&b, "%q %q => %s\n", cmd, p, p9Format(e.GetArgumentSuggestions(cmd, p, state)))
		}
	}
	p9CompareGolden(t, "get_argument_suggestions", b.String())
}
