package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

const (
	pruneWaitMessage = "waiting for pruning confirmation of /ConfigMap/orphan-config and 2 more resources"
	pruneWaitGlyph   = "‖"
	pruneWaitTree    = `{"nodes":[
		{"uid":"d","kind":"Deployment","name":"web","namespace":"demo","health":{"status":"Healthy"}},
		{"uid":"c","kind":"ConfigMap","name":"orphan-config","namespace":"demo","health":{"status":"Healthy"}},
		{"uid":"n","kind":"Namespace","name":"legacy","health":{"status":"Healthy"}}
	]}`
	pruneWaitShopRow = 2
)

func pruneWaitApps() []string {
	return []string{
		`{"metadata":{"name":"billing","namespace":"argocd"},"spec":{"syncPolicy":{"automated":{}}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"},"operationState":{"phase":"Succeeded"}}}`,
		fakeRunningApp("legacy-jobs", "argocd", pruneWaitMessage),
		strings.Replace(fakeRunningApp("shop", "argocd", pruneWaitMessage), `"spec":{}`, `"spec":{"syncPolicy":{"automated":{}}}`, 1),
		strings.Replace(fakeRunningApp("web", "argocd", "waiting for healthy state of apps/Deployment/web"), "Healthy", "Degraded", 1),
	}
}

func pruneWaitListedModel(t *testing.T, size [2]int, apps ...string) (*Model, []tea.Msg, *fakeArgoCDApps) {
	t.Helper()
	v11KeepTheme(t)
	server, url := startFakeArgoCDApps(t, apps...)
	m := v11Model(size[0], size[1])
	m.state.Apps = nil
	m.state.Server = &model.Server{BaseURL: url, Token: "t"}
	m.watchChan = make(chan services.ArgoApiEvent)
	return m, pruneWaitLoadList(m), server
}

func pruneWaitLoadList(m *Model) []tea.Msg {
	_, cmd := m.Update(m.startLoadingApplications()())
	return pruneWaitRunTogether(cmd)
}

func pruneWaitRunTogether(cmd tea.Cmd) []tea.Msg {
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		return nil
	}
	msgs := make([]tea.Msg, len(batch))
	var wg sync.WaitGroup
	for i, c := range batch {
		wg.Go(func() { msgs[i] = c() })
	}
	wg.Wait()
	return slices.DeleteFunc(msgs, func(msg tea.Msg) bool {
		_, setsMode := msg.(model.SetModeMsg)
		return setsMode
	})
}

func pruneWaitDeliver(m *Model, msgs []tea.Msg) {
	for _, msg := range msgs {
		m.Update(msg)
	}
}

func pruneWaitModel(t *testing.T, cols, rows int) (*Model, *fakeArgoCDApps) {
	t.Helper()
	m, reads, server := pruneWaitListedModel(t, [2]int{cols, rows}, pruneWaitApps()...)
	pruneWaitDeliver(m, reads)
	return m, server
}

func pruneWaitOpenShopTree(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.Update(model.ResourceTreeLoadedMsg{AppName: "shop", AppNamespace: "argocd", Health: "Healthy", Sync: "OutOfSync", TreeJSON: []byte(pruneWaitTree)})
}

func pruneWaitLineWith(t *testing.T, screen, text string) string {
	t.Helper()
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(stripANSI(line), text) {
			return line
		}
	}
	t.Fatalf("no line with %q in:\n%s", text, stripANSI(screen))
	return ""
}

func TestPruneWait_ListLoadMarksEveryWaitingRow(t *testing.T) {
	cases := []struct {
		name          string
		cols          int
		waiting, idle string
	}{
		{"wide", 100, pruneWaitGlyph + " Waiting ", "^ OutOfSync "},
		{"40 columns", 40, " " + pruneWaitGlyph + "  V", " ^  !"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := pruneWaitModel(t, tc.cols, 24)

			list := m.renderListView(12)

			for _, app := range []string{"legacy-jobs", "shop"} {
				if row := stripANSI(pruneWaitLineWith(t, list, app)); !strings.Contains(row, tc.waiting) {
					t.Errorf("%s row %q does not hold %q", app, row, tc.waiting)
				}
			}
			if row := stripANSI(pruneWaitLineWith(t, list, "web")); !strings.Contains(row, tc.idle) || strings.Contains(row, pruneWaitGlyph) {
				t.Errorf("web row %q, want %q and no mark", row, tc.idle)
			}
		})
	}
}

func TestPruneWait_MarkedRowsKeepTheWidthOfTheOtherRows(t *testing.T) {
	for _, cols := range []int{40, 51, 80, 100} {
		m, _ := pruneWaitModel(t, cols, 24)
		list := m.renderListView(12)
		marked, plain := pruneWaitLineWith(t, list, "│ le"), pruneWaitLineWith(t, list, "│ bi")
		if lipgloss.Width(marked) != lipgloss.Width(plain) {
			t.Errorf("%d columns: marked row is %d wide, plain row %d", cols, lipgloss.Width(marked), lipgloss.Width(plain))
		}
	}
}

func TestPruneWait_MarkUsesTheWarningColourAwayFromTheCursor(t *testing.T) {
	m, _ := pruneWaitModel(t, 100, 24)
	v11PinTheme(t)
	coloured := lipgloss.NewStyle().Foreground(currentPalette.Warning).Render(pruneWaitGlyph + " Waiting")

	m.state.Navigation.SelectedIdx = 0
	if row := pruneWaitLineWith(t, m.renderListView(12), "shop"); !strings.Contains(row, coloured) {
		t.Errorf("row %q does not hold the mark in the warning colour %q", row, coloured)
	}

	m.state.Navigation.SelectedIdx = pruneWaitShopRow
	row := pruneWaitLineWith(t, m.renderListView(12), "shop")
	if strings.Contains(row, coloured) || !strings.Contains(stripANSI(row), pruneWaitGlyph+" Waiting") {
		t.Errorf("cursor row %q must keep the mark and leave the colour to the highlight", row)
	}
}

func TestPruneWait_WatchEventSetsAndClearsTheMark(t *testing.T) {
	m, _ := pruneWaitModel(t, 100, 24)
	srv, log := charAPI(t)
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "t"}
	log.answer("GET /api/v1/stream/applications", http.StatusOK, strings.Join([]string{
		`data: {"result":{"type":"MODIFIED","application":{"metadata":{"name":"billing","namespace":"argocd"},"spec":{},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"},"operationState":{"phase":"Running","message":"` + pruneWaitMessage + `","operation":{"sync":{"prune":true}}}}}}}`,
		`data: {"result":{"type":"MODIFIED","application":{"metadata":{"name":"shop","namespace":"argocd"},"spec":{},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"},"operationState":{"phase":"Succeeded","message":"successfully synced"}}}}}`,
	}, "\n")+"\n")

	m = pruneWaitApplyWatchedApps(t, m, 2)

	list := stripANSI(m.renderListView(12))
	if row := pruneWaitLineWith(t, list, "billing"); !strings.Contains(row, pruneWaitGlyph+" Waiting") {
		t.Errorf("billing row %q does not show the wait that the watch reported", row)
	}
	if row := pruneWaitLineWith(t, list, "shop"); strings.Contains(row, pruneWaitGlyph) || !strings.Contains(row, "V Synced") {
		t.Errorf("shop row %q still shows the wait after the sync ended", row)
	}
}

func pruneWaitApplyWatchedApps(t *testing.T, m *Model, count int) *Model {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	events, cleanup, err := services.NewArgoApiService(m.state.Server).WatchApplicationsWithOptions(ctx, m.state.Server, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	var ops []model.AppBatchOperation
	for len(ops) < count {
		ops = append(ops, pruneWaitNextOperations(t, ctx, events)...)
	}
	return applyWatchOps(t, m, ops...)
}

func pruneWaitNextOperations(t *testing.T, ctx context.Context, events <-chan services.ArgoApiEvent) []model.AppBatchOperation {
	t.Helper()
	select {
	case ev := <-events:
		if op, ok := classifyWatchEvent(ev, 0).toBatchOperation(); ok {
			return []model.AppBatchOperation{op}
		}
	case <-ctx.Done():
		t.Fatal("the watch sent fewer app events than the test needs")
	}
	return nil
}

func TestPruneWait_TreeRootSaysWhatTheSyncWaitsOn(t *testing.T) {
	m, _ := pruneWaitModel(t, 100, 24)

	pruneWaitOpenShopTree(m)

	root := stripANSI(pruneWaitLineWith(t, m.renderTreePanel(12, 100), "[shop]"))
	if want := "Application [shop] (Healthy, OutOfSync) · ‖ waiting on prune confirmation"; !strings.Contains(root, want) {
		t.Errorf("root row %q does not hold %q", root, want)
	}
}

func pruneWaitPaneDetails() *model.SyncStatusDetails {
	return api.ConvertOperationState(api.ArgoApplication{Status: api.ApplicationStatus{OperationState: api.OperationState{
		Phase:     "Running",
		Message:   pruneWaitMessage,
		StartedAt: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
		Operation: api.Operation{Sync: &api.SyncOperation{Prune: true}},
	}}})
}

func TestPruneWait_PaneNamesTheWaitFromTheOperationMessageAlone(t *testing.T) {
	for _, width := range []int{34, 46, 74} {
		body := stripANSI(strings.Join(renderSyncStatusBody(pruneWaitPaneDetails(), width, time.Date(2026, 12, 22, 9, 3, 0, 0, time.UTC), ""), "\n"))

		if row := pruneWaitLineWith(t, body, "Waiting on"); !strings.Contains(row, "prune confirmation") {
			t.Errorf("width %d: row %q does not name the prune confirmation", width, row)
		}
	}
}

func TestPruneWait_PaneOffersTheKeyAtEveryWidth(t *testing.T) {
	for cols, width := range map[int]int{100: 46, 80: 74, 40: 34} {
		t.Run(fmt.Sprintf("%d columns", cols), func(t *testing.T) {
			lines := strings.Split(stripANSI(strings.Join(renderSyncStatusBody(pruneWaitPaneDetails(), width, time.Date(2026, 12, 22, 9, 3, 0, 0, time.UTC), ""), "\n")), "\n")
			row := slices.Index(lines, pruneWaitLineWith(t, strings.Join(lines, "\n"), "Waiting on"))

			want := []string{"Waiting on    prune confirmation  [c] confirm"}
			if cols == 40 {
				want = []string{"Waiting on    prune confirmation", "              [c] confirm"}
			}
			if got := lines[row : row+len(want)]; !slices.Equal(got, want) {
				t.Errorf("rows\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestPruneWait_PaneOffersNoKeyForASyncThatDoesNotWait(t *testing.T) {
	details := pruneWaitPaneDetails()
	details.AwaitingPruneConfirmation = false
	if body := stripANSI(strings.Join(renderSyncStatusBody(details, 46, time.Now(), ""), "\n")); strings.Contains(body, "[c]") {
		t.Errorf("the pane offers a key that does nothing:\n%s", body)
	}
}

func pruneWaitStatusLine(m *Model) string {
	return strings.TrimSpace(stripANSI(m.renderStatusLine()))
}

func TestPruneWait_StatusLineNamesTheKeyWhileTheTargetWaits(t *testing.T) {
	for _, cols := range []int{100, 80, 40} {
		m, _ := pruneWaitModel(t, cols, 24)
		m.state.Navigation.SelectedIdx = pruneWaitShopRow
		if got := pruneWaitStatusLine(m); !strings.HasSuffix(got, " c: confirm prune • Ready • 3/4") {
			t.Errorf("%d columns, list: status line %q", cols, got)
		}
		pruneWaitOpenShopTree(m)
		if got := pruneWaitStatusLine(m); !strings.HasSuffix(got, " c: confirm prune • Ready • 1/4") {
			t.Errorf("%d columns, tree: status line %q", cols, got)
		}
		m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "shop", AppNamespace: "argocd"}, Details: pruneWaitPaneDetails()}
		if got := pruneWaitStatusLine(m); !strings.HasSuffix(got, " c: confirm prune • Ready • 1/4") {
			t.Errorf("%d columns, pane: status line %q", cols, got)
		}
	}
}

func TestPruneWait_StatusLineOffersNoKeyThatDoesNothing(t *testing.T) {
	cases := map[string]func(m *Model){
		"other app under the cursor": func(m *Model) { m.state.Navigation.SelectedIdx = 0 },
		"dialog open":                func(m *Model) { m.state.Mode = model.ModeConfirmPrune },
		"other view":                 func(m *Model) { m.state.Navigation.View = model.ViewClusters },
		"pane says the wait is over": func(m *Model) {
			pruneWaitOpenShopTree(m)
			m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "shop", AppNamespace: "argocd"}, Details: &model.SyncStatusDetails{Phase: "Running"}}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m, _ := pruneWaitModel(t, 100, 24)
			m.state.Navigation.SelectedIdx = pruneWaitShopRow
			change(m)
			if got := pruneWaitStatusLine(m); strings.Contains(got, "confirm prune") {
				t.Errorf("status line %q", got)
			}
		})
	}
}

func TestPruneWait_ANoticeTakesThePlaceOfTheKey(t *testing.T) {
	m, _ := pruneWaitModel(t, 100, 24)
	m.state.Navigation.SelectedIdx = pruneWaitShopRow
	m.showFooterNotice("Prune confirmed for argocd/shop")

	if got := pruneWaitStatusLine(m); !strings.HasSuffix(got, " Prune confirmed for argocd/shop • Ready • 3/4") || strings.Contains(got, "c: confirm") {
		t.Errorf("status line %q", got)
	}
}

func TestPruneWait_HelpListsTheKeyForTheListAndTheTree(t *testing.T) {
	m := buildBaseModel(140, 60)
	help := stripANSI(m.renderHelpModal())
	if got := strings.Count(help, "confirm prune"); got != 2 {
		t.Errorf("the help names the key %d times, want once each for the list and the tree:\n%s", got, help)
	}
}

func TestGolden_PruneWait_List(t *testing.T) {
	for name, cols := range map[string]int{"prune_wait_list_100": 100, "prune_wait_list_40": 40} {
		m, _ := pruneWaitModel(t, cols, 24)
		m.state.Navigation.SelectedIdx = pruneWaitShopRow
		compareWithGolden(t, name, stripANSI(m.renderListView(8)))
	}
}

func TestGolden_PruneWait_Tree(t *testing.T) {
	m, _ := pruneWaitModel(t, 100, 24)
	pruneWaitOpenShopTree(m)
	compareWithGolden(t, "prune_wait_tree_100", stripANSI(m.renderTreePanel(8, 100)))
}
