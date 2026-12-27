package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

var v1Now = time.Date(2026, 8, 4, 12, 2, 0, 0, time.UTC)

// v1Model builds a tree-view model with a fixed clock, a fixed user and an
// explicit refresh interval, so nothing depends on the config file on disk.
// Two apps share the name "shop" in different namespaces.
func v1Model(cols, rows int, interval string) *Model {
	m := buildBaseModel(cols, rows)
	m.state.Navigation.View = model.ViewTree
	m.now = func() time.Time { return v1Now }
	m.config = &config.ArgonautConfig{Events: config.EventsConfig{RefreshInterval: interval}}
	m.currentUsername = "alice"
	teamA, teamB := "team-a", "team-b"
	m.state.Apps = []model.App{
		{Name: "shop", AppNamespace: &teamA, AutoSyncEnabled: true, AutoSyncPrune: true},
		{Name: "other", AutoSyncSelfHeal: true},
		{Name: "shop", AppNamespace: &teamB, AutoSyncSelfHeal: true},
	}
	return m
}

// v1Golden compares the raw output (ANSI kept) and its stripped text.
func v1Golden(t *testing.T, name, out string) {
	t.Helper()
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("%s: expected styled output, got no ANSI codes", name)
	}
	compareWithGolden(t, name+"_raw", out)
	compareWithGolden(t, name, stripANSI(out))
}

func v1RunningDetails() *model.SyncStatusDetails {
	return &model.SyncStatusDetails{
		Phase:                     "Running",
		AwaitingPruneConfirmation: true,
		StartedAt:                 time.Date(2026, 8, 4, 11, 58, 30, 0, time.UTC),
		Revision:                  "a1b2c3d4e5f6789",
		InitiatedBy:               "alice",
		Message:                   "waiting for healthy state of apps/Deployment/web and 3 more resources before the next wave",
		Resources: []model.SyncResourceResult{
			{Kind: "Deployment", Namespace: "demo", Name: "web", Status: "Synced", Message: "deployment.apps/web configured"},
			{Kind: "CustomResourceDefinition", Name: "widgets.example.com", Status: "Running"},
			{Kind: "ConfigMap", Namespace: "demo", Name: "a-very-long-config-map-name-that-cannot-fit", Status: "PruneSkipped",
				Message: "ignored: requires confirmation"},
			{Kind: "Job", Namespace: "demo", Name: "migrate", Status: "SyncFailed", Message: "first line\n\nthird line"},
		},
	}
}

func v1DryRunDetails() *model.SyncStatusDetails {
	return &model.SyncStatusDetails{
		Operation:     "Sync",
		OperationNote: "dry run",
		Phase:         "Succeeded",
		StartedAt:     time.Date(2026, 8, 4, 10, 0, 0, 0, time.UTC),
		FinishedAt:    time.Date(2026, 8, 4, 10, 1, 5, 0, time.UTC),
		Revision:      "abc1234",
		InitiatedBy:   "bob",
	}
}

func v1AutomatedDetails() *model.SyncStatusDetails {
	return &model.SyncStatusDetails{
		Operation:  "Rollback",
		Phase:      "Failed",
		StartedAt:  time.Date(2026, 8, 3, 12, 0, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 8, 3, 12, 0, 40, 0, time.UTC),
		Automated:  true,
		Message:    "one or more objects failed to apply",
	}
}

func v1QuietDetails() *model.SyncStatusDetails {
	return &model.SyncStatusDetails{
		Phase:      "Error",
		StartedAt:  time.Date(2026, 8, 4, 12, 1, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 8, 4, 12, 1, 1, 0, time.UTC),
	}
}

func v1Events() []model.ResourceEvent {
	return []model.ResourceEvent{
		{Type: "Normal", Reason: "OperationStarted", Message: "alice initiated sync to a1b2c3d4", Count: 1,
			LastSeen: time.Date(2026, 8, 4, 11, 58, 30, 0, time.UTC)},
		{Type: "Warning", Reason: "BackOff", Message: "Back-off restarting failed container web", Count: 7,
			LastSeen: time.Date(2026, 8, 4, 12, 1, 0, 0, time.UTC)},
	}
}

func v1PodResource() model.EventsResource {
	return model.EventsResource{Kind: "Pod", Namespace: "demo", Name: "web-6f7d9b-x4k2m", UID: "pod-1"}
}

// v1Scenario is one pane state; edit changes the model before rendering.
type v1Scenario struct {
	name string
	edit func(m *Model)
}

func v1AppPane(ns string, details *model.SyncStatusDetails) *model.EventsState {
	return &model.EventsState{
		Target:  model.EventsTarget{AppName: "shop", AppNamespace: ns},
		Details: details,
		Items:   v1Events(),
	}
}

func v1SidePaneScenarios() []v1Scenario {
	scenarios := append(v1AppDetailScenarios(), v1AppStateScenarios()...)
	return append(scenarios, v1ResourceScenarios()...)
}

func v1AppDetailScenarios() []v1Scenario {
	return []v1Scenario{
		{"app running, first same-name app, updated status", func(m *Model) {
			m.state.Events = v1AppPane("team-a", v1RunningDetails())
			m.state.Events.LastRefreshed = time.Date(2026, 8, 4, 12, 1, 48, 0, time.UTC)
		}},
		{"app dry run by another user, second same-name app, notice", func(m *Model) {
			m.state.Events = v1AppPane("team-b", v1DryRunDetails())
			m.state.Events.Notice = "Events are not kept for this application after it is deleted from the cluster."
		}},
		{"app automated, empty namespace falls back, events loading", func(m *Model) {
			m.state.Events = v1AppPane("", v1AutomatedDetails())
			m.state.Events.Loading = true
		}},
		{"app with no initiator, unknown app, events error", func(m *Model) {
			m.state.Events = v1AppPane("team-a", v1QuietDetails())
			m.state.Events.Target.AppName = "missing"
			m.state.Events.Error = "rpc error: code = PermissionDenied desc = permission denied: applications, get, missing"
		}},
	}
}

func v1AppStateScenarios() []v1Scenario {
	return []v1Scenario{
		{"app details loading, no events", func(m *Model) {
			m.state.Events = v1AppPane("team-a", nil)
			m.state.Events.DetailsLoading = true
			m.state.Events.Items = nil
		}},
		{"app details error", func(m *Model) {
			m.state.Events = v1AppPane("team-a", nil)
			m.state.Events.DetailsError = "failed to load sync status: context deadline exceeded while waiting for the server"
		}},
		{"app never synced", func(m *Model) {
			m.state.Events = v1AppPane("team-b", nil)
		}},
	}
}

func v1ResourceScenarios() []v1Scenario {
	return []v1Scenario{
		{"resource with status and its sync result", func(m *Model) { m.state.Events = v1ResourcePaneWithResult() }},
		{"resource with partial status and no details", func(m *Model) {
			m.state.Events = &model.EventsState{
				Target:         model.EventsTarget{AppName: "shop", AppNamespace: "team-a", Resource: v1PodResource()},
				ResourceStatus: &model.ResourceStatusSummary{Health: "Progressing"},
			}
		}},
		{"resource with nothing known", func(m *Model) {
			m.state.Events = &model.EventsState{
				Target:  model.EventsTarget{AppName: "shop", AppNamespace: "team-a", Resource: v1PodResource()},
				Details: &model.SyncStatusDetails{Resources: []model.SyncResourceResult{{Kind: "Service", Namespace: "demo", Name: "web"}}},
				Items:   v1Events()[1:],
			}
		}},
	}
}

func v1ResourcePaneWithResult() *model.EventsState {
	return &model.EventsState{
		Target: model.EventsTarget{AppName: "shop", AppNamespace: "team-a", Resource: v1PodResource()},
		ResourceStatus: &model.ResourceStatusSummary{
			Health:        "Degraded",
			Sync:          "OutOfSync",
			HealthMessage: "containers with unready status: [web] and the readiness probe keeps failing",
			CreatedAt:     time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC),
		},
		Details: &model.SyncStatusDetails{Phase: "Failed", Resources: []model.SyncResourceResult{
			{Kind: "Pod", Namespace: "other", Name: "web-6f7d9b-x4k2m", Status: "Synced"},
			{Kind: "Pod", Namespace: "demo", Name: "web-6f7d9b-x4k2m", Status: "SyncFailed", Message: "pod spec invalid\n\nsee the admission webhook"},
			{Kind: "Pod", Namespace: "demo", Name: "web-6f7d9b-x4k2m", Status: "Synced", Message: "second match"},
		}},
		Items: v1Events(),
	}
}

// v1Screen is a terminal size plus the pane's refresh interval setting.
type v1Screen struct {
	cols, rows int
	interval   string
}

// v1RenderScenarios renders each scenario on one screen and prints the
// scroll offset the render left behind.
func v1RenderScenarios(t *testing.T, screen v1Screen, scenarios []v1Scenario) string {
	t.Helper()
	var b strings.Builder
	for _, sc := range scenarios {
		m := v1Model(screen.cols, screen.rows, screen.interval)
		sc.edit(m)
		in := m.state.Events.Offset
		out := m.renderSidePane(m.paneLayout(screen.rows - 8))
		fmt.Fprintf(&b, "=== %s (offset %d -> %d)\n%s\n", sc.name, in, m.state.Events.Offset, out)
	}
	return b.String()
}

func TestChar_V1_SidePane_Scenarios(t *testing.T) {
	withRealPalette(t)
	wide := v1RenderScenarios(t, v1Screen{100, 30, "10s"}, v1SidePaneScenarios())
	v1Golden(t, "char_v1_side_pane_100x30", wide)
	narrow := v1RenderScenarios(t, v1Screen{40, 24, "10s"}, v1SidePaneScenarios())
	compareWithGolden(t, "char_v1_side_pane_40x24", stripANSI(narrow))
	wrappedPolicyValues := v1RenderScenarios(t, v1Screen{16, 12, "10s"}, v1SidePaneScenarios())
	compareWithGolden(t, "char_v1_side_pane_16x12", stripANSI(wrappedPolicyValues))
}

func TestChar_V1_SidePane_RefreshStatus(t *testing.T) {
	withRealPalette(t)
	scenarios := []v1Scenario{
		{"never refreshed", func(m *Model) { m.state.Events = v1AppPane("team-a", v1QuietDetails()) }},
		{"refreshed 12s ago", func(m *Model) {
			m.state.Events = v1AppPane("team-a", v1QuietDetails())
			m.state.Events.LastRefreshed = time.Date(2026, 8, 4, 12, 1, 48, 0, time.UTC)
		}},
	}
	var b strings.Builder
	for _, interval := range []string{"", "30s", "0", "-5s"} {
		fmt.Fprintf(&b, "##### interval %q\n", interval)
		b.WriteString(v1RenderScenarios(t, v1Screen{100, 30, interval}, scenarios))
	}
	compareWithGolden(t, "char_v1_side_pane_refresh_status", stripANSI(b.String()))
}

func TestChar_V1_SidePane_ScrollOffset(t *testing.T) {
	withRealPalette(t)
	var scenarios []v1Scenario
	for _, offset := range []int{-5, 0, 3, 999} {
		scenarios = append(scenarios, v1Scenario{fmt.Sprintf("offset %d", offset), func(m *Model) {
			m.state.Events = v1AppPane("team-a", v1RunningDetails())
			m.state.Events.Offset = offset
		}})
	}
	compareWithGolden(t, "char_v1_side_pane_scroll_100x24", stripANSI(v1RenderScenarios(t, v1Screen{100, 24, "10s"}, scenarios)))

	m := v1Model(100, 24, "10s")
	m.state.Events = v1AppPane("team-a", v1RunningDetails())
	l := m.paneLayout(16)
	for _, tc := range []struct{ in, want int }{{-5, 0}, {3, 3}, {999, 17}} {
		m.state.Events.Offset = tc.in
		_ = m.renderSidePane(l)
		if got := m.state.Events.Offset; got != tc.want {
			t.Errorf("offset %d: got %d after render, want %d", tc.in, got, tc.want)
		}
	}
}

func TestChar_V1_SidePane_ClosedRendersNothing(t *testing.T) {
	m := v1Model(100, 30, "10s")
	if got := m.renderSidePane(m.paneLayout(20)); got != "" {
		t.Errorf("expected no output without an open pane, got %q", got)
	}
}

func TestChar_V1_PaneLayout(t *testing.T) {
	var b strings.Builder
	for _, cols := range []int{0, 1, 2, 16, 40, 80, 99, 100, 101, 120, 132, 133, 182, 183, 200, 300} {
		for _, budget := range []int{0, 1, 2, 3, 6, 8, 9, 10, 16, 18, 24, 40} {
			m := v1Model(cols, 24, "10s")
			l := m.paneLayout(budget)
			fmt.Fprintf(&b, "cols=%d budget=%d side=%t paneBox=%d paneBody=%d treeBox=%d paneRows=%d treeRows=%d contentRows=%d\n",
				cols, budget, l.side, l.paneBoxWidth, l.paneBodyWidth, l.treeBoxWidth, l.paneBodyRows, l.treeBodyRows, l.paneContentRows())
		}
	}
	compareWithGolden(t, "char_v1_pane_layout", b.String())
}

func TestChar_V1_SyncStatusBody(t *testing.T) {
	withRealPalette(t)
	cases := []struct {
		name     string
		details  *model.SyncStatusDetails
		selfUser string
	}{
		{"running, initiated by self", v1RunningDetails(), "alice"},
		{"running, self unknown", v1RunningDetails(), ""},
		{"dry run by another user", v1DryRunDetails(), "alice"},
		{"automated rollback", v1AutomatedDetails(), "alice"},
		{"no initiator", v1QuietDetails(), "alice"},
		{"no initiator, self unknown", v1QuietDetails(), ""},
	}
	var b strings.Builder
	for _, width := range []int{46, 36, 35, 28, 20, 14, 1} {
		for _, tc := range cases {
			lines := renderSyncStatusBody(tc.details, width, v1Now, tc.selfUser)
			fmt.Fprintf(&b, "=== %s, width %d (%d lines)\n%s\n", tc.name, width, len(lines), strings.Join(lines, "\n"))
		}
	}
	compareWithGolden(t, "char_v1_sync_status_body", stripANSI(b.String()))
}

func TestChar_V1_ResourceStatusBody(t *testing.T) {
	withRealPalette(t)
	var b strings.Builder
	for _, width := range []int{46, 28, 14, 1} {
		for _, tc := range v1ResourceStatusCases() {
			lines := renderResourceStatusBody(tc.status, tc.details, v1PodResource(), width, v1Now)
			fmt.Fprintf(&b, "=== %s, width %d (%d lines)\n%s\n", tc.name, width, len(lines), strings.Join(lines, "\n"))
		}
	}
	compareWithGolden(t, "char_v1_resource_status_body", stripANSI(b.String()))
}

// v1ResourceStatusCase is the input of one renderResourceStatusBody call.
type v1ResourceStatusCase struct {
	name    string
	status  *model.ResourceStatusSummary
	details *model.SyncStatusDetails
}

func v1ResourceStatusCases() []v1ResourceStatusCase {
	full := &model.ResourceStatusSummary{
		Health:        "Healthy",
		Sync:          "Synced",
		HealthMessage: "all replicas are available and the rollout has finished",
		CreatedAt:     time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC),
	}
	details := &model.SyncStatusDetails{Resources: []model.SyncResourceResult{
		{Kind: "Pod", Namespace: "demo", Name: "other", Status: "Synced"},
		{Kind: "Pod", Namespace: "demo", Name: "web-6f7d9b-x4k2m", Status: "Pending", Message: "waiting for\n\nthe hook to finish"},
		{Kind: "Pod", Namespace: "demo", Name: "web-6f7d9b-x4k2m", Status: "Failed", Message: "second match"},
	}}
	return []v1ResourceStatusCase{
		{"full status and result", full, details},
		{"health and sync only", &model.ResourceStatusSummary{Health: "Missing", Sync: "Unknown"}, nil},
		{"crashloop health, no sync", &model.ResourceStatusSummary{Health: "CrashLoop"}, nil},
		{"result only", nil, details},
		{"no result for the target", nil, &model.SyncStatusDetails{Resources: details.Resources[:1]}},
		{"nothing", nil, nil},
	}
}

func TestChar_V1_PaneFrame(t *testing.T) {
	withRealPalette(t)
	var b strings.Builder
	for _, tc := range v1FrameCases() {
		fmt.Fprintf(&b, "=== %s\n%s\n", tc.name, renderPaneFrame(tc.frame, tc.body))
	}
	compareWithGolden(t, "char_v1_pane_frame", stripANSI(b.String()))
}

// v1FrameCase is one frame and the body drawn inside it.
type v1FrameCase struct {
	name  string
	frame paneFrame
	body  []string
}

func v1FrameCases() []v1FrameCase {
	body := []string{"first", "", "a line that is much longer than the frame is wide", "last"}
	return []v1FrameCase{
		{"plain", paneFrame{Title: "Application shop", Width: 40, BodyRows: 6}, body},
		{"flush", paneFrame{Title: "Application shop", Width: 40, BodyRows: 6, Flush: true}, body},
		{"status", paneFrame{Title: "Pod web", Width: 40, BodyRows: 3, Status: "⟳ updated 12s ago"}, body},
		{"both markers", paneFrame{Title: "Pod web", Width: 40, BodyRows: 3, MoreAbove: true, MoreBelow: true}, body},
		{"status and markers", paneFrame{Title: "Pod web", Width: 46, BodyRows: 2, Status: "⟳ 10s", MoreAbove: true, MoreBelow: true}, body},
		{"long title clipped", paneFrame{Title: "Deployment a-very-long-deployment-name-ünïcode-that-overflows", Width: 40, BodyRows: 2, Status: "⟳ 10s"}, body},
		{"title squeezed out", paneFrame{Title: "Application shop", Width: 20, BodyRows: 1, Status: "⟳ updated 1m ago", MoreAbove: true}, body},
		{"zero rows", paneFrame{Title: "Pod web", Width: 30, BodyRows: 0, MoreBelow: true}, body},
		{"no body", paneFrame{Title: "Pod web", Width: 30, BodyRows: 2}, nil},
		{"tiny width", paneFrame{Title: "Pod web", Width: 3, BodyRows: 2, MoreBelow: true}, body},
		{"zero width", paneFrame{Title: "Pod web", Width: 0, BodyRows: 1}, body},
	}
}
