package config

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// Characterization tests for slice P12 (config helpers). They pin what
// ParseDefaultView, ToServerConfigForContext, GetCurrentServer and
// GetCurrentToken do today, so the refactor can show it changes nothing.
// None of them reads or writes a config file; each test still points
// ARGONAUT_CONFIG at a temp file so no mutant can touch the real one.

func p12IsolateConfig(t *testing.T) {
	t.Helper()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
}

type p12View struct{ view, scopeType, scopeValue, errMsg string }

func p12ParseView(input string) p12View {
	c := &ArgonautConfig{DefaultView: input}
	v, st, sv, e := c.ParseDefaultView()
	return p12View{v, st, sv, e}
}

func p12Malformed(input string) string {
	return fmt.Sprintf("Malformed default_view in config: %q\nValid options: apps, clusters, ns, proj, appset\nExample: default_view = \"cluster production\"", input)
}

type p12AliasDef struct{ view, drill, scope string }

func p12Aliases() map[string]p12AliasDef {
	apps := p12AliasDef{"apps", "", ""}
	clusters := p12AliasDef{"clusters", "namespaces", "cluster"}
	namespaces := p12AliasDef{"namespaces", "projects", "namespace"}
	projects := p12AliasDef{"projects", "apps", "project"}
	appsets := p12AliasDef{"applicationsets", "apps", "appset"}
	return map[string]p12AliasDef{
		"app": apps, "apps": apps, "application": apps, "applications": apps,
		"cluster": clusters, "clusters": clusters, "cls": clusters,
		"namespace": namespaces, "namespaces": namespaces, "ns": namespaces,
		"project": projects, "projects": projects, "proj": projects,
		"appset": appsets, "appsets": appsets, "applicationset": appsets, "applicationsets": appsets, "as": appsets,
	}
}

func TestChar_P12_ParseDefaultViewAliases(t *testing.T) {
	p12IsolateConfig(t)
	aliases := p12Aliases()
	if len(aliases) != 18 {
		t.Fatalf("table has %d aliases", len(aliases))
	}
	for alias, d := range aliases {
		p12CheckAlias(t, alias, d)
	}
}

// p12CheckAlias checks an alias alone, with an argument, with tabs and
// padding, and with extra words after the argument.
func p12CheckAlias(t *testing.T, alias string, d p12AliasDef) {
	t.Helper()
	if got := p12ParseView(alias); got != (p12View{d.view, "", "", ""}) {
		t.Errorf("%q: got %+v", alias, got)
	}
	wantArg := p12View{d.drill, d.scope, "prod", ""}
	if d.drill == "" {
		wantArg = p12View{d.view, "", "", ""}
	}
	for _, input := range []string{alias + " prod", "  " + alias + "\tprod  ", alias + " prod extra words"} {
		if got := p12ParseView(input); got != wantArg {
			t.Errorf("%q: got %+v, want %+v", input, got, wantArg)
		}
	}
}

type p12ViewCase struct {
	input string
	want  p12View
}

func p12ViewEdgeCases() []p12ViewCase {
	return []p12ViewCase{
		{"", p12View{}},
		{"   \t\n ", p12View{}},
		{"Clusters", p12View{errMsg: p12Malformed("Clusters")}},
		{"APPS", p12View{errMsg: p12Malformed("APPS")}},
		{"bogus", p12View{errMsg: p12Malformed("bogus")}},
		{"  bogus   with  args ", p12View{errMsg: p12Malformed("bogus   with  args")}},
		{"tree", p12View{errMsg: p12Malformed("tree")}},
		{"\"quoted\"", p12View{errMsg: p12Malformed("\"quoted\"")}},
		{"cluster  in-cluster", p12View{"namespaces", "cluster", "in-cluster", ""}},
		{"ns kube-system", p12View{"projects", "namespace", "kube-system", ""}},
		{"proj default", p12View{"apps", "project", "default", ""}},
		{"as my-set", p12View{"apps", "appset", "my-set", ""}},
		{"app my-app", p12View{"apps", "", "", ""}},
		{"apps\nsecond-line", p12View{"apps", "", "", ""}},
	}
}

func TestChar_P12_ParseDefaultViewEdges(t *testing.T) {
	p12IsolateConfig(t)
	for _, tc := range p12ViewEdgeCases() {
		if got := p12ParseView(tc.input); got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.input, got, tc.want)
		}
	}
}

func TestChar_P12_ParseDefaultViewNilConfig(t *testing.T) {
	p12IsolateConfig(t)
	var nilCfg *ArgonautConfig
	defer func() {
		if recover() == nil {
			t.Errorf("nil config: no panic")
		}
	}()
	nilCfg.ParseDefaultView()
}

// p12CLI is a CLI config with every lookup case. Contexts, servers and users
// with the same name appear twice: the first one must win.
func p12CLI() *ArgoCLIConfig {
	return &ArgoCLIConfig{Contexts: p12Contexts(), Servers: p12Servers(), Users: p12Users()}
}

func p12Contexts() []ArgoContext {
	return []ArgoContext{
		{Name: "ok", Server: "argo.example.com", User: "alice"},
		{Name: "plain", Server: "plain.example.com:8080", User: "alice"},
		{Name: "http", Server: "http://h.example.com", User: "alice"},
		{Name: "https", Server: "https://s.example.com", User: "alice"},
		{Name: "no-server", Server: "", User: "alice"},
		{Name: "dup-server", Server: "", User: "alice"},
		{Name: "dup-server", Server: "argo.example.com", User: "alice"},
		{Name: "unknown-server", Server: "missing.example.com", User: "alice"},
		{Name: "unknown-server-no-user", Server: "missing.example.com", User: ""},
		{Name: "no-user", Server: "argo.example.com", User: ""},
		{Name: "unknown-user", Server: "argo.example.com", User: "nobody"},
		{Name: "empty-token", Server: "argo.example.com", User: "bob"},
		{Name: "dup-user", Server: "argo.example.com", User: "carol"},
		{Name: "dup-server-config", Server: "twice.example.com", User: "alice"},
		{Name: "port-forward", Server: "port-forward", User: "alice"},
		{Name: "ok", Server: "second.example.com", User: "dave"},
	}
}

func p12Servers() []ArgoServer {
	return []ArgoServer{
		{Server: "argo.example.com", Insecure: true, GrpcWebRootPath: "/root"},
		{Server: "plain.example.com:8080", PlainText: true},
		{Server: "http://h.example.com", PlainText: false},
		{Server: "https://s.example.com", PlainText: true, GrpcWeb: true},
		{Server: "twice.example.com", Insecure: false, GrpcWebRootPath: "/first"},
		{Server: "twice.example.com", Insecure: true, GrpcWebRootPath: "/second"},
		{Server: "port-forward", Insecure: true},
		{Server: "second.example.com"},
	}
}

func p12Users() []ArgoUser {
	return []ArgoUser{
		{Name: "alice", AuthToken: "tok-alice"},
		{Name: "bob", AuthToken: ""},
		{Name: "carol", AuthToken: ""},
		{Name: "carol", AuthToken: "tok-carol-2"},
		{Name: "dave", AuthToken: "tok-dave"},
	}
}

type p12ServerCase struct {
	context string
	want    *model.Server
	err     string
}

func p12ServerCases() []p12ServerCase {
	return []p12ServerCase{
		{"ok", &model.Server{BaseURL: "https://argo.example.com", Token: "tok-alice", Insecure: true, GrpcWebRootPath: "/root"}, ""},
		{"plain", &model.Server{BaseURL: "http://plain.example.com:8080", Token: "tok-alice"}, ""},
		{"http", &model.Server{BaseURL: "http://h.example.com", Token: "tok-alice"}, ""},
		{"https", &model.Server{BaseURL: "https://s.example.com", Token: "tok-alice"}, ""},
		{"dup-server-config", &model.Server{BaseURL: "https://twice.example.com", Token: "tok-alice", GrpcWebRootPath: "/first"}, ""},
		{"port-forward", &model.Server{BaseURL: "https://port-forward", Token: "tok-alice", Insecure: true}, ""},
		{"missing", nil, "context \"missing\" not found in ArgoCD config"},
		{"", nil, "context \"\" not found in ArgoCD config"},
		{"no-server", nil, "no server specified for context \"no-server\""},
		{"dup-server", nil, "no server specified for context \"dup-server\""},
		{"unknown-server", nil, "server configuration not found for missing.example.com"},
		{"unknown-server-no-user", nil, "server configuration not found for missing.example.com"},
		{"no-user", nil, "no user specified for context \"no-user\""},
		{"unknown-user", nil, "no auth token found for user nobody in context \"unknown-user\""},
		{"empty-token", nil, "no auth token found for user bob in context \"empty-token\""},
		{"dup-user", nil, "no auth token found for user carol in context \"dup-user\""},
	}
}

// check compares a ToServerConfigForContext result with the case.
func (tc p12ServerCase) check(t *testing.T, got *model.Server, err error) {
	t.Helper()
	if tc.err != "" {
		if err == nil || err.Error() != tc.err || got != nil {
			t.Errorf("%s: got (%+v, %v), want error %q", tc.context, got, err, tc.err)
		}
		return
	}
	if err != nil || got == nil || *got != *tc.want {
		t.Errorf("%s: got (%+v, %v), want %+v", tc.context, got, err, tc.want)
	}
}

func TestChar_P12_ToServerConfigForContext(t *testing.T) {
	p12IsolateConfig(t)
	cfg := p12CLI()
	for _, tc := range p12ServerCases() {
		got, err := cfg.ToServerConfigForContext(tc.context)
		tc.check(t, got, err)
	}
	got, err := (&ArgoCLIConfig{}).ToServerConfigForContext("ok")
	p12ServerCase{context: "empty config", err: "context \"ok\" not found in ArgoCD config"}.check(t, got, err)
}

func TestChar_P12_ToServerConfigForContextFreshResult(t *testing.T) {
	p12IsolateConfig(t)
	cfg := p12CLI()
	first, err := cfg.ToServerConfigForContext("ok")
	if err != nil {
		t.Fatal(err)
	}
	first.Token = "changed"
	first.BaseURL = "changed"
	second, _ := cfg.ToServerConfigForContext("ok")
	if second.Token != "tok-alice" || second.BaseURL != "https://argo.example.com" || first == second {
		t.Errorf("results share memory: %+v", second)
	}
	if cfg.Servers[0].Server != "argo.example.com" || cfg.Users[0].AuthToken != "tok-alice" || cfg.Contexts[0].Server != "argo.example.com" {
		t.Errorf("config changed: %+v", cfg)
	}
}

// p12LookupCase is one current context and the result or error text that
// GetCurrentServer or GetCurrentToken gives for it.
type p12LookupCase struct {
	current string
	want    string
	err     string
}

// check compares a lookup result with the case.
func (tc p12LookupCase) check(t *testing.T, got string, err error) {
	t.Helper()
	if tc.err != "" {
		if err == nil || err.Error() != tc.err || got != "" {
			t.Errorf("%q: got (%q, %v), want error %q", tc.current, got, err, tc.err)
		}
		return
	}
	if err != nil || got != tc.want {
		t.Errorf("%q: got (%q, %v), want %q", tc.current, got, err, tc.want)
	}
}

func TestChar_P12_GetCurrentServer(t *testing.T) {
	p12IsolateConfig(t)
	cases := []p12LookupCase{
		{"ok", "argo.example.com", ""},
		{"http", "http://h.example.com", ""},
		{"port-forward", "port-forward", ""},
		{"", "", "no current context set in ArgoCD config"},
		{"missing", "", "context missing not found in ArgoCD config"},
		{"no-server", "", "no server specified for context no-server"},
		{"dup-server", "", "no server specified for context dup-server"},
		{"unknown-server", "missing.example.com", ""},
		{"no-user", "argo.example.com", ""},
	}
	for _, tc := range cases {
		cfg := p12CLI()
		cfg.CurrentContext = tc.current
		got, err := cfg.GetCurrentServer()
		tc.check(t, got, err)
	}
	_, err := (&ArgoCLIConfig{CurrentContext: "ok"}).GetCurrentServer()
	p12LookupCase{current: "ok", err: "context ok not found in ArgoCD config"}.check(t, "", err)
}

func p12TokenCases() []p12LookupCase {
	return []p12LookupCase{
		{"ok", "tok-alice", ""},
		{"unknown-server", "tok-alice", ""},
		{"no-server", "tok-alice", ""},
		{"", "", "no current context set in ArgoCD config"},
		{"missing", "", "no user specified for context missing"},
		{"no-user", "", "no user specified for context no-user"},
		{"unknown-server-no-user", "", "no user specified for context unknown-server-no-user"},
		{"unknown-user", "", "user nobody not found in ArgoCD config"},
		{"empty-token", "", "no auth token found for user bob. Please run 'argocd login' to authenticate"},
		{"dup-user", "", "no auth token found for user carol. Please run 'argocd login' to authenticate"},
	}
}

func TestChar_P12_GetCurrentToken(t *testing.T) {
	p12IsolateConfig(t)
	for _, tc := range p12TokenCases() {
		cfg := p12CLI()
		cfg.CurrentContext = tc.current
		got, err := cfg.GetCurrentToken()
		tc.check(t, got, err)
	}
	// The first context named "ok" wins: its user is alice, not dave.
	cfg := p12CLI()
	cfg.CurrentContext = "ok"
	cfg.Users = []ArgoUser{{Name: "dave", AuthToken: "tok-dave"}}
	got, err := cfg.GetCurrentToken()
	p12LookupCase{current: "ok", err: "user alice not found in ArgoCD config"}.check(t, got, err)
}
