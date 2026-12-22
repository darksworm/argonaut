package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

var pruneWaitWide = [2]int{100, 24}

func pruneWaitMarkedApps(m *Model) []string {
	var marked []string
	for _, app := range m.state.Apps {
		if app.SyncOp != nil && app.SyncOp.AwaitingPruneConfirmation {
			marked = append(marked, *app.AppNamespace+"/"+app.Name)
		}
	}
	return marked
}

func pruneWaitRequireMarked(t *testing.T, m *Model, want ...string) {
	t.Helper()
	if got := pruneWaitMarkedApps(m); !slices.Equal(got, want) {
		t.Errorf("marked apps = %v, want %v", got, want)
	}
}

func TestRunningSyncReads_AskOncePerRunningSyncAndForNoOtherApp(t *testing.T) {
	_, server := pruneWaitModel(t, 100, 24)

	got := server.seen()
	slices.Sort(got)
	want := []string{
		"GET /api/v1/applications",
		"GET /api/v1/applications/legacy-jobs?appNamespace=argocd",
		"GET /api/v1/applications/shop?appNamespace=argocd",
		"GET /api/v1/applications/web?appNamespace=argocd",
	}
	if !slices.Equal(got, want) {
		t.Errorf("requests\n got %q\nwant %q", got, want)
	}
}

func TestRunningSyncReads_NoRunningSyncMeansNoExtraRequest(t *testing.T) {
	_, _, server := pruneWaitListedModel(t, pruneWaitWide, pruneWaitApps()[0])

	if got := server.seen(); !slices.Equal(got, []string{"GET /api/v1/applications"}) {
		t.Errorf("requests = %q, want the list alone", got)
	}
}

func TestRunningSyncReads_AtMostFourAtOnce(t *testing.T) {
	var apps, want []string
	for i := range 12 {
		name := fmt.Sprintf("app-%02d", i)
		apps, want = append(apps, fakeRunningApp(name, "argocd", pruneWaitMessage)), append(want, "argocd/"+name)
	}
	m, _, server := pruneWaitListedModel(t, pruneWaitWide, apps...)
	server.slowReads = 20 * time.Millisecond

	pruneWaitDeliver(m, pruneWaitLoadList(m))

	pruneWaitRequireMarked(t, m, want...)
	if server.maxReading > 4 {
		t.Errorf("%d reads at once, want at most 4", server.maxReading)
	}
}

func TestRunningSyncReads_TellAppsWithTheSameNameApart(t *testing.T) {
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide,
		fakeRunningApp("payments", "team-a", "waiting for healthy state of apps/Deployment/web"),
		fakeRunningApp("payments", "team-b", pruneWaitMessage))

	pruneWaitDeliver(m, reads)

	pruneWaitRequireMarked(t, m, "team-b/payments")
}

func TestRunningSyncReads_AReadThatIsOlderThanAWatchEventChangesNothing(t *testing.T) {
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide, fakeRunningApp("shop", "argocd", pruneWaitMessage))
	resumed := m.state.Apps[0]
	resumed.SyncOp = &model.SyncOpSummary{Phase: "Running", StartedAt: resumed.SyncOp.StartedAt}
	applyWatchOps(t, m, watchUpdateOp(resumed))

	pruneWaitDeliver(m, reads)

	pruneWaitRequireMarked(t, m)
}

func TestRunningSyncReads_AReadFromTheOldContextChangesNothing(t *testing.T) {
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide, fakeRunningApp("shop", "argocd", pruneWaitMessage))
	m.switchEpoch++

	pruneWaitDeliver(m, reads)

	pruneWaitRequireMarked(t, m)
}

func TestRunningSyncReads_AReadDoesNotBringADeletedAppBack(t *testing.T) {
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide, pruneWaitApps()...)
	m.state.Apps = m.state.Apps[:1]
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	pruneWaitDeliver(m, reads)

	if len(m.state.Apps) != 1 {
		t.Errorf("%d apps after late reads, want 1", len(m.state.Apps))
	}
}

func TestRunningSyncReads_AFailedReadSendsNoErrorThatWouldReplaceTheList(t *testing.T) {
	m, _, server := pruneWaitListedModel(t, pruneWaitWide, pruneWaitApps()...)
	server.failReads = true

	reads := pruneWaitLoadList(m)

	if len(reads) != 3 {
		t.Fatalf("%d reads, want 1 for each of the 3 running syncs", len(reads))
	}
	for _, msg := range reads {
		if msg != nil {
			t.Errorf("a failed read sent %T; an error message stops the watch and covers the list", msg)
		}
	}
	if list := stripANSI(m.renderListView(12)); !strings.Contains(list, "^ OutOfSync") {
		t.Errorf("the list lost its sync status:\n%s", list)
	}
}

func TestRunningSyncReads_AListReloadKeepsTheMarks(t *testing.T) {
	m, _ := pruneWaitModel(t, 100, 24)

	pruneWaitDeliver(m, pruneWaitLoadList(m))

	pruneWaitRequireMarked(t, m, "argocd/legacy-jobs", "argocd/shop")
}

func TestRunningSyncReads_AnOpenTreeGetsTheMarkWhenTheReadArrives(t *testing.T) {
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide, pruneWaitApps()...)
	app := m.state.Apps[pruneWaitShopRow]
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: app.Name, AppNamespace: app.AppNamespace}
	pruneWaitOpenShopTree(m)

	pruneWaitDeliver(m, reads)

	if root := stripANSI(pruneWaitLineWith(t, m.renderTreePanel(12, 100), "[shop]")); !strings.Contains(root, "waiting on prune confirmation") {
		t.Errorf("root row %q does not show the wait", root)
	}
}

func TestRunningSyncReads_ALateReadKeepsASyncPolicyThatWasSavedMeanwhile(t *testing.T) {
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide, fakeRunningApp("shop", "argocd", pruneWaitMessage))
	m.state.Apps[0].AutoSyncEnabled = true

	pruneWaitDeliver(m, reads)

	pruneWaitRequireMarked(t, m, "argocd/shop")
	if !m.state.Apps[0].AutoSyncEnabled {
		t.Error("a read from before the save turned auto-sync off again on the row")
	}
}

func TestRunningSyncReads_LeaveTheIndexInStepWithTheApps(t *testing.T) {
	owned := strings.Replace(fakeRunningApp("shop", "argocd", pruneWaitMessage), `"namespace":"argocd"`, `"namespace":"argocd","ownerReferences":[{"kind":"ApplicationSet","name":"shops"}]`, 1)
	m, reads, _ := pruneWaitListedModel(t, pruneWaitWide, owned)

	pruneWaitDeliver(m, reads)

	pruneWaitRequireMarked(t, m, "argocd/shop")
	if want := model.BuildAppIndex(m.state.Apps); !reflect.DeepEqual(m.state.Index, want) {
		t.Errorf("index\n got %+v\nwant %+v", m.state.Index, want)
	}
}

func pruneWaitManyRunningApps() []string {
	var apps []string
	for i := range 12 {
		apps = append(apps, fakeRunningApp(fmt.Sprintf("app-%02d", i), "argocd", pruneWaitMessage))
	}
	return apps
}

type pruneWaitSlowReads struct {
	msgs           <-chan []tea.Msg
	requestsBefore int
}

func pruneWaitStartSlowReads(t *testing.T, m *Model, server *fakeArgoCDApps) pruneWaitSlowReads {
	t.Helper()
	server.slowReads = 300 * time.Millisecond
	_, cmd := m.Update(m.startLoadingApplications()())
	before := len(server.seen())
	done := make(chan []tea.Msg, 1)
	go func() { done <- pruneWaitRunTogether(cmd) }()
	deadline := time.Now().Add(10 * time.Second)
	for server.readingNow() < 4 {
		if time.Now().After(deadline) {
			t.Fatal("the first 4 reads did not start")
		}
		time.Sleep(time.Millisecond)
	}
	return pruneWaitSlowReads{msgs: done, requestsBefore: before}
}

func pruneWaitRequireStoppedReads(t *testing.T, server *fakeArgoCDApps, reads pruneWaitSlowReads) {
	t.Helper()
	for _, msg := range <-reads.msgs {
		if msg != nil {
			t.Errorf("a stopped read sent %T", msg)
		}
	}
	if got := len(server.seen()) - reads.requestsBefore; got != 4 {
		t.Errorf("%d reads reached the server, want only the 4 that had started", got)
	}
}

func TestRunningSyncReads_AContextSwitchStopsTheReadsOfTheOldServer(t *testing.T) {
	m, _, server := pruneWaitListedModel(t, pruneWaitWide, pruneWaitManyRunningApps()...)
	reads := pruneWaitStartSlowReads(t, m, server)

	m.Update(model.ContextSwitchResultMsg{ContextName: "other", Server: &model.Server{BaseURL: "http://other.invalid"}})

	pruneWaitRequireStoppedReads(t, server, reads)
}

func TestRunningSyncReads_ANewListLoadStopsTheReadsOfTheOldOne(t *testing.T) {
	m, _, server := pruneWaitListedModel(t, pruneWaitWide, pruneWaitManyRunningApps()...)
	reads := pruneWaitStartSlowReads(t, m, server)

	m.Update(model.AppsLoadedMsg{Apps: m.state.Apps, SwitchEpoch: m.switchEpoch})

	pruneWaitRequireStoppedReads(t, server, reads)
}
