package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type a2Server struct {
	log       *charAPILog
	url       string
	mu        sync.Mutex
	manifests map[string]charAPIAnswer
}

func a2API(t *testing.T) *a2Server {
	t.Helper()
	_, log := charAPI(t)
	s := &a2Server{log: log, manifests: map[string]charAPIAnswer{}}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *a2Server) answerManifests(revision string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.manifests[revision] = charAPIAnswer{status: status, body: body}
}

func (s *a2Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	a, ok := s.manifests[r.URL.Query().Get("revision")]
	s.mu.Unlock()
	if !ok || !strings.HasSuffix(r.URL.Path, "/manifests") {
		s.log.serve(w, r)
		return
	}
	s.log.mu.Lock()
	s.log.requests = append(s.log.requests, charAPIRequest{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery})
	s.log.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(a.status)
	_, _ = io.WriteString(w, a.body)
}

func (s *a2Server) requests() string {
	text := s.log.String()
	if text == "" {
		return "requests: none\n"
	}
	return "requests:\n" + charIndent(text)
}

type a2RealTools struct {
	sh, cat, ls, git string
}

var (
	a2ToolsOnce sync.Once
	a2Real      a2RealTools
	a2ToolsErr  error
)

func a2LookTools(t *testing.T) a2RealTools {
	t.Helper()
	a2ToolsOnce.Do(func() {
		paths := make([]string, 4)
		for i, name := range []string{"sh", "cat", "ls", "git"} {
			p, err := exec.LookPath(name)
			if err != nil {
				a2ToolsErr = err
				return
			}
			paths[i], _ = filepath.Abs(p)
		}
		a2Real = a2RealTools{sh: paths[0], cat: paths[1], ls: paths[2], git: paths[3]}
	})
	if a2ToolsErr != nil {
		t.Fatalf("look up the real tools: %v", a2ToolsErr)
	}
	return a2Real
}

type a2Env struct {
	t             *testing.T
	s             *a2Server
	real          a2RealTools
	bin, out, tmp string
}

func a2NewEnv(t *testing.T) *a2Env {
	t.Helper()
	e := &a2Env{t: t, s: a2API(t), real: a2LookTools(t), bin: t.TempDir(), out: t.TempDir(), tmp: t.TempDir()}
	e.link("git", e.real.git)
	e.script("sh", "[ \"$1\" = -lc ] || { echo \"sh called without -lc: $*\" >&2; exit 97; }\nshift\nPATH=/nonexistent exec "+shellEscape(e.real.sh)+" -c \"$@\"")
	e.script("less", "printf '%s\\n' \"$*\" > {out}/less.args; {cat} > {out}/less.in; {ls} -1 {tmp} > {out}/less.tmp")
	t.Setenv("PATH", e.bin)
	t.Setenv("TMPDIR", e.tmp)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	return e
}

func (e *a2Env) link(name, target string) {
	e.t.Helper()
	if err := os.Symlink(target, filepath.Join(e.bin, name)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *a2Env) script(name, body string) string {
	e.t.Helper()
	r := strings.NewReplacer("{out}", shellEscape(e.out), "{tmp}", shellEscape(e.tmp),
		"{cat}", shellEscape(e.real.cat), "{ls}", shellEscape(e.real.ls))
	path := filepath.Join(e.bin, name)
	_ = os.Remove(path)
	if err := os.WriteFile(path, []byte("#!"+e.real.sh+"\n"+r.Replace(body)+"\n"), 0o755); err != nil {
		e.t.Fatal(err)
	}
	return path
}

var a2TempName = regexp.MustCompile(`(current|predicted|rollback)-[0-9]+\.yaml`)

func (e *a2Env) scrub(text string) string {
	text = a2TempName.ReplaceAllString(text, "$1-N.yaml")
	return strings.NewReplacer(e.tmp, "<tmp>", strings.TrimPrefix(e.tmp, "/"), "<tmp>",
		e.bin, "<bin>", e.out, "<out>", e.s.url, "<srv>", strings.TrimPrefix(e.s.url, "http://"), "<host>").Replace(text)
}

func (e *a2Env) read(name string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(e.out, name))
	return string(data), err == nil
}

func (e *a2Env) tools() string {
	var b strings.Builder
	for _, name := range []string{"fmt", "delta", "viewer", "less"} {
		args, ok := e.read(name + ".args")
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "%s ran with: %s", name, args)
		b.WriteString(e.recorded(name+".tmp", "saw in TMPDIR"))
		b.WriteString(e.recorded(name+".in", "read"))
	}
	if b.Len() == 0 {
		return "tools: none ran\n"
	}
	return "tools:\n" + charIndent(b.String())
}

func (e *a2Env) recorded(name, label string) string {
	text, ok := e.read(name)
	if !ok {
		return ""
	}
	if strings.TrimSpace(text) == "" {
		return label + ": nothing\n"
	}
	return label + ":\n" + charIndent(text)
}

func (e *a2Env) tempFiles() string {
	entries, err := os.ReadDir(e.tmp)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(entries) == 0 {
		return "temp files left: none\n"
	}
	var files []string
	for _, entry := range entries {
		data, _ := os.ReadFile(filepath.Join(e.tmp, entry.Name()))
		content := "(empty)\n"
		if len(data) > 0 {
			content = string(data)
		}
		files = append(files, e.scrub(entry.Name())+":\n"+charIndent(content))
	}
	sort.Strings(files)
	return "temp files left:\n" + charIndent(strings.Join(files, ""))
}

func a2GitExits2(e *a2Env, m *Model) {
	e.script("git", "echo 'fatal: fake git'; exit 2")
}

func a2NoGit(e *a2Env, m *Model) {
	if err := os.Remove(filepath.Join(e.bin, "git")); err != nil {
		e.t.Fatal(err)
	}
}

func a2Delta(e *a2Env, m *Model) {
	e.script("delta", "printf '%s\\n' \"$*\" > {out}/delta.args; {ls} -1 {tmp} > {out}/delta.tmp; "+
		"printf 'Δ %s/current.yaml ⟶ predicted\\n' {tmp}; echo 'delta body:'; {cat}")
}

func a2Formatter(body string) func(e *a2Env, m *Model) {
	return func(e *a2Env, m *Model) {
		path := e.script("fmt-tool", "printf '%s\\n' \"$*\" > {out}/fmt.args; {ls} -1 {tmp} > {out}/fmt.tmp; "+body)
		m.config.Diff.Formatter = shellEscape(path) + " --flag"
	}
}

var (
	a2FormatterOK    = a2Formatter("echo 'formatted:'; {cat}")
	a2FormatterFails = a2Formatter("echo 'formatter broke'; exit 3")
	a2FormatterBlank = a2Formatter("{cat} > /dev/null; echo '  '")
)

func a2SetViewer(e *a2Env, m *Model) {
	path := e.script("viewer", "printf '%s\\n' \"$*\" > {out}/viewer.args; {ls} -1 {tmp} > {out}/viewer.tmp; {cat} \"$1\" \"$2\" > {out}/viewer.in")
	m.config.Diff.Viewer = shellEscape(path) + " {left} {right}"
}

func a2BadTmp(e *a2Env, m *Model) {
	path := filepath.Join(e.out, "not-a-dir")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	e.t.Setenv("TMPDIR", path)
}

func a2Both(steps ...func(e *a2Env, m *Model)) func(e *a2Env, m *Model) {
	return func(e *a2Env, m *Model) {
		for _, step := range steps {
			step(e, m)
		}
	}
}

func a2Answer(route string, status int, body string) func(e *a2Env, m *Model) {
	return func(e *a2Env, m *Model) { e.s.log.answer(route, status, body) }
}

func a2Model(s *a2Server) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Server = &model.Server{BaseURL: s.url, Token: "char-token"}
	m.switchEpoch = 2
	return m
}

func a2DeltaSeams(t *testing.T) {
	t.Helper()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	onPath, env, tick := deltaOnPath, detectInstallEnv, deltaHintTick
	t.Cleanup(func() { deltaOnPath, detectInstallEnv, deltaHintTick = onPath, env, tick })
	deltaOnPath = func() bool { return true }
	detectInstallEnv = func() installEnv { return installEnv{GOOS: "linux", OSID: "debian"} }
	deltaHintTick = func() tea.Cmd { return func() tea.Msg { return deltaHintExpiredMsg{} } }
}

func a2Logs(l *a1LogBuffer) string {
	var out []string
	for _, line := range strings.Split(l.text(), "\n") {
		if strings.Contains(line, "component=rollback") {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

type a2Shot struct {
	name   string
	setup  func(e *a2Env, m *Model)
	build  func(m *Model) tea.Cmd
	then   string
	change func(e *a2Env, m *Model)
	update bool
}

func a2RunShots(t *testing.T, shots []a2Shot, build func(m *Model) tea.Cmd) string {
	t.Helper()
	a1ShortDelays(t)
	a2DeltaSeams(t)
	var b strings.Builder
	for _, sc := range shots {
		b.WriteString(a2RunShot(t, sc, build))
	}
	return b.String()
}

func a2RunShot(t *testing.T, sc a2Shot, build func(m *Model) tea.Cmd) string {
	t.Helper()
	e := a2NewEnv(t)
	logs := a1Logs(t)
	m := a2Model(e.s)
	if sc.setup != nil {
		sc.setup(e, m)
	}
	if sc.build != nil {
		build = sc.build
	}
	block, cmd := a1Build(t, m, sc.name, func() tea.Cmd { return build(m) })
	var b strings.Builder
	b.WriteString(block)
	if sc.change != nil {
		sc.change(e, m)
		b.WriteString("then: " + sc.then + "\n")
	}
	if cmd != nil {
		msg := charRunWithTimeout(t, cmd)
		b.WriteString(a1Msg("run", msg))
		b.WriteString(e.s.requests() + e.tools() + e.tempFiles() + a2Logs(logs))
		if sc.update {
			b.WriteString(charStep(t, m, msg))
		}
	}
	return e.scrub(b.String()) + "\n"
}

func a2Golden(t *testing.T, name, transcript string) {
	t.Helper()
	compareWithGolden(t, "char_a2_"+name, transcript)
}

func a2Manifest(kind, name, value string) string {
	return fmt.Sprintf("{\"apiVersion\":\"v1\",\"kind\":%q,\"metadata\":{\"name\":%q,\"namespace\":\"web\"},\"data\":{\"value\":%q}}", kind, name, value)
}

func a2Item(group, kind, ns, name, live, desired string) api.ManagedResourceDiff {
	d := api.ManagedResourceDiff{Group: group, Kind: kind, Namespace: ns, Name: name}
	if live != "" {
		d.NormalizedLiveState = a2Manifest(kind, name, live)
	}
	if desired != "" {
		d.PredictedLiveState = a2Manifest(kind, name, desired)
	}
	return d
}

func a2Hook(d api.ManagedResourceDiff) api.ManagedResourceDiff {
	d.Hook = true
	return d
}

const a2DiffRoute = "GET /api/v1/applications/web/managed-resources"

func a2Diffs(items ...api.ManagedResourceDiff) func(e *a2Env, m *Model) {
	body, _ := json.Marshal(map[string]any{"items": items})
	return a2Answer(a2DiffRoute, http.StatusOK, string(body))
}

var (
	a2TeamA = charApps()[0].AppNamespace
	a2TeamB = charApps()[3].AppNamespace
)

func a2Switched(e *a2Env, m *Model) { m.switchEpoch = 3 }

func a2NoServer(e *a2Env, m *Model) { m.state.Server = nil }

func a2Resized(e *a2Env, m *Model) { m.state.Terminal.Cols = 120 }

func a2Errors(fail func(status int, body string) func(e *a2Env, m *Model)) []a2Shot {
	return []a2Shot{
		{name: "401", setup: fail(http.StatusUnauthorized, a1ArgoError(16, "invalid session: token is expired")), update: true},
		{name: "403", setup: fail(http.StatusForbidden, a1ArgoError(7, "permission denied"))},
		{name: "500", setup: fail(http.StatusInternalServerError, a1ArgoError(13, "internal error"))},
		{name: "500, context switched after the build", setup: fail(http.StatusInternalServerError, a1ArgoError(13, "internal error")),
			then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
	}
}

func a2NoServerShots() []a2Shot {
	return []a2Shot{
		{name: "no server", setup: a2NoServer, update: true},
		{name: "no server, context switched after the build", setup: a2NoServer,
			then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
	}
}

func a2Tail(answer func(e *a2Env, m *Model)) []a2Shot {
	return []a2Shot{
		{name: "git exits 2", setup: a2Both(answer, a2GitExits2), update: true},
		{name: "git missing from PATH", setup: a2Both(answer, a2NoGit)},
		{name: "temp files cannot be written", setup: a2Both(answer, a2BadTmp)},
		{name: "viewer set", setup: a2Both(answer, a2SetViewer, a2Delta)},
		{name: "viewer set after the build", setup: answer, then: "config.Diff.Viewer set", change: a2SetViewer},
		{name: "formatter set", setup: a2Both(answer, a2FormatterOK, a2Delta)},
		{name: "formatter fails", setup: a2Both(answer, a2FormatterFails)},
		{name: "formatter prints only blanks", setup: a2Both(answer, a2FormatterBlank)},
		{name: "delta found", setup: a2Both(answer, a2Delta), update: true},
		{name: "delta found, terminal resized after the build", setup: a2Both(answer, a2Delta),
			then: "Terminal.Cols 100 -> 120", change: a2Resized},
		{name: "server dropped after the build", setup: answer, then: "state.Server -> nil", change: a2NoServer},
		{name: "context switched after the build", setup: answer, then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
		{name: "git exits 2, context switched after the build", setup: a2Both(answer, a2GitExits2), then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
		{name: "temp files cannot be written, context switched after the build", setup: a2Both(answer, a2BadTmp), then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
	}
}

func a2Join(groups ...[]a2Shot) []a2Shot {
	var out []a2Shot
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

func a2DiffFails(status int, body string) func(e *a2Env, m *Model) {
	return a2Answer(a2DiffRoute, status, body)
}

var a2MixedDiffs = a2Diffs(
	a2Item("", "ConfigMap", "web", "web-config", "blue", "green"),
	a2Item("apps", "Deployment", "web", "web", "same", "same"),
	a2Hook(a2Item("batch", "Job", "web", "migrate", "old-hook", "new-hook")),
	a2Item("", "Service", "web", "web-svc", "only-live", ""),
	a2Item("", "Secret", "web", "web-secret", "", "only-desired"),
)

var a2OneChange = a2Diffs(a2Item("", "ConfigMap", "web", "web-config", "blue", "green"))

func TestChar_A2_StartDiffSession(t *testing.T) {
	teamA := func(m *Model) tea.Cmd { return m.startDiffSession("web", a2TeamA) }
	shots := a2Join(a2NoServerShots(), []a2Shot{
		{name: "diff of web in team-b (last listed): a hook, an identical, a live-only and a desired-only resource", setup: a2MixedDiffs, update: true},
		{name: "diff of web in team-a (first listed)", setup: a2MixedDiffs, build: teamA},
		{name: "only the live side", setup: a2Diffs(a2Item("", "Service", "web", "web-svc", "only-live", ""))},
		{name: "only the desired side", setup: a2Diffs(a2Item("", "Secret", "web", "web-secret", "", "only-desired"))},
		{name: "only a hook resource", setup: a2Diffs(a2Hook(a2Item("batch", "Job", "web", "migrate", "old-hook", "new-hook")))},
		{name: "only identical resources", setup: a2Diffs(a2Item("apps", "Deployment", "web", "web", "same", "same"))},
		{name: "no resources", setup: a2Answer(a2DiffRoute, http.StatusOK, "{\"items\":[]}")},
		{name: "a manifest moves between resources: equal files, empty diff", setup: a2Diffs(
			a2Item("", "ConfigMap", "web", "web-config", "moved", ""),
			a2Item("other", "ConfigMap", "web", "web-config", "", "moved"))},
	}, a2Errors(a2DiffFails), a2Tail(a2OneChange))
	a2Golden(t, "diff", a2RunShots(t, shots, func(m *Model) tea.Cmd { return m.startDiffSession("web", a2TeamB) }))
}

var a2Target = ResourceIdentifier{AppName: "web", AppNamespace: a2TeamB, Group: "apps", Kind: "Deployment", Namespace: "web", Name: "web"}

var a2NearMisses = []api.ManagedResourceDiff{
	a2Item("", "Deployment", "web", "web", "core-live", "core-desired"),
	a2Item("apps", "StatefulSet", "web", "web", "sts-live", "sts-desired"),
	a2Item("apps", "Deployment", "web", "web-2", "web2-live", "web2-desired"),
	a2Item("apps", "Deployment", "other", "web", "other-live", "other-desired"),
}

var a2ExactMatch = a2Diffs(append(append([]api.ManagedResourceDiff{}, a2NearMisses...),
	a2Item("apps", "Deployment", "web", "web", "first-live", "first-desired"),
	a2Item("apps", "Deployment", "web", "web", "second-live", "second-desired"))...)

func a2ResourceDiff(res ResourceIdentifier) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.startResourceDiffSession(res) }
}

func TestChar_A2_StartResourceDiffSession(t *testing.T) {
	teamA := a2Target
	teamA.AppNamespace = a2TeamA
	clusterScoped := ResourceIdentifier{AppName: "web", AppNamespace: a2TeamB, Group: "rbac.authorization.k8s.io", Kind: "ClusterRole", Name: "admin"}
	exact := func(live, desired string) api.ManagedResourceDiff {
		return a2Item("apps", "Deployment", "web", "web", live, desired)
	}
	shots := a2Join(a2NoServerShots(), []a2Shot{
		{name: "the first exact match among diffs that differ in group, kind, name or namespace (web in team-b)", setup: a2ExactMatch, update: true},
		{name: "web in team-a (first listed)", setup: a2ExactMatch, build: a2ResourceDiff(teamA)},
		{name: "no match", setup: a2Diffs(a2NearMisses...)},
		{name: "the match is a hook", setup: a2Diffs(a2Hook(exact("hook-live", "hook-desired")))},
		{name: "the match is identical", setup: a2Diffs(exact("same", "same"))},
		{name: "the match has only the live side", setup: a2Diffs(exact("only-live", ""))},
		{name: "the match has only the desired side", setup: a2Diffs(exact("", "only-desired"))},
		{name: "cluster-scoped resource: title without a namespace", build: a2ResourceDiff(clusterScoped),
			setup: a2Both(a2Diffs(a2Item("rbac.authorization.k8s.io", "ClusterRole", "", "admin", "view", "edit")), a2Delta)},
	}, a2Errors(a2DiffFails), a2Tail(a2ExactMatch))
	a2Golden(t, "resource_diff", a2RunShots(t, shots, a2ResourceDiff(a2Target)))
}

const a2AppRoute = "GET /api/v1/applications/web"

const a2AppThree = "{\"metadata\":{\"name\":\"web\",\"namespace\":\"team-b\"},\"spec\":{\"syncPolicy\":{\"automated\":{\"prune\":true}}}," +
	"\"status\":{\"sync\":{\"status\":\"Synced\",\"revision\":\"ccc3333\",\"revisions\":[\"zzz9999\"]},\"history\":[" +
	"{\"id\":1,\"revision\":\"aaa1111\",\"deployedAt\":\"2026-08-01T10:00:00Z\",\"initiatedBy\":{\"username\":\"ann\"}}," +
	"{\"id\":2,\"revision\":\"bbb2222\",\"deployedAt\":\"2026-08-02T10:00:00Z\",\"initiatedBy\":{\"automated\":true}}," +
	"{\"id\":3,\"revision\":\"ccc3333\",\"deployedAt\":\"2026-08-03T10:00:00Z\",\"deployStartedAt\":\"2026-08-03T09:59:00Z\"," +
	"\"initiatedBy\":{\"username\":\"bob\"},\"source\":{\"repoURL\":\"https://git.example/web.git\",\"path\":\"deploy\",\"targetRevision\":\"main\"}}]}}"

const a2AppOne = "{\"metadata\":{\"name\":\"web\"},\"spec\":{\"syncPolicy\":{\"automated\":{\"enabled\":false}}}," +
	"\"status\":{\"sync\":{\"status\":\"Unknown\"},\"history\":[{\"id\":7,\"revision\":\"fff7777\",\"deployedAt\":\"2026-08-07T10:00:00Z\"}]}}"

const a2AppNone = "{\"metadata\":{\"name\":\"web\"},\"spec\":{},\"status\":{\"sync\":{\"status\":\"Synced\",\"revisions\":[\"ddd4444\",\"eee5555\"]}}}"

func a2AppFails(status int, body string) func(e *a2Env, m *Model) {
	return a2Answer(a2AppRoute, status, body)
}

func TestChar_A2_StartRollbackSession(t *testing.T) {
	app := func(body string) func(e *a2Env, m *Model) { return a2Answer(a2AppRoute, http.StatusOK, body) }
	shots := a2Join(a2NoServerShots(), []a2Shot{
		{name: "history of 3 for web in team-b (last listed), revision and revisions set, auto-sync on", setup: app(a2AppThree), update: true},
		{name: "web in team-a (first listed)", setup: app(a2AppThree),
			build: func(m *Model) tea.Cmd { return m.startRollbackSession("web", a2TeamA) }},
		{name: "history of 1, no revision, auto-sync turned off", setup: app(a2AppOne)},
		{name: "history of 0, revisions only, no sync policy", setup: app(a2AppNone)},
		{name: "answer is not JSON", setup: app("not json")},
	}, a2Errors(a2AppFails), []a2Shot{
		{name: "server dropped after the build", setup: app(a2AppThree), then: "state.Server -> nil", change: a2NoServer},
		{name: "context switched after the build", setup: app(a2AppThree), then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
	})
	a2Golden(t, "rollback_session", a2RunShots(t, shots, func(m *Model) tea.Cmd { return m.startRollbackSession("web", a2TeamB) }))
}

func a2WithRollback(e *a2Env, m *Model) {
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{
		AppName:      "web",
		AppNamespace: a2TeamB,
		Rows: []model.RollbackRow{
			{ID: 3, Revision: "ccc3333"}, {ID: 2, Revision: "bbb2222"}, {ID: 1, Revision: "aaa1111"},
		},
		CurrentRevision: "ccc3333",
		Mode:            "list",
		Watch:           true,
	}
}

const a2MetaRoute = "GET /api/v1/applications/web/revisions/bbb2222/metadata"

func TestChar_A2_LoadRevisionMetadata(t *testing.T) {
	meta := a2Both(a2WithRollback, a2Answer(a2MetaRoute, http.StatusOK,
		"{\"author\":\"ann <ann@example.com>\",\"date\":\"2026-08-02T09:00:00Z\",\"message\":\"bump web\",\"tags\":[\"v1.1.0\"]}"))
	fails := a2Both(a2WithRollback, a2Answer(a2MetaRoute, http.StatusInternalServerError, a1ArgoError(13, "internal error")))
	shots := []a2Shot{
		{name: "no server", setup: a2Both(a2WithRollback, a2NoServer), update: true},
		{name: "no server, epoch 0", setup: a2Both(a2WithRollback, a2NoServer, func(e *a2Env, m *Model) { m.switchEpoch = 0 }), update: true},
		{name: "row 1 of web in team-b (last listed)", setup: meta, update: true},
		{name: "row 1 of web in team-a (first listed)", setup: meta,
			build: func(m *Model) tea.Cmd { return m.loadRevisionMetadata("web", 1, "bbb2222", a2TeamA) }},
		{name: "500", setup: fails, update: true},
		{name: "401", setup: a2Both(a2WithRollback, a2Answer(a2MetaRoute, http.StatusUnauthorized, a1ArgoError(16, "invalid session: token is expired")))},
		{name: "500, context switched after the build", setup: fails, then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
		{name: "server dropped after the build", setup: meta, then: "state.Server -> nil", change: a2NoServer},
		{name: "context switched after the build", setup: meta, then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
	}
	a2Golden(t, "revision_metadata", a2RunShots(t, shots, func(m *Model) tea.Cmd { return m.loadRevisionMetadata("web", 1, "bbb2222", a2TeamB) }))
}

const (
	a2PatchRoute    = "PATCH /api/v1/applications/web"
	a2RollbackRoute = "POST /api/v1/applications/web/rollback"
)

func a2Rollback(ns *string, disableAutoSync bool) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		return m.executeRollback(model.RollbackRequest{ID: 2, Name: "web", AppNamespace: ns, Prune: true}, disableAutoSync)
	}
}

func a2RollbackAnswers(patch, rollback int) func(e *a2Env, m *Model) {
	body := func(status int) string {
		if status == http.StatusOK {
			return "{}"
		}
		if status == http.StatusUnauthorized {
			return a1ArgoError(16, "invalid session: token is expired")
		}
		return a1ArgoError(13, "internal error")
	}
	return a2Both(a2WithRollback, a2Answer(a2PatchRoute, patch, body(patch)), a2Answer(a2RollbackRoute, rollback, body(rollback)))
}

func a2WatchOff(e *a2Env, m *Model) { m.state.Rollback.Watch = false }

func a2WatchOn(e *a2Env, m *Model) { m.state.Rollback.Watch = true }

func TestChar_A2_ExecuteRollback(t *testing.T) {
	ok := a2RollbackAnswers(http.StatusOK, http.StatusOK)
	noDisable := a2Rollback(a2TeamB, false)
	shots := a2Join(a2NoServerShots(), []a2Shot{
		{name: "auto-sync disabled first, web in team-b (last listed), watch on", setup: ok, update: true},
		{name: "auto-sync disabled first, web in team-a (first listed)", setup: ok, build: a2Rollback(a2TeamA, true)},
		{name: "auto-sync left alone", setup: ok, build: noDisable},
		{name: "disabling auto-sync fails with 401", setup: a2RollbackAnswers(http.StatusUnauthorized, http.StatusOK), update: true},
		{name: "disabling auto-sync fails with 500", setup: a2RollbackAnswers(http.StatusInternalServerError, http.StatusOK), update: true},
		{name: "rollback fails with 401", setup: a2RollbackAnswers(http.StatusOK, http.StatusUnauthorized), update: true},
		{name: "rollback fails with 500", setup: a2RollbackAnswers(http.StatusOK, http.StatusInternalServerError), update: true},
		{name: "rollback fails with 401, auto-sync left alone", setup: a2RollbackAnswers(http.StatusOK, http.StatusUnauthorized), build: noDisable},
		{name: "rollback fails with 500, auto-sync left alone", setup: a2RollbackAnswers(http.StatusOK, http.StatusInternalServerError), build: noDisable},
		{name: "watch turned off after the build", setup: ok, then: "Rollback.Watch true -> false", change: a2WatchOff},
		{name: "watch off at the build, turned on after it", setup: a2Both(ok, a2WatchOff), then: "Rollback.Watch false -> true", change: a2WatchOn, update: true},
		{name: "no rollback state", setup: a2Both(ok, func(e *a2Env, m *Model) { m.state.Rollback = nil })},
		{name: "server dropped after the build", setup: ok, then: "state.Server -> nil", change: a2NoServer},
		{name: "500, context switched after the build", setup: a2RollbackAnswers(http.StatusOK, http.StatusInternalServerError),
			then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
		{name: "context switched after the build, watch off", setup: a2Both(ok, a2WatchOff),
			then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
	})
	a2Golden(t, "execute_rollback", a2RunShots(t, shots, a2Rollback(a2TeamB, true)))
}

const (
	a2Tag      = "v1.1.0"
	a2ShortSha = "abc1234"
	a2LongSha  = "0123456789abcdef0123456789abcdef01234567"
	a2OtherSha = "fedcba9876543210fedcba9876543210fedcba98"
)

func a2Manifests(revision string, docs ...string) func(e *a2Env, m *Model) {
	body, _ := json.Marshal(map[string]any{"manifests": docs})
	return func(e *a2Env, m *Model) { e.s.answerManifests(revision, http.StatusOK, string(body)) }
}

func a2ManifestsFail(revision string) func(e *a2Env, m *Model) {
	return func(e *a2Env, m *Model) {
		e.s.answerManifests(revision, http.StatusInternalServerError, a1ArgoError(13, "internal error"))
	}
}

var a2RevisionDiff = a2Both(a2WithRollback,
	a2Manifests(a2Tag, a2Manifest("ConfigMap", "web-config", "old-color"), "", a2Manifest("Service", "web-svc", "same")),
	a2Manifests(a2LongSha, a2Manifest("ConfigMap", "web-config", "new-color"), a2Manifest("Service", "web-svc", "same"), ""))

func a2RollbackDiff(ns *string, revision, current string) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.startRollbackDiffSession("web", ns, revision, current) }
}

func a2RevisionFails(status int, body string) func(e *a2Env, m *Model) {
	return a2Both(a2WithRollback, a2Manifests(a2LongSha, a2Manifest("ConfigMap", "web-config", "new-color")),
		func(e *a2Env, m *Model) { e.s.answerManifests(a2Tag, status, body) })
}

func TestChar_A2_StartRollbackDiffSession(t *testing.T) {
	same := a2Both(a2WithRollback,
		a2Manifests(a2OtherSha, a2Manifest("ConfigMap", "web-config", "same"), ""),
		a2Manifests(a2LongSha, "", a2Manifest("ConfigMap", "web-config", "same")))
	sameBuild := a2RollbackDiff(a2TeamB, a2OtherSha, a2LongSha)
	shots := a2Join(a2NoServerShots(), []a2Shot{
		{name: "web in team-b (last listed): empty manifests dropped, files removed before the pager", setup: a2RevisionDiff, update: true},
		{name: "web in team-a (first listed)", setup: a2RevisionDiff, build: a2RollbackDiff(a2TeamA, a2Tag, a2LongSha)},
		{name: "selected manifests fail at a tag", setup: a2Both(a2WithRollback, a2ManifestsFail(a2Tag))},
		{name: "selected manifests fail at a short sha", setup: a2Both(a2WithRollback, a2ManifestsFail(a2ShortSha)),
			build: a2RollbackDiff(a2TeamB, a2ShortSha, a2LongSha)},
		{name: "current manifests fail at a long sha", setup: a2Both(a2WithRollback, a2Manifests(a2Tag, a2Manifest("ConfigMap", "web-config", "old-color")), a2ManifestsFail(a2LongSha))},
		{name: "no changes", setup: same, build: sameBuild, update: true},
		{name: "no changes, context switched after the build", setup: same, build: sameBuild,
			then: "switchEpoch 2 -> 3", change: a2Switched, update: true},
		{name: "no changes, no rollback state", setup: a2Both(same, func(e *a2Env, m *Model) { m.state.Rollback = nil }), build: sameBuild, update: true},
	}, a2Errors(a2RevisionFails), a2Tail(a2RevisionDiff))
	a2Golden(t, "rollback_diff", a2RunShots(t, shots, a2RollbackDiff(a2TeamB, a2Tag, a2LongSha)))
}
