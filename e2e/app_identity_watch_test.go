//go:build e2e && unix

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// ADR-0004: an app is identified by (Name, AppNamespace). These tests drive
// the apps watch stream with two Applications that share the name "payments"
// and live in the Argo CD namespaces team-a and team-b. The apps list has no
// namespace column, so the two rows are told apart by their AUTO-SYNC cell:
// team-a has automated sync ("Enabled"), every other namespace has it "Off".

const sameNameApp = "payments"

type sameNameAppState struct {
	ns       string
	sync     string
	health   string
	autoSync bool
	opPhase  string // "" = no operationState
}

func (a sameNameAppState) json() string {
	syncPolicy := ""
	if a.autoSync {
		syncPolicy = `,"syncPolicy":{"automated":{}}`
	}
	opState := ""
	if a.opPhase != "" {
		started := time.Now().Add(-1 * time.Minute).UTC().Format(time.RFC3339)
		opState = fmt.Sprintf(`,"operationState":{"phase":%q,"startedAt":%q,"operation":{"sync":{"revision":"HEAD"}}}`, a.opPhase, started)
	}
	return fmt.Sprintf(`{"metadata":{"name":%q,"namespace":%q},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"payments"}%s},"status":{"sync":{"status":%q},"health":{"status":%q}%s}}`,
		sameNameApp, a.ns, syncPolicy, a.sync, a.health, opState)
}

// sameNameWatchServer is a mock Argo CD whose list reflects every pushed
// watch event, and whose watch stream stays open and replays all events on
// each (re)connect. Replays are idempotent, so a watch restart cannot change
// the outcome.
type sameNameWatchServer struct {
	srv *httptest.Server

	mu     sync.Mutex
	order  []string // namespaces in list order
	apps   map[string]sameNameAppState
	events []string
	notify chan struct{}
	done   chan struct{}
}

func newSameNameWatchServer(t *testing.T, initial ...sameNameAppState) *sameNameWatchServer {
	t.Helper()
	s := &sameNameWatchServer{
		apps:   make(map[string]sameNameAppState),
		notify: make(chan struct{}),
		done:   make(chan struct{}),
	}
	for _, a := range initial {
		s.order = append(s.order, a.ns)
		s.apps[a.ns] = a
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications", s.serveList)
	mux.HandleFunc("/api/v1/applications/"+sameNameApp+"/resource-tree", serveSameNameTree)
	mux.HandleFunc("/api/v1/applications/"+sameNameApp, s.serveApp)
	mux.HandleFunc("/api/v1/stream/applications", s.serveStream)
	s.srv = httptest.NewServer(mux)
	t.Cleanup(func() {
		close(s.done)
		s.srv.Close()
	})
	return s
}

func (s *sameNameWatchServer) serveList(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	items := make([]string, 0, len(s.order))
	for _, ns := range s.order {
		items = append(items, s.apps[ns].json())
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(wrapListResponse("["+strings.Join(items, ",")+"]", "1000")))
}

func serveSameNameTree(w http.ResponseWriter, r *http.Request) {
	uid := "dep-" + r.URL.Query().Get("appNamespace")
	_, _ = w.Write([]byte(`{"nodes":[{"kind":"Deployment","name":"payments-api","namespace":"payments","version":"v1","group":"apps","uid":"` + uid + `","status":"Synced","health":{"status":"Healthy"}}]}`))
}

func (s *sameNameWatchServer) serveApp(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	a, ok := s.apps[r.URL.Query().Get("appNamespace")]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(a.json()))
}

// serveStream keeps the watch open and replays every event on each
// (re)connect, then sends new ones as push adds them.
func (s *sameNameWatchServer) serveStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	sent := 0
	for {
		pending, notify := s.eventsSince(sent)
		writeSSE(w, pending)
		sent += len(pending)
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		case <-notify:
		}
	}
}

func (s *sameNameWatchServer) eventsSince(sent int) ([]string, chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.events[sent:]...), s.notify
}

func writeSSE(w http.ResponseWriter, events []string) {
	for _, ev := range events {
		_, _ = w.Write([]byte(sseEvent(ev)))
	}
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}
}

// push sends watch events in one flush and applies them to the list state.
// Each event is "MODIFIED", "ADDED" or "DELETED" with the app's state.
func (s *sameNameWatchServer) push(events ...sameNameWatchEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range events {
		switch e.typ {
		case "DELETED":
			delete(s.apps, e.app.ns)
			for i, ns := range s.order {
				if ns == e.app.ns {
					s.order = append(s.order[:i], s.order[i+1:]...)
					break
				}
			}
		default:
			if _, ok := s.apps[e.app.ns]; !ok {
				s.order = append(s.order, e.app.ns)
			}
			s.apps[e.app.ns] = e.app
		}
		s.events = append(s.events, fmt.Sprintf(`{"result":{"type":%q,"application":%s}}`, e.typ, e.app.json()))
	}
	close(s.notify)
	s.notify = make(chan struct{})
}

type sameNameWatchEvent struct {
	typ string
	app sameNameAppState
}

func sameNameInitialApps() []sameNameAppState {
	return []sameNameAppState{
		{ns: "team-a", sync: "Synced", health: "Healthy", autoSync: true, opPhase: "Succeeded"},
		{ns: "team-b", sync: "Synced", health: "Healthy"},
	}
}

// sameNameRows returns the apps-list rows of the "payments" apps, top to bottom.
func sameNameRows(screen string) []string {
	var rows []string
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, sameNameApp) && (strings.Contains(line, "Enabled") || strings.Contains(line, "Off")) {
			rows = append(rows, line)
		}
	}
	return rows
}

func startSameNameApps(t *testing.T, s *sameNameWatchServer) *TUITestFramework {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, s.srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}
	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Fatalf("clusters not ready\n%s", tf.Screen())
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()
	if !waitUntil(t, func() bool { return len(sameNameRows(tf.Screen())) == 2 }, 5*time.Second) {
		t.Fatalf("expected 2 %q rows in the apps list\n%s", sameNameApp, tf.Screen())
	}
	return tf
}

// teamARow returns the single row with automated sync (the team-a app).
func teamARow(t *testing.T, rows []string) string {
	t.Helper()
	var found []string
	for _, r := range rows {
		if strings.Contains(r, "Enabled") {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		t.Fatalf("expected exactly 1 team-a row (AUTO-SYNC Enabled), got %d:\n%s", len(found), strings.Join(rows, "\n"))
	}
	return found[0]
}

// NameToIndex keeps the last index per name, so team-b (listed last) is the
// one a name-only lookup finds. Updating team-a first exposes a name-only
// match; updating team-b afterwards covers the other position.
func TestWatchSameName_UpdateChangesOnlyItsNamespace(t *testing.T) {
	t.Parallel()
	s := newSameNameWatchServer(t, sameNameInitialApps()...)
	tf := startSameNameApps(t, s)

	s.push(sameNameWatchEvent{"MODIFIED", sameNameAppState{ns: "team-a", sync: "OutOfSync", health: "Degraded", autoSync: true, opPhase: "Succeeded"}})
	a, b := waitForSameNameRows(t, tf, "Degraded")
	if !strings.Contains(a, "OutOfSync") || !strings.Contains(a, "Degraded") {
		t.Errorf("team-a row did not get its update: %q", a)
	}
	if !strings.Contains(b, "Synced") || strings.Contains(b, "OutOfSync") || !strings.Contains(b, "Healthy") {
		t.Fatalf("team-b row changed by a team-a watch update (a lookup by name alone finds team-b, the last in the list): %q", b)
	}

	s.push(sameNameWatchEvent{"MODIFIED", sameNameAppState{ns: "team-b", sync: "Synced", health: "Progressing"}})
	a, b = waitForSameNameRows(t, tf, "Progressing")
	if !strings.Contains(a, "OutOfSync") || !strings.Contains(a, "Degraded") {
		t.Errorf("team-a row changed by a team-b watch update: %q", a)
	}
	if !strings.Contains(b, "Progressing") {
		t.Errorf("team-b row did not get its update: %q", b)
	}
}

// waitForSameNameRows waits until marker is on screen and the watch batch
// window has passed, then returns the team-a and team-b rows.
func waitForSameNameRows(t *testing.T, tf *TUITestFramework, marker string) (teamA, teamB string) {
	t.Helper()
	if !waitUntil(t, func() bool { return strings.Contains(tf.Screen(), marker) }, 5*time.Second) {
		t.Fatalf("watch update with %q was not applied\n%s", marker, tf.Screen())
	}
	const pastTheWatchBatchWindow = 700 * time.Millisecond
	time.Sleep(pastTheWatchBatchWindow) // past the 500ms watch batch window
	rows := sameNameRows(tf.Screen())
	if len(rows) != 2 {
		t.Fatalf("expected 2 %q rows, got %d\n%s", sameNameApp, len(rows), tf.Screen())
	}
	teamA = teamARow(t, rows)
	for _, r := range rows {
		if r != teamA {
			teamB = r
		}
	}
	return teamA, teamB
}

func TestWatchSameName_NewNamespaceIsAppended(t *testing.T) {
	t.Parallel()
	s := newSameNameWatchServer(t, sameNameInitialApps()...)
	tf := startSameNameApps(t, s)

	s.push(sameNameWatchEvent{"ADDED", sameNameAppState{ns: "team-c", sync: "Unknown", health: "Missing"}})

	if !waitUntil(t, func() bool { return strings.Contains(tf.Screen(), "Missing") }, 5*time.Second) {
		t.Fatalf("watch ADDED for team-c was not applied\n%s", tf.Screen())
	}
	time.Sleep(700 * time.Millisecond)
	rows := sameNameRows(tf.Screen())
	if len(rows) != 3 {
		t.Fatalf("expected 3 %q rows after team-c was added, got %d\n%s", sameNameApp, len(rows), tf.Screen())
	}
	a := teamARow(t, rows)
	if !strings.Contains(a, "Synced") || !strings.Contains(a, "Healthy") {
		t.Errorf("team-a row changed by a team-c watch event: %q", a)
	}
}

// Deleting team-a (listed first) exposes a name-only match, which removes
// team-b (the last index for the name) instead.
func TestWatchSameName_DeleteRemovesOnlyItsNamespace(t *testing.T) {
	t.Parallel()
	s := newSameNameWatchServer(t, sameNameInitialApps()...)
	tf := startSameNameApps(t, s)

	s.push(sameNameWatchEvent{"DELETED", sameNameAppState{ns: "team-a", sync: "Synced", health: "Healthy", autoSync: true}})

	if !waitUntil(t, func() bool { return len(sameNameRows(tf.Screen())) == 1 }, 5*time.Second) {
		t.Fatalf("watch DELETED for team-a was not applied\n%s", tf.Screen())
	}
	time.Sleep(700 * time.Millisecond)
	rows := sameNameRows(tf.Screen())
	if len(rows) != 1 || !strings.Contains(rows[0], "Off") {
		t.Fatalf("deleting team-a must leave the team-b row (AUTO-SYNC Off), but a lookup by name alone removes it, the last in the list; got:\n%s", strings.Join(rows, "\n"))
	}
}

func TestWatchSameName_TreeSummaryIgnoresOtherNamespace(t *testing.T) {
	t.Parallel()
	s := newSameNameWatchServer(t, sameNameInitialApps()...)
	tf := startSameNameApps(t, s)

	moveCursorToTeamARow(t, tf)
	_ = tf.Enter()
	if !tf.WaitForPlain("Application ["+sameNameApp+"]", 5*time.Second) {
		t.Fatalf("tree did not open\n%s", tf.Screen())
	}
	if !tf.WaitForScreen("· ✔ synced", 5*time.Second) {
		t.Fatalf("team-a tree should show its own Succeeded operation\n%s", tf.Screen())
	}

	// One flush: team-a starts a sync, then team-b's sync fails. The team-a
	// tree must show only its own operation.
	s.push(
		sameNameWatchEvent{"MODIFIED", sameNameAppState{ns: "team-a", sync: "Synced", health: "Healthy", autoSync: true, opPhase: "Running"}},
		sameNameWatchEvent{"MODIFIED", sameNameAppState{ns: "team-b", sync: "OutOfSync", health: "Degraded", opPhase: "Failed"}},
	)

	if !tf.WaitForScreen("· ◌ syncing", 5*time.Second) {
		t.Fatalf("team-a tree did not show its Running operation\n%s", tf.Screen())
	}
	const longEnoughForAStrayTeamBWriteToLand = 1200 * time.Millisecond
	time.Sleep(longEnoughForAStrayTeamBWriteToLand) // past the batch window, so a stray team-b write would land
	screen := tf.Screen()
	if strings.Contains(screen, "sync failed") {
		t.Fatalf("team-a tree shows team-b's failed sync\n%s", screen)
	}
	if !strings.Contains(screen, "· ◌ syncing") {
		t.Fatalf("team-a tree lost its Running operation\n%s", screen)
	}
}

func moveCursorToTeamARow(t *testing.T, tf *TUITestFramework) {
	t.Helper()
	rows := sameNameRows(tf.Screen())
	for i := 0; i < len(rows) && !strings.Contains(rows[i], "Enabled"); i++ {
		_ = tf.Send("j")
		time.Sleep(50 * time.Millisecond)
	}
}
