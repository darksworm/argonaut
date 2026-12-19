package main

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

var a3Now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

var a3LogComponents = []string{"component=app-delete", "component=resource-delete", "component=events", "component=resource-action"}

type a3Shot struct {
	name      string
	setup     func(s *a1Server, m *Model)
	build     func(m *Model) tea.Cmd
	then      string
	change    func(m *Model)
	update    bool
	unordered bool
}

func a3RunShots(t *testing.T, shots []a3Shot, build func(m *Model) tea.Cmd) string {
	t.Helper()
	var b strings.Builder
	for _, sc := range shots {
		if sc.build == nil {
			sc.build = build
		}
		b.WriteString(a3RunShot(t, sc))
	}
	return b.String()
}

func a3RunShot(t *testing.T, sc a3Shot) string {
	t.Helper()
	s := a1API(t)
	logs := a1Logs(t)
	m := a1Model(s)
	m.now = func() time.Time { return a3Now }
	if sc.setup != nil {
		sc.setup(s, m)
	}
	scrub := s.scrub()
	block, cmd := a1Build(t, m, sc.name, func() tea.Cmd { return sc.build(m) })
	var b strings.Builder
	b.WriteString(block)
	if sc.change != nil {
		b.WriteString(a1Then(m, sc.then, sc.change))
	}
	if cmd == nil {
		return b.String() + a3Lines("logs", a3TakeLogs(logs, scrub)) + "\n"
	}
	from := s.mark()
	msg := a3SortAppNames(charRunWithTimeout(t, cmd))
	if sc.unordered {
		msg = a3SortFailures(msg)
	}
	b.WriteString(scrub.Replace(a1Msg("run", msg)))
	b.WriteString(a3Transcript(sc.unordered, a3Requests(s, from, scrub), a3TakeLogs(logs, scrub)))
	if sc.update {
		b.WriteString(scrub.Replace(charStep(t, m, msg)))
	}
	return b.String() + "\n"
}

func a3SortAppNames(msg tea.Msg) tea.Msg {
	if done, ok := msg.(model.ResourceDeleteSuccessMsg); ok {
		sort.Strings(done.AppNames)
		return done
	}
	return msg
}

func a3SortFailures(msg tea.Msg) tea.Msg {
	failed, ok := msg.(model.AppDeleteErrorMsg)
	head, list, found := strings.Cut(failed.Error, " apps: ")
	if !ok || !found {
		return msg
	}
	parts := strings.Split(list, ", ")
	sort.Strings(parts)
	failed.Error = head + " apps: " + strings.Join(parts, ", ")
	return failed
}

func a3Transcript(unordered bool, reqs, logs []string) string {
	if !unordered {
		return a3Lines("requests", reqs) + a3Lines("logs", logs)
	}
	sorted := append([]string(nil), reqs...)
	sort.Strings(sorted)
	return a3Lines("requests, sorted", sorted) + a3UnorderedLogs(logs)
}

func a3Requests(s *a1Server, from int, scrub *strings.Replacer) []string {
	var out []string
	for _, r := range s.log.Requests()[from:] {
		line := r.Method + " " + r.Path
		if r.Query != "" {
			line += "?" + r.Query
		}
		if r.Body != "" {
			line += " body=" + r.Body
		}
		out = append(out, scrub.Replace(line))
	}
	return out
}

func a3TakeLogs(l *a1LogBuffer, scrub *strings.Replacer) []string {
	l.mu.Lock()
	text := l.buf.String()
	l.buf.Reset()
	l.mu.Unlock()
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if a3PinnedLine(line) {
			out = append(out, scrub.Replace(line))
		}
	}
	return out
}

func a3PinnedLine(line string) bool {
	for _, c := range a3LogComponents {
		if strings.Contains(line, c+" ") || strings.HasSuffix(line, c) {
			return true
		}
	}
	return false
}

func a3Lines(label string, lines []string) string {
	if len(lines) == 0 {
		return label + ": none\n"
	}
	return label + ":\n" + charIndent(strings.Join(lines, "\n"))
}

var (
	a3AppField      = regexp.MustCompile(` app=\S+`)
	a3ProgressField = regexp.MustCompile(` progress=(\S+)`)
)

func a3UnorderedLogs(lines []string) string {
	var plain, progress, perApp []string
	for _, line := range lines {
		if p := a3ProgressField.FindStringSubmatch(line); p != nil {
			progress = append(progress, p[1])
		}
		if a3AppField.MatchString(line) {
			perApp = append(perApp, a3ProgressField.ReplaceAllString(line, " progress=<n>"))
			continue
		}
		plain = append(plain, line)
	}
	sort.Strings(perApp)
	return a3Lines("logs without an app, in order", plain) +
		"progress in order: " + strings.Join(progress, ", ") + "\n" +
		a3Lines("logs that name an app, progress masked, sorted", perApp)
}

func a3Answer(route string, status int, body string) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) { s.log.answer(route, status, body) }
}

func a3Both(steps ...func(s *a1Server, m *Model)) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) {
		for _, step := range steps {
			step(s, m)
		}
	}
}

func a3NoServer(s *a1Server, m *Model) { m.state.Server = nil }

func a3SwitchContext(m *Model) { m.switchEpoch = 3 }

func a3EpochZero(s *a1Server, m *Model) { m.switchEpoch = 0 }

func a3DropServer(m *Model) { m.state.Server = nil }

const (
	a3SwitchText = "switchEpoch 2 -> 3"
	a3DropText   = "state.Server -> nil"
)

func a3Golden(t *testing.T, name, transcript string) {
	t.Helper()
	compareWithGolden(t, "char_a3_"+name, a1CollapseBytes(transcript))
}

const (
	a3WebRoute    = "DELETE /api/v1/applications/web"
	a3APIRoute    = "DELETE /api/v1/applications/api"
	a3WorkerRoute = "DELETE /api/v1/applications/worker"
	a3GhostRoute  = "DELETE /api/v1/applications/ghost"
)

func a3DeleteAnswers(s *a1Server, m *Model) {
	for _, route := range []string{a3WebRoute, a3APIRoute, a3WorkerRoute, a3GhostRoute} {
		s.log.answer(route, http.StatusOK, "{}")
	}
}

func a3DeleteApp(name string, ns *string, cascade bool, policy string) func(m *Model) tea.Cmd {
	req := model.AppDeleteRequestMsg{AppName: name, AppNamespace: ns, Cascade: cascade, PropagationPolicy: policy}
	return func(m *Model) tea.Cmd { return m.deleteApplication(req) }
}

func TestChar_A3_DeleteApplication(t *testing.T) {
	a1ShortDelays(t)
	teamA, teamB := charStr("team-a"), charStr("team-b")
	shots := []a3Shot{
		{name: "no server", setup: a3NoServer, update: true},
		{name: "no server, context switched after the build", setup: a3NoServer,
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "web in team-b (last listed), cascade, foreground", setup: a3DeleteAnswers, update: true},
		{name: "web in team-a (first listed), cascade, foreground", setup: a3DeleteAnswers,
			build: a3DeleteApp("web", teamA, true, "foreground"), update: true},
		{name: "api without an app namespace", setup: a3DeleteAnswers, build: a3DeleteApp("api", nil, true, "foreground")},
		{name: "cascade off, no policy", setup: a3DeleteAnswers, build: a3DeleteApp("web", teamB, false, "")},
		{name: "cascade on, no policy", setup: a3DeleteAnswers, build: a3DeleteApp("web", teamB, true, "")},
		{name: "cascade on, background", setup: a3DeleteAnswers, build: a3DeleteApp("web", teamB, true, "background")},
		{name: "cascade on, orphan", setup: a3DeleteAnswers, build: a3DeleteApp("web", teamB, true, "orphan")},
		{name: "cascade off, orphan", setup: a3DeleteAnswers, build: a3DeleteApp("web", teamB, false, "orphan")},
		{name: "invalid policy: the service fails before a request", setup: a3DeleteAnswers,
			build: a3DeleteApp("web", teamB, true, "bogus"), update: true},
		{name: "empty app name", setup: a3DeleteAnswers, build: a3DeleteApp("", teamB, true, "foreground")},
		{name: "404: the response says it failed", setup: a3Answer(a3WebRoute, http.StatusNotFound, a1ArgoError(5, "applications.argoproj.io \"web\" not found")), update: true},
		{name: "403", setup: a3Answer(a3WebRoute, http.StatusForbidden, a1ArgoError(7, "permission denied: applications, delete"))},
		{name: "500", setup: a3Answer(a3WebRoute, http.StatusInternalServerError, a1ArgoError(13, "internal error"))},
		{name: "400 with an unknown text", setup: a3Answer(a3WebRoute, http.StatusBadRequest, a1ArgoError(3, "app is being deleted"))},
		{name: "context switched after the build", setup: a3DeleteAnswers,
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "404, context switched after the build", setup: a3Answer(a3WebRoute, http.StatusNotFound, a1ArgoError(5, "not found")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "invalid policy, context switched after the build", setup: a3DeleteAnswers,
			build: a3DeleteApp("web", teamB, true, "bogus"), then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "server dropped after the build", setup: a3DeleteAnswers, then: a3DropText, change: a3DropServer},
	}
	a3Golden(t, "delete_app", a3RunShots(t, shots, a3DeleteApp("web", teamB, true, "foreground")))
}

func a3Select(names ...string) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) { m.state.Selections.SelectedApps = model.StringSetFromSlice(names) }
}

func a3DeleteSelected(cascade bool, policy string) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.deleteSelectedApplications(cascade, policy) }
}

func a3TeamBFirst(m *Model) {
	apps := charApps()
	m.state.Apps = []model.App{apps[3], apps[1], apps[2], apps[0]}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
}

func TestChar_A3_DeleteSelectedApplications(t *testing.T) {
	a1ShortDelays(t)
	shots := []a3Shot{
		{name: "no server", setup: a3Both(a3NoServer, a3Select("api")), update: true},
		{name: "no server, context switched after the build", setup: a3Both(a3NoServer, a3Select("api")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "no server, epoch 0", setup: a3Both(a3NoServer, a3Select("api"), a3EpochZero), update: true},
		{name: "no selection", update: true},
		{name: "no selection, epoch 0", setup: a3EpochZero, update: true},
		{name: "empty selection set", setup: a3Select()},
		{name: "1 selected: api", setup: a3Both(a3DeleteAnswers, a3Select("api")), update: true},
		{name: "2 selected: api, worker", setup: a3Both(a3DeleteAnswers, a3Select("api", "worker")), unordered: true},
		{name: "3 selected: api, worker, web (2 apps named web: the first listed, team-a)",
			setup: a3Both(a3DeleteAnswers, a3Select("api", "worker", "web")), unordered: true, update: true},
		{name: "1 of 3 fails: api answers 403", setup: a3Both(a3DeleteAnswers, a3Select("api", "worker", "web"),
			a3Answer(a3APIRoute, http.StatusForbidden, a1ArgoError(7, "permission denied"))), unordered: true, update: true},
		{name: "2 of 3 fail: api answers 403, worker 404 (failure parts sorted by the test)", setup: a3Both(a3DeleteAnswers, a3Select("api", "worker", "web"),
			a3Answer(a3APIRoute, http.StatusForbidden, a1ArgoError(7, "permission denied")),
			a3Answer(a3WorkerRoute, http.StatusNotFound, a1ArgoError(5, "not found"))), unordered: true, update: true},
		{name: "every app fails: invalid policy (failure parts sorted by the test)", setup: a3Both(a3DeleteAnswers, a3Select("api", "worker", "web")),
			build: a3DeleteSelected(true, "bogus"), unordered: true},
		{name: "1 selected fails: worker answers 404", setup: a3Both(a3DeleteAnswers, a3Select("worker"),
			a3Answer(a3WorkerRoute, http.StatusNotFound, a1ArgoError(5, "not found")))},
		{name: "an app not in state.Apps: no namespace", setup: a3Both(a3DeleteAnswers, a3Select("ghost"))},
		{name: "a selection entry set to false still counts", setup: a3Both(a3DeleteAnswers,
			func(s *a1Server, m *Model) { m.state.Selections.SelectedApps = map[string]bool{"api": false} })},
		{name: "cascade off, orphan", setup: a3Both(a3DeleteAnswers, a3Select("api")), build: a3DeleteSelected(false, "orphan")},
		{name: "cascade on, no policy", setup: a3Both(a3DeleteAnswers, a3Select("api")), build: a3DeleteSelected(true, "")},
		{name: "invalid policy: the service fails before a request", setup: a3Both(a3DeleteAnswers, a3Select("api")),
			build: a3DeleteSelected(true, "bogus")},
		{name: "web selected, state.Apps replaced after the build (team-b listed first)",
			setup: a3Both(a3DeleteAnswers, a3Select("web")), then: "state.Apps -> a new list with web of team-b first", change: a3TeamBFirst},
		{name: "web selected, selection changed after the build", setup: a3Both(a3DeleteAnswers, a3Select("web")),
			then: "selection -> api", change: func(m *Model) { m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api"}) }},
		{name: "server dropped after the build", setup: a3Both(a3DeleteAnswers, a3Select("api")), then: a3DropText, change: a3DropServer},
		{name: "context switched after the build", setup: a3Both(a3DeleteAnswers, a3Select("api")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "api fails, context switched after the build", setup: a3Both(a3DeleteAnswers, a3Select("api"),
			a3Answer(a3APIRoute, http.StatusForbidden, a1ArgoError(7, "permission denied"))),
			then: a3SwitchText, change: a3SwitchContext, update: true},
	}
	a3Golden(t, "delete_apps", a3RunShots(t, shots, a3DeleteSelected(true, "foreground")))
}

const (
	a3WebResourceRoute = "DELETE /api/v1/applications/web/resource"
	a3APIResourceRoute = "DELETE /api/v1/applications/api/resource"
)

var (
	a3WebDeployment = model.ResourceDeleteTarget{AppName: "web", Group: "apps", Kind: "Deployment", Namespace: "web", Name: "web", Version: "v1"}
	a3WebService    = model.ResourceDeleteTarget{AppName: "web", Kind: "Service", Namespace: "web", Name: "web-svc", Version: "v1"}
	a3APIConfigMap  = model.ResourceDeleteTarget{AppName: "api", Kind: "ConfigMap", Namespace: "api", Name: "api-config", Version: "v1"}
)

func a3ResourceAnswers(s *a1Server, m *Model) {
	s.log.answer(a3WebResourceRoute, http.StatusOK, "{}")
	s.log.answer(a3APIResourceRoute, http.StatusOK, "{}")
}

func a3DeleteResources(opts DeleteOptions, targets ...model.ResourceDeleteTarget) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.deleteSelectedResources(targets, opts) }
}

func TestChar_A3_DeleteSelectedResources(t *testing.T) {
	a1ShortDelays(t)
	three := []model.ResourceDeleteTarget{a3WebDeployment, a3APIConfigMap, a3WebService}
	foreground := DeleteOptions{Cascade: true, PropagationPolicy: "foreground"}
	shots := []a3Shot{
		{name: "no server", setup: a3NoServer, update: true},
		{name: "no server, context switched after the build", setup: a3NoServer, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "no targets", build: a3DeleteResources(foreground), update: true},
		{name: "1 target, cascade on, foreground, force off", setup: a3ResourceAnswers, update: true},
	}
	for _, o := range []struct {
		name string
		opts DeleteOptions
	}{
		{"cascade on, foreground", DeleteOptions{Cascade: true, PropagationPolicy: "foreground"}},
		{"cascade off, foreground", DeleteOptions{Cascade: false, PropagationPolicy: "foreground"}},
		{"cascade on, orphan", DeleteOptions{Cascade: true, PropagationPolicy: "orphan"}},
		{"cascade off, orphan", DeleteOptions{Cascade: false, PropagationPolicy: "orphan"}},
		{"cascade on, background", DeleteOptions{Cascade: true, PropagationPolicy: "background"}},
		{"cascade on, no policy", DeleteOptions{Cascade: true}},
	} {
		for _, force := range []bool{false, true} {
			opts := o.opts
			opts.Force = force
			shots = append(shots, a3Shot{name: fmt.Sprintf("1 target, %s, force %t", o.name, force),
				setup: a3ResourceAnswers, build: a3DeleteResources(opts, a3WebDeployment)})
		}
	}
	shots = append(shots,
		a3Shot{name: "3 targets across 2 apps", setup: a3ResourceAnswers, build: a3DeleteResources(foreground, three...), update: true},
		a3Shot{name: "1 of 3 fails: api answers 403", setup: a3Both(a3ResourceAnswers,
			a3Answer(a3APIResourceRoute, http.StatusForbidden, a1ArgoError(7, "permission denied"))),
			build: a3DeleteResources(foreground, three...), update: true},
		a3Shot{name: "2 of 3 fail: web answers 403", setup: a3Both(a3ResourceAnswers,
			a3Answer(a3WebResourceRoute, http.StatusForbidden, a1ArgoError(7, "permission denied"))),
			build: a3DeleteResources(foreground, three...), update: true},
		a3Shot{name: "a target without a kind fails before a request", setup: a3ResourceAnswers,
			build: a3DeleteResources(foreground, model.ResourceDeleteTarget{AppName: "web", Name: "web"})},
		a3Shot{name: "server dropped after the build", setup: a3ResourceAnswers, then: a3DropText, change: a3DropServer},
		a3Shot{name: "context switched after the build", setup: a3ResourceAnswers,
			then: a3SwitchText, change: a3SwitchContext, update: true},
		a3Shot{name: "403, context switched after the build", setup: a3Answer(a3WebResourceRoute, http.StatusForbidden, a1ArgoError(7, "permission denied")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
	)
	a3Golden(t, "delete_resources", a3RunShots(t, shots, a3DeleteResources(foreground, a3WebDeployment)))
}

const (
	a3EventsRoute = "GET /api/v1/applications/web/events"
	a3EventsJSON  = `{"items":[{"type":"Normal","reason":"Synced","message":"sync ok","count":2,"lastTimestamp":"2026-02-01T10:00:00Z"},{"type":"Warning","reason":"BackOff","message":"back-off\nrestarting","lastTimestamp":"2026-02-01T11:00:00Z"}]}`
)

var (
	a3AppEvents      = model.EventsTarget{AppName: "web", AppNamespace: "team-b"}
	a3ResourceEvents = model.EventsTarget{AppName: "web", AppNamespace: "team-a",
		Resource: model.EventsResource{Kind: "Deployment", Namespace: "web", Name: "web", UID: "dep-1"}}
)

func a3EventsPane(target model.EventsTarget) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) {
		m.state.Events = &model.EventsState{Target: target, LoadSeq: 7, Loading: true}
	}
}

func a3LoadEvents(target model.EventsTarget) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.loadEvents(target, 7) }
}

func TestChar_A3_LoadEvents(t *testing.T) {
	a1ShortDelays(t)
	app := a3EventsPane(a3AppEvents)
	answered := a3Both(app, a3Answer(a3EventsRoute, http.StatusOK, a3EventsJSON))
	denied := a3Both(app, a3Answer(a3EventsRoute, http.StatusForbidden, a1ArgoError(7, "permission denied: events")))
	shots := []a3Shot{
		{name: "no server", setup: a3Both(app, a3NoServer), update: true},
		{name: "no server, context switched after the build", setup: a3Both(app, a3NoServer),
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "app target, web in team-b", setup: answered, update: true},
		{name: "resource target, web in team-a", setup: a3Both(a3EventsPane(a3ResourceEvents), a3Answer(a3EventsRoute, http.StatusOK, a3EventsJSON)),
			build: a3LoadEvents(a3ResourceEvents), update: true},
		{name: "app target without a namespace", setup: a3Answer(a3EventsRoute, http.StatusOK, "[]"),
			build: a3LoadEvents(model.EventsTarget{AppName: "web"})},
		{name: "403: the friendly text", setup: denied, update: true},
		{name: "resource target, 403", setup: a3Both(a3EventsPane(a3ResourceEvents), a3Answer(a3EventsRoute, http.StatusForbidden, a1ArgoError(7, "permission denied: events"))),
			build: a3LoadEvents(a3ResourceEvents), update: true},
		{name: "a resource without a name fails before a request: the plain text", setup: app,
			build: a3LoadEvents(model.EventsTarget{AppName: "web", Resource: model.EventsResource{UID: "dep-1"}})},
		{name: "context switched after the build", setup: answered, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "403, context switched after the build", setup: denied, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "server dropped after the build", setup: answered, then: a3DropText, change: a3DropServer},
	}
	a3Golden(t, "events", a3RunShots(t, shots, a3LoadEvents(a3AppEvents)))
}

const (
	a3ActionsRoute = "GET /api/v1/applications/web/resource/actions"
	a3RunRoute     = "POST /api/v1/applications/web/resource/actions/v2"
	a3ActionsJSON  = `{"actions":[{"name":"restart"},{"name":"abort","disabled":true},{"name":"Promote-Full"}]}`
)

func a3Rollout(ns string) model.ResourceActionTarget {
	return model.ResourceActionTarget{AppName: "web", AppNamespace: charStr(ns), Group: "argoproj.io", Version: "v1alpha1",
		Kind: "Rollout", Namespace: "web", Name: "web"}
}

func a3ActionModal(target model.ResourceActionTarget, executing bool) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) {
		m.state.Mode = model.ModeResourceAction
		m.state.Modals.ResourceAction = &model.ResourceActionState{Target: target, Loading: !executing, Executing: executing,
			Actions: []string{"restart"}}
	}
}

func TestChar_A3_LoadResourceActions(t *testing.T) {
	a1ShortDelays(t)
	teamB, teamA := a3Rollout("team-b"), a3Rollout("team-a")
	modal := a3ActionModal(teamB, false)
	answered := a3Both(modal, a3Answer(a3ActionsRoute, http.StatusOK, a3ActionsJSON))
	denied := a3Both(modal, a3Answer(a3ActionsRoute, http.StatusForbidden, a1ArgoError(7, "permission denied: actions")))
	load := func(target model.ResourceActionTarget) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.loadResourceActions(target) }
	}
	shots := []a3Shot{
		{name: "no server", setup: a3Both(modal, a3NoServer), update: true},
		{name: "no server, context switched after the build", setup: a3Both(modal, a3NoServer),
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "rollout of web in team-b", setup: answered, update: true},
		{name: "rollout of web in team-a", setup: a3Both(a3ActionModal(teamA, false), a3Answer(a3ActionsRoute, http.StatusOK, a3ActionsJSON)),
			build: load(teamA), update: true},
		{name: "no actions", setup: a3Both(modal, a3Answer(a3ActionsRoute, http.StatusOK, `{"actions":[]}`)), update: true},
		{name: "403: the friendly text", setup: denied, update: true},
		{name: "a target without a kind fails before a request: the plain text",
			build: load(model.ResourceActionTarget{AppName: "web", Name: "web"})},
		{name: "context switched after the build", setup: answered, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "403, context switched after the build", setup: denied, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "server dropped after the build", setup: answered, then: a3DropText, change: a3DropServer},
	}
	a3Golden(t, "resource_actions", a3RunShots(t, shots, load(teamB)))
}

func TestChar_A3_ExecuteResourceAction(t *testing.T) {
	a1ShortDelays(t)
	teamB, teamA := a3Rollout("team-b"), a3Rollout("team-a")
	modal := a3ActionModal(teamB, true)
	answered := a3Both(modal, a3Answer(a3RunRoute, http.StatusOK, "{}"))
	denied := a3Both(modal, a3Answer(a3RunRoute, http.StatusForbidden, a1ArgoError(7, "permission denied: action")))
	run := func(target model.ResourceActionTarget, action string) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.executeResourceAction(target, action) }
	}
	shots := []a3Shot{
		{name: "no server", setup: a3Both(modal, a3NoServer), update: true},
		{name: "no server, context switched after the build", setup: a3Both(modal, a3NoServer),
			then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "restart on web in team-b", setup: answered, update: true},
		{name: "restart on web in team-a", setup: a3Both(a3ActionModal(teamA, true), a3Answer(a3RunRoute, http.StatusOK, "{}")),
			build: run(teamA, "restart"), update: true},
		{name: "a target without a namespace, group or version", setup: a3Answer(a3RunRoute, http.StatusOK, "{}"),
			build: run(model.ResourceActionTarget{AppName: "web", Kind: "Rollout", Name: "web"}, "pause")},
		{name: "403: the friendly text", setup: denied, update: true},
		{name: "500: not retried", setup: a3Both(modal, a3Answer(a3RunRoute, http.StatusInternalServerError, a1ArgoError(13, "internal error")))},
		{name: "an empty action fails before a request: the plain text", setup: modal, build: run(teamB, ""), update: true},
		{name: "context switched after the build", setup: answered, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "403, context switched after the build", setup: denied, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "server dropped after the build", setup: answered, then: a3DropText, change: a3DropServer},
	}
	a3Golden(t, "execute_action", a3RunShots(t, shots, run(teamB, "restart")))
}

func a3StatusErr(status any) *apperrors.ArgonautError {
	return &apperrors.ArgonautError{Code: "X", Context: map[string]interface{}{"statusCode": status}}
}

func TestChar_A3_HasHTTPStatusCtx(t *testing.T) {
	cases := []struct {
		name     string
		err      *apperrors.ArgonautError
		statuses []int
		want     bool
	}{
		{"nil error", nil, []int{401}, false},
		{"nil context", &apperrors.ArgonautError{Code: "X"}, []int{401}, false},
		{"no status key", &apperrors.ArgonautError{Context: map[string]interface{}{"status": 401}}, []int{401}, false},
		{"int, match", a3StatusErr(401), []int{401, 403}, true},
		{"int, second status matches", a3StatusErr(403), []int{401, 403}, true},
		{"int, no match", a3StatusErr(404), []int{401, 403}, false},
		{"int64, match", a3StatusErr(int64(403)), []int{401, 403}, true},
		{"int64, no match", a3StatusErr(int64(500)), []int{401, 403}, false},
		{"float64, match", a3StatusErr(float64(401)), []int{401, 403}, true},
		{"float64 with a fraction is cut", a3StatusErr(401.9), []int{401, 403}, true},
		{"float64, no match", a3StatusErr(float64(500)), []int{401, 403}, false},
		{"string status", a3StatusErr("401"), []int{401, 403}, false},
		{"int32 status", a3StatusErr(int32(401)), []int{401, 403}, false},
		{"nil status", a3StatusErr(nil), []int{0}, false},
		{"several statuses, the last matches", a3StatusErr(503), []int{500, 502, 503}, true},
		{"int64, the last of several matches", a3StatusErr(int64(503)), []int{500, 502, 503}, true},
		{"float64, the last of several matches", a3StatusErr(float64(503)), []int{500, 502, 503}, true},
		{"no statuses", a3StatusErr(401), nil, false},
		{"int zero, status zero", a3StatusErr(0), []int{0}, true},
		{"float64 zero, status zero", a3StatusErr(float64(0)), []int{0}, true},
	}
	for _, c := range cases {
		if got := hasHTTPStatusCtx(c.err, c.statuses...); got != c.want {
			t.Errorf("%s: hasHTTPStatusCtx = %t, want %t", c.name, got, c.want)
		}
	}
}

func TestChar_A3_ExtractUserFriendlyError(t *testing.T) {
	argo := &apperrors.ArgonautError{Code: "FORBIDDEN", Message: "permission denied", Details: "rpc error: 403"}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"an ArgonautError", argo, "permission denied"},
		{"a wrapped ArgonautError", fmt.Errorf("failed to sync application web: %w", argo), "permission denied"},
		{"an ArgonautError without a message", &apperrors.ArgonautError{Code: "X", Details: "d"}, ""},
		{"the sync prefix with a colon", fmt.Errorf("failed to sync application web: rpc error: boom"), "rpc error: boom"},
		{"the sync prefix without a colon", fmt.Errorf("failed to sync application web"), "failed to sync application web"},
		{"the sync prefix in the middle", fmt.Errorf("batch: failed to sync application web: denied"), "denied"},
		{"the sync prefix, spaces around the detail", fmt.Errorf("failed to sync application web:   spaced out  "), "spaced out"},
		{"the sync prefix, a colon without a space", fmt.Errorf("failed to sync application web:x"), "failed to sync application web:x"},
		{"the sync prefix, an empty detail", fmt.Errorf("failed to sync application web: "), ""},
		{"a colon before the sync prefix only", fmt.Errorf("x: failed to sync application web"), "x: failed to sync application web"},
		{"another error", fmt.Errorf("failed to list events: timeout"), "failed to list events: timeout"},
	}
	for _, c := range cases {
		if got := extractUserFriendlyError(c.err); got != c.want {
			t.Errorf("%s: extractUserFriendlyError = %q, want %q", c.name, got, c.want)
		}
	}
}
