package main

import (
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

var a4Now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

var a4APIMessages = []string{"Starting sync", "Sync failed", "Sync completed", "Starting refresh",
	"Starting hard refresh", "Refresh failed", "Refresh completed"}

type a4Shot struct {
	name      string
	setup     func(s *a1Server, m *Model)
	build     func(m *Model) tea.Cmd
	then      string
	change    func(m *Model)
	update    bool
	unordered bool
}

type a4Flags struct {
	prune, force, dryRun, hard bool
}

func a4RunShots(t *testing.T, shots []a4Shot, build func(m *Model) tea.Cmd) string {
	t.Helper()
	var b strings.Builder
	for _, sc := range shots {
		if sc.build == nil {
			sc.build = build
		}
		b.WriteString(a4RunShot(t, sc))
	}
	return b.String()
}

func a4RunShot(t *testing.T, sc a4Shot) string {
	t.Helper()
	s := a1API(t)
	logs := a1Logs(t)
	m := a1Model(s)
	m.now = func() time.Time { return a4Now }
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
		return b.String() + a3Lines("logs", a4TakeLogs(logs, scrub)) + "\n"
	}
	from := s.mark()
	msg := a4SortAppNames(charRunWithTimeout(t, cmd))
	b.WriteString(scrub.Replace(a1Msg("run", msg)))
	b.WriteString(a4Transcript(sc.unordered, a3Requests(s, from, scrub), a4TakeLogs(logs, scrub)))
	if sc.update {
		b.WriteString(scrub.Replace(charStep(t, m, msg)))
	}
	return b.String() + "\n"
}

func a4SortAppNames(msg tea.Msg) tea.Msg {
	if done, ok := msg.(model.ResourceSyncSuccessMsg); ok {
		sort.Strings(done.AppNames)
		return done
	}
	return a4SortFailures(msg)
}

func a4SortFailures(msg tea.Msg) tea.Msg {
	failed, ok := msg.(model.ResourceSyncErrorMsg)
	head, list, found := strings.Cut(failed.Error, "resources: ")
	if !ok || !found {
		return msg
	}
	parts := strings.Split(list, "; ")
	sort.Strings(parts)
	failed.Error = head + "resources: " + strings.Join(parts, "; ")
	return failed
}

func a4TakeLogs(l *a1LogBuffer, scrub *strings.Replacer) []string {
	l.mu.Lock()
	text := l.buf.String()
	l.buf.Reset()
	l.mu.Unlock()
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if a4PinnedLine(line) {
			out = append(out, scrub.Replace(line))
		}
	}
	return out
}

func a4PinnedLine(line string) bool {
	if strings.Contains(line, "component=resource-sync") {
		return true
	}
	if !strings.Contains(line, "component=api") {
		return false
	}
	for _, msg := range a4APIMessages {
		if strings.Contains(line, msg) {
			return true
		}
	}
	return false
}

func a4Transcript(unordered bool, reqs, logs []string) string {
	if !unordered {
		return a3Lines("requests", reqs) + a3Lines("logs", logs)
	}
	sorted := append([]string(nil), reqs...)
	sort.Strings(sorted)
	var plain, perApp []string
	for _, line := range logs {
		if a3AppField.MatchString(line) {
			perApp = append(perApp, line)
			continue
		}
		plain = append(plain, line)
	}
	sort.Strings(perApp)
	return a3Lines("requests, sorted", sorted) + a3Lines("logs without an app, in order", plain) +
		a3Lines("logs that name an app, sorted", perApp)
}

func a4Golden(t *testing.T, name, transcript string) {
	t.Helper()
	compareWithGolden(t, "char_a4_"+name, a1CollapseBytes(transcript))
}

func a4SyncRoute(app string) string { return "POST /api/v1/applications/" + app + "/sync" }

func a4RefreshRoute(app string) string { return "GET /api/v1/applications/" + app }

var a4AppNames = []string{"web", "api", "worker", "ghost", "lone"}

func a4Answers(s *a1Server, m *Model) {
	for _, app := range a4AppNames {
		s.log.answer(a4SyncRoute(app), http.StatusOK, "{}")
		s.log.answer(a4RefreshRoute(app), http.StatusOK, "{}")
	}
}

func a4Forbidden(route string) func(s *a1Server, m *Model) {
	return a3Both(a4Answers, a3Answer(route, http.StatusForbidden, a1ArgoError(7, "permission denied: applications, sync")))
}

func a4Select(names ...string) func(s *a1Server, m *Model) {
	return a3Both(a4Answers, a3Select(names...))
}

func a4SelectMap(sel map[string]bool) func(s *a1Server, m *Model) {
	return a3Both(a4Answers, func(s *a1Server, m *Model) { m.state.Selections.SelectedApps = sel })
}

func a4NoServer(names ...string) func(s *a1Server, m *Model) {
	return a3Both(a3NoServer, a3Select(names...))
}

func a4NoServerEpochZero(names ...string) func(s *a1Server, m *Model) {
	return a3Both(a3NoServer, a3Select(names...), a3EpochZero)
}

func a4WithApps(apps ...model.App) func(s *a1Server, m *Model) {
	return func(s *a1Server, m *Model) {
		m.state.Apps = apps
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	}
}

func a4LoneApp() model.App {
	return model.App{Name: "lone", Sync: "Synced", Health: "Healthy"}
}

func a4WebWithoutNamespace() model.App {
	return model.App{Name: "web", Sync: "Synced", Health: "Healthy"}
}

func a4SelectionToWorker(m *Model) {
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"worker"})
}

const a4SelectionText = "selection -> worker"

const a4TeamBFirstText = "state.Apps -> a new list with web of team-b first"

func a4SyncSelected(f a4Flags) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.syncSelectedApplications(f.prune, f.force, f.dryRun) }
}

func TestChar_A4_SyncSelectedApplications(t *testing.T) {
	a1ShortDelays(t)
	shots := []a4Shot{
		{name: "no server", setup: a4NoServer("api"), update: true},
		{name: "no server, epoch 0", setup: a4NoServerEpochZero("api"), update: true},
		{name: "no selection", setup: a4Answers, update: true},
		{name: "no selection, epoch 0", setup: a3Both(a4Answers, a3EpochZero), update: true},
		{name: "1 selected: api, all flags off", setup: a4Select("api"), update: true},
		{name: "1 selected: api, prune", setup: a4Select("api"), build: a4SyncSelected(a4Flags{prune: true})},
		{name: "1 selected: api, force", setup: a4Select("api"), build: a4SyncSelected(a4Flags{force: true})},
		{name: "1 selected: api, dry run", setup: a4Select("api"), build: a4SyncSelected(a4Flags{dryRun: true})},
		{name: "1 selected: api, prune, force and dry run", setup: a4Select("api"),
			build: a4SyncSelected(a4Flags{prune: true, force: true, dryRun: true})},
		{name: "3 selected: api, worker, web", setup: a4Select("api", "worker", "web"), unordered: true},
		{name: "a selection entry set to false is synced", setup: a4SelectMap(map[string]bool{"api": false}), update: true},
		{name: "web selected (team-a and team-b listed): no app namespace", setup: a4Select("web")},
		{name: "1 selected fails: api answers 403", setup: a3Both(a4Forbidden(a4SyncRoute("api")), a3Select("api")), update: true},
		{name: "1 selected with an empty name: the service fails before a request", setup: a4SelectMap(map[string]bool{"": true}), update: true},
		{name: "selection changed after the build", setup: a4Select("api"), then: a4SelectionText, change: a4SelectionToWorker},
		{name: "server dropped after the build", setup: a4Select("api"), then: a3DropText, change: a3DropServer},
		{name: "context switched after the build", setup: a4Select("api"), then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "1 selected fails, context switched after the build", setup: a3Both(a4Forbidden(a4SyncRoute("api")), a3Select("api")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
	}
	a4Golden(t, "sync_apps", a4RunShots(t, shots, a4SyncSelected(a4Flags{})))
}

type a4Target struct {
	app string
	ns  *string
}

func a4SyncApp(target a4Target, f a4Flags) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		return m.syncSingleApplication(target.app, target.ns, f.prune, f.force, f.dryRun)
	}
}

func TestChar_A4_SyncSingleApplication(t *testing.T) {
	a1ShortDelays(t)
	webB := a4Target{"web", charStr("team-b")}
	shots := []a4Shot{
		{name: "no server", setup: a3NoServer, update: true},
		{name: "no server, epoch 0", setup: a3Both(a3NoServer, a3EpochZero), update: true},
		{name: "web in team-b (last listed), all flags off", setup: a4Answers, update: true},
		{name: "web in team-a (first listed)", setup: a4Answers, build: a4SyncApp(a4Target{"web", charStr("team-a")}, a4Flags{})},
		{name: "api without an app namespace", setup: a4Answers, build: a4SyncApp(a4Target{"api", nil}, a4Flags{})},
		{name: "prune", setup: a4Answers, build: a4SyncApp(webB, a4Flags{prune: true})},
		{name: "force", setup: a4Answers, build: a4SyncApp(webB, a4Flags{force: true})},
		{name: "dry run", setup: a4Answers, build: a4SyncApp(webB, a4Flags{dryRun: true})},
		{name: "prune, force and dry run", setup: a4Answers, build: a4SyncApp(webB, a4Flags{prune: true, force: true, dryRun: true})},
		{name: "403", setup: a4Forbidden(a4SyncRoute("web")), update: true},
		{name: "empty app name: the service fails before a request", setup: a4Answers,
			build: a4SyncApp(a4Target{"", charStr("team-b")}, a4Flags{}), update: true},
		{name: "server dropped after the build", setup: a4Answers, then: a3DropText, change: a3DropServer},
		{name: "context switched after the build", setup: a4Answers, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "403, context switched after the build", setup: a4Forbidden(a4SyncRoute("web")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
	}
	a4Golden(t, "sync_app", a4RunShots(t, shots, a4SyncApp(webB, a4Flags{})))
}

func a4RefreshApp(target a4Target, f a4Flags) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.refreshSingleApplication(target.app, target.ns, f.hard) }
}

func TestChar_A4_RefreshSingleApplication(t *testing.T) {
	a1ShortDelays(t)
	webB := a4Target{"web", charStr("team-b")}
	hard := a4Flags{hard: true}
	shots := []a4Shot{
		{name: "no server", setup: a3NoServer, update: true},
		{name: "no server, epoch 0", setup: a3Both(a3NoServer, a3EpochZero), update: true},
		{name: "web in team-b (last listed)", setup: a4Answers, update: true},
		{name: "web in team-b, epoch 0", setup: a3Both(a4Answers, a3EpochZero), update: true},
		{name: "hard", setup: a4Answers, build: a4RefreshApp(webB, hard), update: true},
		{name: "web in team-a (first listed), hard", setup: a4Answers, build: a4RefreshApp(a4Target{"web", charStr("team-a")}, hard)},
		{name: "api without an app namespace", setup: a4Answers, build: a4RefreshApp(a4Target{"api", nil}, a4Flags{})},
		{name: "api with an empty app namespace", setup: a4Answers, build: a4RefreshApp(a4Target{"api", charStr("")}, a4Flags{})},
		{name: "403", setup: a4Forbidden(a4RefreshRoute("web")), update: true},
		{name: "403, hard", setup: a4Forbidden(a4RefreshRoute("web")), build: a4RefreshApp(webB, hard)},
		{name: "500, retried", setup: a3Both(a4Answers, a3Answer(a4RefreshRoute("web"), http.StatusInternalServerError, a1ArgoError(13, "internal error")))},
		{name: "empty app name: the service fails before a request", setup: a4Answers,
			build: a4RefreshApp(a4Target{"", charStr("team-b")}, a4Flags{}), update: true},
		{name: "server dropped after the build", setup: a4Answers, then: a3DropText, change: a3DropServer},
		{name: "context switched after the build", setup: a4Answers, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "403, context switched after the build", setup: a4Forbidden(a4RefreshRoute("web")),
			then: a3SwitchText, change: a3SwitchContext, update: true},
	}
	a4Golden(t, "refresh_app", a4RunShots(t, shots, a4RefreshApp(webB, a4Flags{})))
}

func a4RefreshSelected(f a4Flags) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.refreshMultipleApplications(f.hard) }
}

func TestChar_A4_RefreshMultipleApplications(t *testing.T) {
	a1ShortDelays(t)
	shots := []a4Shot{
		{name: "no server", setup: a4NoServer("api"), update: true},
		{name: "no server, epoch 0", setup: a4NoServerEpochZero("api"), update: true},
		{name: "no selection", setup: a4Answers, update: true},
		{name: "no selection, epoch 0", setup: a3Both(a4Answers, a3EpochZero), update: true},
		{name: "only entry set to false: nothing selected", setup: a4SelectMap(map[string]bool{"api": false}), update: true},
		{name: "api set to false, worker true: api skipped", setup: a4SelectMap(map[string]bool{"api": false, "worker": true}), update: true},
		{name: "1 selected: api", setup: a4Select("api"), update: true},
		{name: "1 selected: api, epoch 0", setup: a3Both(a4Select("api"), a3EpochZero), update: true},
		{name: "1 selected: api, hard", setup: a4Select("api"), build: a4RefreshSelected(a4Flags{hard: true}), update: true},
		{name: "3 selected: api, worker, web", setup: a4Select("api", "worker", "web"), unordered: true, update: true},
		{name: "web selected (team-a and team-b listed): the last listed, team-b", setup: a4Select("web")},
		{name: "web selected, state.Apps replaced after the build (team-b listed first)", setup: a4Select("web"),
			then: a4TeamBFirstText, change: a3TeamBFirst},
		{name: "an app not in state.Apps: no namespace", setup: a4Select("ghost")},
		{name: "an app without a namespace", setup: a3Both(a4Select("lone"), a4WithApps(append(charApps(), a4LoneApp())...))},
		{name: "1 of 3 fails: api answers 403", setup: a3Both(a4Forbidden(a4RefreshRoute("api")), a3Select("api", "worker", "web")),
			unordered: true, update: true},
		{name: "2 of 3 fail: api and worker answer 403", setup: a3Both(a4Forbidden(a4RefreshRoute("api")),
			a3Answer(a4RefreshRoute("worker"), http.StatusForbidden, a1ArgoError(7, "permission denied")), a3Select("api", "worker", "web")),
			unordered: true},
		{name: "every app fails: no canned answers (404)", setup: a3Select("api", "worker", "web"), unordered: true, update: true},
		{name: "selection changed after the build", setup: a4Select("api"), then: a4SelectionText, change: a4SelectionToWorker},
		{name: "server dropped after the build", setup: a4Select("api"), then: a3DropText, change: a3DropServer},
		{name: "context switched after the build", setup: a4Select("api"), then: a3SwitchText, change: a3SwitchContext, update: true},
	}
	a4Golden(t, "refresh_apps", a4RunShots(t, shots, a4RefreshSelected(a4Flags{})))
}

func a4Res(app, kind, name string) model.ResourceSyncTarget {
	return model.ResourceSyncTarget{AppName: app, Group: "apps", Kind: kind, Namespace: app + "-ns", Name: name}
}

type a4ResourceSync struct {
	targets []model.ResourceSyncTarget
	flags   a4Flags
}

func a4SyncResources(r a4ResourceSync) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.syncSelectedResources(r.targets, r.flags.prune, r.flags.force) }
}

func a4OneWebTarget(f a4Flags) func(m *Model) tea.Cmd {
	return a4SyncResources(a4ResourceSync{[]model.ResourceSyncTarget{a4Res("web", "Deployment", "web")}, f})
}

func a4ThreeTargets() []model.ResourceSyncTarget {
	return []model.ResourceSyncTarget{a4Res("web", "Deployment", "web"), a4Res("api", "Deployment", "api"),
		{AppName: "web", Kind: "ConfigMap", Namespace: "web-ns", Name: "web-config"}}
}

func a4ResourceShots() []a4Shot {
	one := func(app string) func(m *Model) tea.Cmd {
		return a4SyncResources(a4ResourceSync{[]model.ResourceSyncTarget{a4Res(app, "Deployment", app)}, a4Flags{}})
	}
	return []a4Shot{
		{name: "web: the first listed web with a namespace, team-a", setup: a4Answers},
		{name: "web, first listed without a namespace: team-b",
			setup: a3Both(a4Answers, a4WithApps(a4WebWithoutNamespace(), charApps()[1], charApps()[3]))},
		{name: "an app not in state.Apps: no namespace", setup: a4Answers, build: one("ghost")},
		{name: "an app without a namespace", setup: a3Both(a4Answers, a4WithApps(append(charApps(), a4LoneApp())...)), build: one("lone")},
		{name: "web, state.Apps replaced after the build (team-b listed first)", setup: a4Answers,
			then: a4TeamBFirstText, change: a3TeamBFirst},
	}
}

func TestChar_A4_SyncSelectedResources(t *testing.T) {
	a1ShortDelays(t)
	three := a4SyncResources(a4ResourceSync{a4ThreeTargets(), a4Flags{}})
	apiFails := a4Forbidden(a4SyncRoute("api"))
	shots := []a4Shot{
		{name: "no server", setup: a3NoServer, update: true},
		{name: "no server, epoch 0", setup: a3Both(a3NoServer, a3EpochZero), update: true},
		{name: "no targets", setup: a4Answers, build: a4SyncResources(a4ResourceSync{}), update: true},
		{name: "no targets, epoch 0", setup: a3Both(a4Answers, a3EpochZero), build: a4SyncResources(a4ResourceSync{}), update: true},
		{name: "1 target, no prune, no force", setup: a4Answers, update: true},
		{name: "1 target, prune", setup: a4Answers, build: a4OneWebTarget(a4Flags{prune: true})},
		{name: "1 target, force", setup: a4Answers, build: a4OneWebTarget(a4Flags{force: true})},
		{name: "1 target, prune and force", setup: a4Answers, build: a4OneWebTarget(a4Flags{prune: true, force: true})},
		{name: "3 targets across 2 apps", setup: a4Answers, build: three, unordered: true, update: true},
		{name: "3 targets across 2 apps, api answers 403", setup: apiFails, build: three, unordered: true, update: true},
		{name: "3 targets across 2 apps, api answers 403, epoch 0", setup: a3Both(apiFails, a3EpochZero), build: three, unordered: true, update: true},
		{name: "1 target, web answers 403", setup: a4Forbidden(a4SyncRoute("web"))},
		{name: "3 targets across 2 apps, api answers 403, web 404 (failure parts sorted by the test)",
			setup: a3Both(apiFails, a3Answer(a4SyncRoute("web"), http.StatusNotFound, a1ArgoError(5, "applications.argoproj.io \"web\" not found"))),
			build: three, unordered: true, update: true},
		{name: "server dropped after the build", setup: a4Answers, then: a3DropText, change: a3DropServer},
		{name: "context switched after the build", setup: a4Answers, then: a3SwitchText, change: a3SwitchContext, update: true},
		{name: "api answers 403, context switched after the build", setup: apiFails, build: three, unordered: true,
			then: a3SwitchText, change: a3SwitchContext, update: true},
	}
	shots = append(shots, a4ResourceShots()...)
	a4Golden(t, "sync_resources", a4RunShots(t, shots, a4OneWebTarget(a4Flags{})))
}

func TestChar_A4_SyncSelectedApplicationsStopsAtFirstFailure(t *testing.T) {
	a1ShortDelays(t)
	a1Logs(t)
	s := a1API(t)
	m := a1Model(s)
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api", "worker", "web"})
	from := s.mark()
	msg := charRunWithTimeout(t, m.syncSelectedApplications(false, false, false))
	failed, ok := msg.(model.StructuredErrorMsg)
	if !ok {
		t.Fatalf("every sync answers 404: want a StructuredErrorMsg, got %T", msg)
	}
	reqs := s.log.Requests()[from:]
	if len(reqs) != 1 {
		t.Fatalf("multi-sync stops at the first failure: want 1 request, got %d: %v", len(reqs), reqs)
	}
	want := "/api/v1/applications/" + failed.Context["appName"].(string) + "/sync"
	if reqs[0].Path != want {
		t.Fatalf("the failure names %q, the request went to %q", want, reqs[0].Path)
	}
}
