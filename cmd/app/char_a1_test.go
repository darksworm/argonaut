package main

// Characterization of slice A1: the commands that load and watch the app
// list and the resource tree (api_integration.go). Each command runs against
// the fake API of charAPI; a transcript pins the state the builder changed,
// the message the command returned, the requests in order and the log lines
// of the targets.

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/retry"
	"github.com/darksworm/argonaut/pkg/services"
)

// a1Wait bounds every wait on a goroutine or a channel of these tests.
const a1Wait = 5 * time.Second

// a1ShortDelays shortens the watch and retry delays until the test ends.
// The brief's env vars are set too, but the packages read them once at init,
// so the variables themselves are set as well.
func a1ShortDelays(t *testing.T) {
	t.Helper()
	t.Setenv("ARGONAUT_WATCH_BATCH_DRAIN", "20ms")
	t.Setenv("ARGONAUT_WATCH_RECONNECT_DELAY", "10ms")
	t.Setenv("ARGONAUT_RETRY_MAX_ATTEMPTS", "2")
	t.Setenv("ARGONAUT_RETRY_INITIAL_DELAY", "10ms")
	drain, reconnect := watchBatchDrain, watchReconnectDelay
	network, apiCfg := retry.NetworkConfig, retry.APIConfig
	timeouts := appcontext.DefaultTimeouts
	watchBatchDrain = 20 * time.Millisecond
	watchReconnectDelay = 10 * time.Millisecond
	for _, c := range []*retry.RetryConfig{&retry.NetworkConfig, &retry.APIConfig} {
		c.MaxAttempts = 2
		c.InitialDelay = 10 * time.Millisecond
	}
	t.Cleanup(func() {
		watchBatchDrain, watchReconnectDelay = drain, reconnect
		retry.NetworkConfig, retry.APIConfig = network, apiCfg
		appcontext.DefaultTimeouts = timeouts
	})
}

// a1LogBuffer holds what the default logger wrote; goroutines write to it.
type a1LogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *a1LogBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// a1Logs sends the default logger to a buffer at debug level until the test
// ends.
func a1Logs(t *testing.T) *a1LogBuffer {
	t.Helper()
	logs := &a1LogBuffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(logs, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return logs
}

// a1LogComponents are the components the targets log under. Lines of the
// retry, api and services components are left out: other goroutines write
// them at any time.
var a1LogComponents = []string{"component=api_integration", "component=watch", "component=ui"}

func (l *a1LogBuffer) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// take returns the pinned lines since the last call and empties the buffer.
func (l *a1LogBuffer) take(scrub *strings.Replacer) string {
	l.mu.Lock()
	text := l.buf.String()
	l.buf.Reset()
	l.mu.Unlock()
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if a1PinnedLine(line) {
			out = append(out, scrub.Replace(line))
		}
	}
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

func a1PinnedLine(line string) bool {
	for _, c := range a1LogComponents {
		if strings.Contains(line, c+" ") || strings.HasSuffix(line, c) {
			return true
		}
	}
	return false
}

// waitFor waits until a log line holds text, so a goroutine has got there.
func (l *a1LogBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(a1Wait)
	for !strings.Contains(l.text(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("no log line with %q within %s:\n%s", text, a1Wait, l.text())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// a1Server is the fake API of charAPI behind a server of its own that knows
// 2 more kinds of route: a held stream sends its canned body and then stays
// open until the client goes away; a slow route answers nothing until the
// client gives up, so the request times out.
type a1Server struct {
	log  *charAPILog
	url  string
	mu   sync.Mutex
	held map[string]bool
	slow map[string]bool
}

func a1API(t *testing.T) *a1Server {
	t.Helper()
	_, log := charAPI(t)
	s := &a1Server{log: log, held: map[string]bool{}, slow: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	t.Cleanup(srv.CloseClientConnections)
	s.url = srv.URL
	return s
}

func (s *a1Server) hold(route string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held[route] = true
}

func (s *a1Server) delay(route string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slow[route] = true
}

func (s *a1Server) serve(w http.ResponseWriter, r *http.Request) {
	route := r.Method + " " + r.URL.EscapedPath()
	s.mu.Lock()
	held, slow := s.held[route], s.slow[route]
	s.mu.Unlock()
	if slow {
		s.log.mu.Lock()
		s.log.requests = append(s.log.requests, charAPIRequest{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery})
		s.log.mu.Unlock()
		<-r.Context().Done()
		return
	}
	s.log.serve(w, r)
	if held {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
}

// scrub hides the random address of the server. It also prints the raw
// JSON type of a decode error as encoding/json v1 names it, so the golden
// does not depend on the toolchain's json version.
func (s *a1Server) scrub() *strings.Replacer {
	return strings.NewReplacer(s.url, "<srv>", strings.TrimPrefix(s.url, "http://"), "<host>",
		"[]jsontext.Value", "[]json.RawMessage")
}

// requests prints the requests from index from on, one per line.
func (s *a1Server) requests(from int) string {
	reqs := s.log.Requests()
	if len(reqs) == from {
		return "requests: none\n"
	}
	var b strings.Builder
	for _, r := range reqs[from:] {
		fmt.Fprintf(&b, "%s %s", r.Method, r.Path)
		if r.Query != "" {
			b.WriteString("?" + r.Query)
		}
		b.WriteString("\n")
	}
	return "requests:\n" + charIndent(b.String())
}

func (s *a1Server) mark() int { return len(s.log.Requests()) }

// waitForRequests waits until the server got n requests, so a stream is
// open before the test cancels it.
func (s *a1Server) waitForRequests(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(a1Wait)
	for s.mark() < n {
		if time.Now().After(deadline) {
			t.Fatalf("the server got %d requests within %s, want %d", s.mark(), a1Wait, n)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// a1Model is a fresh model with the standard fixture, in context 2, with a
// server that points at the fake API.
func a1Model(s *a1Server) *Model {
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

// a1Build calls a builder and returns its transcript block (the state it
// changed, whether a command came back) and the command.
func a1Build(t *testing.T, m *Model, head string, build func() tea.Cmd) (string, tea.Cmd) {
	t.Helper()
	r := charStepResult{head: "== build " + head + "\n", before: charDump(m), m: m}
	r.cmd = build()
	r.next = m
	return charBlock(t, r, charCmd(t, r.cmd, false)), r.cmd
}

// a1Msg prints a message the way charCmd prints one. The dump prints the
// Immediate message of a batch as a type name only, so it follows.
func a1Msg(label string, msg tea.Msg) string {
	out := label + ":\n" + charIndent(strings.TrimPrefix(charMsgHead(msg), "== "))
	if batch, ok := msg.(model.AppsBatchUpdateMsg); ok && batch.Immediate != nil {
		out += label + " immediate:\n" + charIndent(strings.TrimPrefix(charMsgHead(batch.Immediate), "== "))
	}
	return out
}

// a1Golden compares a transcript with its golden, with each JSON byte slice
// printed as one string instead of one line per byte.
func a1Golden(t *testing.T, name, transcript string) {
	t.Helper()
	compareWithGolden(t, "char_a1_"+name, a1CollapseBytes(transcript))
}

// a1CollapseBytes turns the "X.len = n" line of a byte slice whose name ends
// in JSON, and its n element lines, into one line X = "text".
func a1CollapseBytes(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		path, n, ok := a1BytesHead(lines[i])
		if !ok || i+n >= len(lines) {
			out = append(out, lines[i])
			continue
		}
		out = append(out, path+" = "+strconv.Quote(a1Bytes(lines[i+1:i+1+n])))
		i += n
	}
	return strings.Join(out, "\n")
}

// a1BytesHead reads a line "<path>JSON.len = n".
func a1BytesHead(line string) (string, int, bool) {
	path, value, found := strings.Cut(line, ".len = ")
	if !found || !strings.HasSuffix(path, "JSON") {
		return "", 0, false
	}
	n, err := strconv.Atoi(value)
	return path, n, err == nil
}

// a1Bytes reads the byte values of element lines "<path>[i] = b".
func a1Bytes(lines []string) string {
	var b []byte
	for _, line := range lines {
		_, value, _ := strings.Cut(line, "] = ")
		n, _ := strconv.Atoi(value)
		b = append(b, byte(n))
	}
	return string(b)
}

// a1Then applies a change between the build and the run of a command, and
// names it in the transcript.
func a1Then(m *Model, what string, change func(m *Model)) string {
	change(m)
	return "then: " + what + "\n"
}

// a1Shot is a scenario of a command that makes plain requests and returns.
type a1Shot struct {
	name   string
	setup  func(s *a1Server, m *Model)
	then   string
	change func(m *Model)
	update bool // send the message to Update after the run
}

// a1RunShots runs each scenario on a fresh server and model and returns the
// transcript.
func a1RunShots(t *testing.T, shots []a1Shot, build func(m *Model) tea.Cmd) string {
	t.Helper()
	var b strings.Builder
	for _, sc := range shots {
		b.WriteString(a1RunShot(t, sc, build))
	}
	return b.String()
}

// a1RunShot runs one scenario. A request timeout the scenario sets ends
// with it.
func a1RunShot(t *testing.T, sc a1Shot, build func(m *Model) tea.Cmd) string {
	t.Helper()
	timeouts := appcontext.DefaultTimeouts
	defer func() { appcontext.DefaultTimeouts = timeouts }()
	s := a1API(t)
	logs := a1Logs(t)
	m := a1Model(s)
	if sc.setup != nil {
		sc.setup(s, m)
	}
	scrub := s.scrub()
	block, cmd := a1Build(t, m, sc.name, func() tea.Cmd { return build(m) })
	var b strings.Builder
	b.WriteString(block)
	if sc.change != nil {
		b.WriteString(a1Then(m, sc.then, sc.change))
	}
	if cmd == nil {
		return b.String() + logs.take(scrub) + "\n"
	}
	from := s.mark()
	msg := charRunWithTimeout(t, cmd)
	b.WriteString(scrub.Replace(a1Msg("run", msg)))
	b.WriteString(scrub.Replace(s.requests(from)))
	b.WriteString(logs.take(scrub))
	if sc.update {
		b.WriteString(scrub.Replace(charStep(t, m, msg)))
	}
	return b.String() + "\n"
}

// a1ArgoError is the error body Argo CD sends.
func a1ArgoError(code int, message string) string {
	return fmt.Sprintf(`{"error":%q,"code":%d,"message":%q}`, message, code, message)
}

func a1Answer(route string, status int, body string) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) { s.log.answer(route, status, body) }
}

const a1ListRoute = "GET /api/v1/applications"

func TestChar_A1_StartLoadingApplications(t *testing.T) {
	a1ShortDelays(t)
	shots := []a1Shot{
		{name: "no server", setup: func(s *a1Server, m *Model) { m.state.Server = nil }},
		{name: "no server, context switched after the build", setup: func(s *a1Server, m *Model) { m.state.Server = nil },
			then: "switchEpoch 2 -> 3", change: func(m *Model) { m.switchEpoch = 3 }, update: true},
		{name: "apps listed"},
		{name: "apps listed, epoch 0", setup: func(s *a1Server, m *Model) { m.switchEpoch = 0 }},
		{name: "empty list", setup: a1Answer(a1ListRoute, http.StatusOK, `{"metadata":{"resourceVersion":"9"},"items":[]}`)},
		{name: "401", setup: a1Answer(a1ListRoute, http.StatusUnauthorized, a1ArgoError(16, "invalid session: token is expired"))},
		{name: "403", setup: a1Answer(a1ListRoute, http.StatusForbidden, a1ArgoError(7, "permission denied: applications, list"))},
		{name: "500, retried", setup: a1Answer(a1ListRoute, http.StatusInternalServerError, a1ArgoError(13, "internal error"))},
		{name: "400 with an auth word in a raw body", setup: a1Answer(a1ListRoute, http.StatusBadRequest, "invalid token")},
		{name: "timeout", setup: func(s *a1Server, m *Model) {
			s.delay(a1ListRoute)
			appcontext.SetRequestTimeout(150 * time.Millisecond)
		}},
		{name: "server dropped after the build", then: "state.Server -> nil", change: func(m *Model) { m.state.Server = nil }},
		{name: "context switched after the build", then: "switchEpoch 2 -> 3", change: func(m *Model) { m.switchEpoch = 3 }, update: true},
	}
	a1Golden(t, "load_apps", a1RunShots(t, shots, func(m *Model) tea.Cmd { return m.startLoadingApplications() }))
}

// a1TreeJSON is a resource tree of one deployment.
const a1TreeJSON = `{"nodes":[{"kind":"Deployment","name":"web","namespace":"web","version":"v1","group":"apps","uid":"dep-1","health":{"status":"Healthy"}}]}`

// a1AppJSON is an application with one resource status.
const a1AppJSON = `{"metadata":{"name":"web","namespace":"team-b"},"status":{"resources":[{"group":"apps","kind":"Deployment","namespace":"web","name":"web","status":"OutOfSync","version":"v1"}]}}`

const (
	a1TreeRoute = "GET /api/v1/applications/web/resource-tree"
	a1AppRoute  = "GET /api/v1/applications/web"
)

// a1TreeAnswers answers the tree and the app.
func a1TreeAnswers(s *a1Server, m *Model) {
	s.log.answer(a1TreeRoute, http.StatusOK, a1TreeJSON)
	s.log.answer(a1AppRoute, http.StatusOK, a1AppJSON)
}

func TestChar_A1_StartLoadingResourceTree(t *testing.T) {
	a1ShortDelays(t)
	apps := charApps()
	noNamespace := model.App{Name: "web", Sync: "Synced", Health: "Healthy"}
	app := apps[3]
	shots := []struct {
		app model.App
		a1Shot
	}{
		{app, a1Shot{name: "no server", setup: func(s *a1Server, m *Model) { m.state.Server = nil }, update: true}},
		{app, a1Shot{name: "tree of web in team-b (last listed)", setup: a1TreeAnswers}},
		{apps[0], a1Shot{name: "tree of web in team-a (first listed)", setup: a1TreeAnswers}},
		{noNamespace, a1Shot{name: "app without a namespace", setup: a1TreeAnswers}},
		{app, a1Shot{name: "app details fail", setup: a1Answer(a1TreeRoute, http.StatusOK, a1TreeJSON)}},
		{app, a1Shot{name: "app without resources", setup: func(s *a1Server, m *Model) {
			s.log.answer(a1TreeRoute, http.StatusOK, a1TreeJSON)
			s.log.answer(a1AppRoute, http.StatusOK, `{"metadata":{"name":"web"},"status":{"resources":[]}}`)
		}}},
		{app, a1Shot{name: "empty tree", setup: func(s *a1Server, m *Model) {
			s.log.answer(a1TreeRoute, http.StatusOK, "{}")
			s.log.answer(a1AppRoute, http.StatusOK, "{}")
		}}},
		{app, a1Shot{name: "401", setup: a1Answer(a1TreeRoute, http.StatusUnauthorized, a1ArgoError(16, "invalid session: token is expired"))}},
		{app, a1Shot{name: "403", setup: a1Answer(a1TreeRoute, http.StatusForbidden, a1ArgoError(7, "permission denied"))}},
		{app, a1Shot{name: "500, retried", setup: a1Answer(a1TreeRoute, http.StatusInternalServerError, a1ArgoError(13, "internal error"))}},
		{app, a1Shot{name: "timeout", setup: func(s *a1Server, m *Model) {
			s.delay(a1TreeRoute)
			appcontext.SetRequestTimeout(150 * time.Millisecond)
		}}},
		{app, a1Shot{name: "server dropped after the build", setup: a1TreeAnswers,
			then: "state.Server -> nil", change: func(m *Model) { m.state.Server = nil }}},
		{app, a1Shot{name: "context switched after the build", setup: a1TreeAnswers,
			then: "switchEpoch 2 -> 3", change: func(m *Model) { m.switchEpoch = 3 }, update: true}},
	}
	var b strings.Builder
	for _, sc := range shots {
		b.WriteString(a1RunShots(t, []a1Shot{sc.a1Shot}, func(m *Model) tea.Cmd { return m.startLoadingResourceTree(sc.app) }))
	}
	a1Golden(t, "load_tree", b.String())
}

// a1Event is one event of the app watch stream, as an SSE data line.
func a1Event(typ, name, ns, sync, health string) string {
	return fmt.Sprintf(`data: {"result":{"type":%q,"application":{"metadata":{"name":%q,"namespace":%q},"spec":{"project":"shop","destination":{"name":"prod","namespace":"web"}},"status":{"sync":{"status":%q},"health":{"status":%q},"resources":[{"group":"apps","kind":"Deployment","namespace":"web","name":"web","status":%q,"version":"v1"}]}}}}`+"\n\n",
		typ, name, ns, sync, health, sync)
}

const a1StreamRoute = "GET /api/v1/stream/applications"

// a1Events reads a watch channel until it closes.
func a1Events(t *testing.T, ch <-chan services.ArgoApiEvent) []services.ArgoApiEvent {
	t.Helper()
	var out []services.ArgoApiEvent
	timeout := time.After(a1Wait)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-timeout:
			t.Fatalf("the watch channel did not close within %s", a1Wait)
			return out
		}
	}
}

func a1PrintEvents(events []services.ArgoApiEvent) string {
	if len(events) == 0 {
		return "events: none\n"
	}
	var b strings.Builder
	for i, ev := range events {
		b.WriteString(charNonZero(charDumpValue(fmt.Sprintf("event[%d]", i), ev)))
	}
	return "events:\n" + charIndent(b.String())
}

// a1Filled returns a channel that holds the events; closed closes it.
func a1Filled(events []services.ArgoApiEvent, closed bool) chan services.ArgoApiEvent {
	ch := make(chan services.ArgoApiEvent, len(events)+1)
	for _, ev := range events {
		ch <- ev
	}
	if closed {
		close(ch)
	}
	return ch
}

// a1WatchShot is a scenario of the app watch: the stream answer and what
// happens to the events.
type a1WatchShot struct {
	name   string
	status int
	body   string
	update bool // consume the events and send the batch to Update
}

func TestChar_A1_StartWatchingApplications(t *testing.T) {
	a1ShortDelays(t)
	shots := []a1WatchShot{
		{name: "stream with an update of web in team-b and a delete", status: http.StatusOK, update: true,
			body: a1Event("MODIFIED", "web", "team-b", "Synced", "Healthy") + a1Event("DELETED", "worker", "argocd", "Synced", "Healthy")},
		{name: "stream with an update of web in team-a (first listed)", status: http.StatusOK, update: true,
			body: a1Event("MODIFIED", "web", "team-a", "OutOfSync", "Degraded")},
		{name: "empty stream", status: http.StatusOK},
		{name: "401", status: http.StatusUnauthorized, body: a1ArgoError(16, "invalid session: token is expired"), update: true},
		{name: "403", status: http.StatusForbidden, body: a1ArgoError(7, "permission denied"), update: true},
		{name: "500", status: http.StatusInternalServerError, body: a1ArgoError(13, "internal error"), update: true},
	}
	var b strings.Builder
	for _, sc := range shots {
		b.WriteString(a1RunWatch(t, sc))
	}
	b.WriteString(a1WatchNoServer(t))
	b.WriteString(a1WatchStaleStart(t))
	a1Golden(t, "watch_apps", b.String())
}

// a1WatchModel is a model whose last list had resource version 7, with the
// scope projects the builder gets.
func a1WatchModel(s *a1Server) (*Model, []string) {
	m := a1Model(s)
	m.lastResourceVersion = "7"
	m.watchGeneration = 4
	m.watchStartSequence = 3
	return m, []string{"shop", "batch"}
}

func a1RunWatch(t *testing.T, sc a1WatchShot) string {
	t.Helper()
	s := a1API(t)
	s.log.answer(a1StreamRoute, sc.status, sc.body)
	logs := a1Logs(t)
	scrub := s.scrub()
	m, projects := a1WatchModel(s)
	var b strings.Builder
	block, cmd := a1Build(t, m, sc.name+" (projects shop, batch; generation 5)", func() tea.Cmd {
		return m.startWatchingApplicationsWithConfig(projects, 5)
	})
	b.WriteString(block)
	b.WriteString(a1Then(m, "the caller's projects[0] -> \"changed\"", func(*Model) { projects[0] = "changed" }))
	msg := charRunWithTimeout(t, cmd)
	b.WriteString(a1Msg("run", msg))
	started := msg.(watchStartedMsg)
	events := a1Events(t, started.eventChan)
	started.cleanup()
	b.WriteString(scrub.Replace(a1PrintEvents(events)))
	b.WriteString(scrub.Replace(s.requests(0)))
	b.WriteString(logs.take(scrub))
	if sc.update && len(events) > 0 {
		m.watchChan = a1Filled(events, true)
		batch := charRunWithTimeout(t, m.consumeWatchEvents())
		b.WriteString(scrub.Replace(a1Msg("consumed", batch)))
		b.WriteString(scrub.Replace(charStep(t, m, batch)))
		logs.take(scrub)
	}
	return b.String() + "\n"
}

func a1WatchNoServer(t *testing.T) string {
	t.Helper()
	s := a1API(t)
	logs := a1Logs(t)
	m, projects := a1WatchModel(s)
	m.state.Server = nil
	block, _ := a1Build(t, m, "no server", func() tea.Cmd { return m.startWatchingApplicationsWithConfig(projects, 5) })
	return block + logs.take(s.scrub()) + "\n"
}

// a1WatchStaleStart builds 2 watches and runs the first: Update drops its
// start and calls its cleanup, which ends the held stream.
func a1WatchStaleStart(t *testing.T) string {
	t.Helper()
	s := a1API(t)
	s.hold(a1StreamRoute)
	logs := a1Logs(t)
	scrub := s.scrub()
	m, projects := a1WatchModel(s)
	var b strings.Builder
	block, first := a1Build(t, m, "first watch", func() tea.Cmd { return m.startWatchingApplicationsWithConfig(projects, 5) })
	b.WriteString(block)
	block, _ = a1Build(t, m, "second watch, not run", func() tea.Cmd { return m.startWatchingApplicationsWithConfig(nil, 6) })
	b.WriteString(block)
	b.WriteString(a1Then(m, "switchEpoch 2 -> 3", func(m *Model) { m.switchEpoch = 3 }))
	msg := charRunWithTimeout(t, first)
	b.WriteString(a1Msg("run first", msg))
	s.waitForRequests(t, 1)
	b.WriteString(charStep(t, m, msg))
	events := a1Events(t, msg.(watchStartedMsg).eventChan)
	b.WriteString(fmt.Sprintf("stream closed by the cleanup, events: %d\n", len(events)))
	b.WriteString(scrub.Replace(s.requests(0)))
	b.WriteString(logs.take(scrub))
	return b.String() + "\n"
}

// a1ArgonautErr builds an error as the client does for an HTTP status.
func a1ArgonautErr(category apperrors.ErrorCategory, code string, status int) *apperrors.ArgonautError {
	err := apperrors.New(category, code, "char failure")
	if status != 0 {
		err = err.WithContext("statusCode", status)
	}
	return err
}

func TestChar_A1_ClassifyWatchEvent(t *testing.T) {
	apps := charApps()
	updated := apps[3]
	updated.Health = "Degraded"
	statusOnly := apps[3]
	statusOnly.Sync = "Synced"
	resources := []api.ResourceStatus{{Group: "apps", Kind: "Deployment", Namespace: "web", Name: "web", Status: "OutOfSync", Version: "v1"}}
	wrapped := fmt.Errorf("failed to start watch stream: %w", a1ArgonautErr(apperrors.ErrorAPI, "SERVER_ERROR", 500))
	cases := []struct {
		name string
		ev   services.ArgoApiEvent
	}{
		{"app-updated, web in team-b, with resources", services.ArgoApiEvent{Type: "app-updated", App: &updated, Resources: resources}},
		{"app-updated, status only", services.ArgoApiEvent{Type: "app-updated", App: &statusOnly}},
		{"app-updated, no app", services.ArgoApiEvent{Type: "app-updated"}},
		{"app-deleted, web in team-a", services.ArgoApiEvent{Type: "app-deleted", AppName: "web", AppNamespace: charStr("team-a")}},
		{"app-deleted, no namespace", services.ArgoApiEvent{Type: "app-deleted", AppName: "web"}},
		{"app-deleted, no name", services.ArgoApiEvent{Type: "app-deleted", AppNamespace: charStr("team-a")}},
		{"apps-loaded", services.ArgoApiEvent{Type: "apps-loaded", Apps: apps[:2]}},
		{"apps-loaded, empty", services.ArgoApiEvent{Type: "apps-loaded", Apps: []model.App{}}},
		{"apps-loaded, nil", services.ArgoApiEvent{Type: "apps-loaded"}},
		{"status-change", services.ArgoApiEvent{Type: "status-change", Status: "Auth required"}},
		{"status-change, empty", services.ArgoApiEvent{Type: "status-change"}},
		{"auth-error", services.ArgoApiEvent{Type: "auth-error", Error: errors.New("token expired")}},
		{"auth-error, no error", services.ArgoApiEvent{Type: "auth-error"}},
		{"api-error, status 401 only", services.ArgoApiEvent{Type: "api-error", Error: a1ArgonautErr(apperrors.ErrorAPI, "X", 401)}},
		{"api-error, status 403 only", services.ArgoApiEvent{Type: "api-error", Error: a1ArgonautErr(apperrors.ErrorAPI, "X", 403)}},
		{"api-error, auth category only", services.ArgoApiEvent{Type: "api-error", Error: a1ArgonautErr(apperrors.ErrorAuth, "X", 0)}},
		{"api-error, code UNAUTHORIZED only", services.ArgoApiEvent{Type: "api-error", Error: a1ArgonautErr(apperrors.ErrorAPI, "UNAUTHORIZED", 0)}},
		{"api-error, code AUTHENTICATION_FAILED only", services.ArgoApiEvent{Type: "api-error", Error: a1ArgonautErr(apperrors.ErrorAPI, "AUTHENTICATION_FAILED", 0)}},
		{"api-error, status 500", services.ArgoApiEvent{Type: "api-error", Error: a1ArgonautErr(apperrors.ErrorAPI, "SERVER_ERROR", 500)}},
		{"api-error, wrapped status 500", services.ArgoApiEvent{Type: "api-error", Error: wrapped}},
		{"api-error, plain error with an auth word", services.ArgoApiEvent{Type: "api-error", Error: errors.New("access denied by proxy")}},
		{"api-error, plain error", services.ArgoApiEvent{Type: "api-error", Error: errors.New("connection reset")}},
		{"api-error, no error", services.ArgoApiEvent{Type: "api-error"}},
		{"unknown type", services.ArgoApiEvent{Type: "app-renamed", AppName: "web", Status: "x", Error: errors.New("x")}},
		{"empty type", services.ArgoApiEvent{}},
	}
	var b strings.Builder
	for _, c := range cases {
		b.WriteString("== " + c.name + " (epoch 6)\n")
		r := classifyWatchEvent(c.ev, 6)
		dump := charNonZero(charDumpValue("result", r))
		if dump == "" {
			dump = "result = empty\n"
		}
		if r.immediate != nil {
			dump += strings.TrimPrefix(charMsgHead(r.immediate), "== ")
		}
		b.WriteString(charIndent(dump) + "\n")
	}
	a1Golden(t, "classify", b.String())
}

// a1ConsumeModel is a model in context 4 whose watch has generation 2 and
// start sequence 7.
func a1ConsumeModel() *Model {
	m := NewModel(nil)
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.switchEpoch = 4
	m.watchGeneration = 2
	m.watchStartSequence = 7
	return m
}

func a1Update(app model.App) services.ArgoApiEvent {
	return services.ArgoApiEvent{Type: "app-updated", App: &app}
}

func a1Delete(name, ns string) services.ArgoApiEvent {
	return services.ArgoApiEvent{Type: "app-deleted", AppName: name, AppNamespace: charStr(ns)}
}

// a1Changed returns app i of the fixture with a new health.
func a1Changed(i int, health string) model.App {
	app := charApps()[i]
	app.Health = health
	return app
}

// a1ConsumeShot is a scenario of consumeWatchEvents: the watch state the
// command captures, and what changes before it runs.
type a1ConsumeShot struct {
	name   string
	setup  func(m *Model)
	then   string
	change func(m *Model)
	update bool
	repeat int // runs with a random select; every run must print the same
}

func TestChar_A1_ConsumeWatchEvents(t *testing.T) {
	a1ShortDelays(t)
	// A burst is read before the drain timer fires even on a loaded machine.
	watchBatchDrain = 250 * time.Millisecond
	ended := func(v bool) *atomic.Bool {
		b := new(atomic.Bool)
		b.Store(v)
		return b
	}
	closedDone := func() chan struct{} {
		d := make(chan struct{})
		close(d)
		return d
	}
	burst := []services.ArgoApiEvent{a1Update(a1Changed(3, "Degraded")), a1Delete("worker", "argocd"), a1Update(a1Changed(1, "Healthy"))}
	shots := []a1ConsumeShot{
		{name: "no channel"},
		{name: "channel closed", setup: func(m *Model) { m.watchChan = a1Filled(nil, true) }},
		{name: "one update of web in team-b, then the drain timer", update: true,
			setup: func(m *Model) { m.watchChan = a1Filled(burst[:1], false) }},
		{name: "burst of update, delete, update, then closed", update: true,
			setup: func(m *Model) { m.watchChan = a1Filled(burst, true) }},
		{name: "burst of update, delete, update, then the drain timer",
			setup: func(m *Model) { m.watchChan = a1Filled(burst, false) }},
		{name: "first event is a delete, then an update", setup: func(m *Model) {
			m.watchChan = a1Filled([]services.ArgoApiEvent{burst[1], burst[0]}, true)
		}},
		{name: "update of web in team-a (first listed)", update: true,
			setup: func(m *Model) {
				m.watchChan = a1Filled([]services.ArgoApiEvent{a1Update(a1Changed(0, "Missing"))}, true)
			}},
		{name: "first event is an auth error", update: true, setup: func(m *Model) {
			m.watchChan = a1Filled([]services.ArgoApiEvent{{Type: "auth-error", Error: errors.New("token expired")}, burst[0]}, true)
		}},
		{name: "status change in the middle of a burst", setup: func(m *Model) {
			m.watchChan = a1Filled([]services.ArgoApiEvent{burst[0], burst[1], {Type: "status-change", Status: "Connected"}, burst[2]}, true)
		}},
		{name: "events that classify to nothing are dropped", setup: func(m *Model) {
			m.watchChan = a1Filled([]services.ArgoApiEvent{{Type: "app-updated"}, {Type: "unknown"}, burst[1]}, true)
		}},
		{name: "done, stream ended", setup: func(m *Model) {
			m.watchChan = a1Filled(nil, false)
			m.watchDone = closedDone()
			m.watchStreamEnded = ended(true)
		}, update: true},
		{name: "done, stream not ended", setup: func(m *Model) {
			m.watchChan = a1Filled(nil, false)
			m.watchDone = closedDone()
			m.watchStreamEnded = ended(false)
		}},
		{name: "done, no stream-ended flag", setup: func(m *Model) {
			m.watchChan = a1Filled(nil, false)
			m.watchDone = closedDone()
		}},
		{name: "done and a buffered event", repeat: 100, setup: func(m *Model) {
			m.watchChan = a1Filled(burst[:1], true)
			m.watchDone = closedDone()
			m.watchStreamEnded = ended(true)
		}},
		{name: "done and a closed channel", repeat: 100, setup: func(m *Model) {
			m.watchChan = a1Filled(nil, true)
			m.watchDone = closedDone()
			m.watchStreamEnded = ended(true)
		}},
		{name: "context switched and watch restarted after the build", update: true,
			setup: func(m *Model) { m.watchChan = a1Filled(burst, true) },
			then:  "switchEpoch 4 -> 5, watchGeneration 2 -> 3, new watchChan",
			change: func(m *Model) {
				m.switchEpoch, m.watchGeneration = 5, 3
				m.watchChan = a1Filled([]services.ArgoApiEvent{a1Delete("api", "argocd")}, true)
			}},
		{name: "done, stream ended, watch restarted after the build", update: true,
			setup: func(m *Model) {
				m.watchChan = a1Filled(nil, false)
				m.watchDone = closedDone()
				m.watchStreamEnded = ended(true)
			},
			then: "watchStartSequence 7 -> 8, new watchDone and flag",
			change: func(m *Model) {
				m.watchStartSequence = 8
				m.watchDone = make(chan struct{})
				m.watchStreamEnded = ended(false)
			}},
	}
	var b strings.Builder
	for _, sc := range shots {
		b.WriteString(a1RunConsume(t, sc))
	}
	a1Golden(t, "consume", b.String())
}

func a1RunConsume(t *testing.T, sc a1ConsumeShot) string {
	t.Helper()
	runs := sc.repeat
	if runs == 0 {
		runs = 1
	}
	var first string
	for i := 0; i < runs; i++ {
		out := a1ConsumeOnce(t, sc)
		if i == 0 {
			first = out
		} else if out != first {
			t.Fatalf("%s: run %d differs from run 0:\n%s\n--- run 0 ---\n%s", sc.name, i, out, first)
		}
	}
	return first
}

func a1ConsumeOnce(t *testing.T, sc a1ConsumeShot) string {
	t.Helper()
	logs := a1Logs(t)
	none := strings.NewReplacer()
	m := a1ConsumeModel()
	if sc.setup != nil {
		sc.setup(m)
	}
	var b strings.Builder
	head := sc.name
	if sc.repeat > 0 {
		head += fmt.Sprintf(" (%d runs)", sc.repeat)
	}
	block, cmd := a1Build(t, m, head, m.consumeWatchEvents)
	b.WriteString(block)
	if sc.change != nil {
		b.WriteString(a1Then(m, sc.then, sc.change))
	}
	ch := m.watchChan
	msg := charRunWithTimeout(t, cmd)
	b.WriteString(a1Msg("run", msg))
	if ch != nil {
		fmt.Fprintf(&b, "left in watchChan: %d\n", len(ch))
	}
	b.WriteString(logs.take(none))
	if sc.update {
		b.WriteString(charStep(t, m, msg))
		logs.take(none)
	}
	return b.String() + "\n"
}

const a1TreeStreamRoute = "GET /api/v1/stream/applications/web/resource-tree"

// a1TreeEvents is a tree stream of 2 trees.
var a1TreeEvents = "data: {\"result\":" + a1TreeJSON + "}\n\n" +
	"data: {\"result\":{\"nodes\":[]}}\n\n"

// a1TreeShot is a scenario of the tree watch.
type a1TreeShot struct {
	name   string
	app    model.App
	status int
	body   string
	held   bool
	then   string
	change func(m *Model)
	update bool   // send the start message to Update
	wait   string // the log line that says the watch goroutine ended
}

func TestChar_A1_StartWatchingResourceTree(t *testing.T) {
	a1ShortDelays(t)
	apps := charApps()
	closed := "Tree watch channel closed"
	shots := []a1TreeShot{
		{name: "stream of 2 trees for web in team-b (last listed)", app: apps[3], status: http.StatusOK, body: a1TreeEvents, update: true, wait: closed},
		{name: "stream of 2 trees for web in team-a (first listed)", app: apps[0], status: http.StatusOK, body: a1TreeEvents, wait: closed},
		{name: "app without a namespace", app: model.App{Name: "web"}, status: http.StatusOK, body: a1TreeEvents, wait: closed},
		{name: "empty stream", app: apps[3], status: http.StatusOK, wait: closed},
		{name: "500", app: apps[3], status: http.StatusInternalServerError, body: a1ArgoError(13, "internal error"), wait: closed},
		{name: "app without a name", app: model.App{AppNamespace: charStr("team-b")}},
		{name: "server dropped after the build", app: apps[3], status: http.StatusOK, body: a1TreeEvents, wait: closed,
			then: "state.Server -> nil", change: func(m *Model) { m.state.Server = nil }},
		{name: "tree left after the build", app: apps[3], status: http.StatusOK, held: true, wait: "Tree watch cancelled via done signal", update: true,
			then: "cleanupTreeWatchers (the old done channel closes)", change: func(m *Model) { m.cleanupTreeWatchers() }},
	}
	var b strings.Builder
	for _, sc := range shots {
		b.WriteString(a1RunTreeWatch(t, sc))
	}
	b.WriteString(a1TreeWatchNoServer(t))
	a1Golden(t, "watch_tree", b.String())
}

func a1RunTreeWatch(t *testing.T, sc a1TreeShot) string {
	t.Helper()
	s := a1API(t)
	if sc.status != 0 {
		s.log.answer(a1TreeStreamRoute, sc.status, sc.body)
	}
	if sc.held {
		s.hold(a1TreeStreamRoute)
	}
	logs := a1Logs(t)
	scrub := s.scrub()
	m := a1Model(s)
	var b strings.Builder
	block, cmd := a1Build(t, m, sc.name, func() tea.Cmd { return m.startWatchingResourceTree(sc.app) })
	b.WriteString(block)
	if sc.change != nil {
		b.WriteString(a1Then(m, sc.then, sc.change))
	}
	stream := m.treeStream
	msg := charRunWithTimeout(t, cmd)
	b.WriteString(scrub.Replace(a1Msg("run", msg)))
	if sc.wait != "" {
		logs.waitFor(t, sc.wait)
	}
	if sc.held {
		s.waitForRequests(t, 1)
	}
	if started, ok := msg.(treeWatchStartedMsg); ok {
		started.cleanup()
	}
	b.WriteString(a1Delivered(stream))
	b.WriteString(scrub.Replace(s.requests(0)))
	b.WriteString(logs.take(scrub))
	if sc.update {
		b.WriteString(charStep(t, m, msg))
	}
	return b.String() + "\n"
}

// a1Delivered empties the tree stream channel and prints what it held.
func a1Delivered(ch chan model.ResourceTreeStreamMsg) string {
	var b strings.Builder
	for {
		select {
		case msg := <-ch:
			b.WriteString(strings.TrimPrefix(charMsgHead(msg), "== "))
		default:
			if b.Len() == 0 {
				return "delivered: none\n"
			}
			return "delivered:\n" + charIndent(b.String())
		}
	}
}

func a1TreeWatchNoServer(t *testing.T) string {
	t.Helper()
	s := a1API(t)
	logs := a1Logs(t)
	m := a1Model(s)
	m.state.Server = nil
	block, _ := a1Build(t, m, "no server", func() tea.Cmd { return m.startWatchingResourceTree(charApps()[3]) })
	return block + logs.take(s.scrub()) + "\n"
}
