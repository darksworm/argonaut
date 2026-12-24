package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/selection"
)

// v6Size is one terminal size.
type v6Size struct{ cols, rows int }

// v6Sizes are the standard sizes of the slice.
var v6Sizes = []v6Size{{80, 24}, {100, 30}, {40, 24}}

// v6ModalSizes add a terminal under 20 columns for the sync modal, whose
// width is clamped to the terminal.
var v6ModalSizes = []v6Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}}

// v6TreeNow is the fixed clock of the tree view.
var v6TreeNow = time.Date(2026, 12, 17, 3, 4, 5, 0, time.UTC)

func v6Str(s string) *string { return &s }

// v6Apps is the fixture: 2 apps named web in different Argo CD namespaces,
// first and last, and 1 app without namespace, project or cluster.
func v6Apps() []model.App {
	return []model.App{
		{Name: "web", AppNamespace: v6Str("team-a"), Namespace: v6Str("web-a"), Project: v6Str("alpha"),
			ClusterLabel: v6Str("prod"), ApplicationSet: v6Str("web-set"), Sync: "Synced", Health: "Healthy"},
		{Name: "api", AppNamespace: v6Str("argocd"), Namespace: v6Str("api"), Project: v6Str("beta"),
			ClusterLabel: v6Str("staging"), Sync: "OutOfSync", Health: "Degraded"},
		{Name: "orphan", Sync: "Unknown", Health: "Missing"},
		{Name: "db", AppNamespace: v6Str("argocd"), Namespace: v6Str("data"), Project: v6Str("alpha"),
			ClusterLabel: v6Str("staging"), ApplicationSet: v6Str("db-set"), Sync: "Synced", Health: "Progressing"},
		{Name: "web", AppNamespace: v6Str("team-b"), Namespace: v6Str("web-b"), Project: v6Str("beta"),
			ClusterLabel: v6Str("prod"), ApplicationSet: v6Str("web-set"), Sync: "OutOfSync", Health: "Healthy"},
	}
}

// v6Model is a ready model at a size with a server and a context name.
func v6Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Mode = model.ModeNormal
	m.state.Modals = model.ModalState{}
	m.state.Diff = nil
	m.state.Server = &model.Server{BaseURL: "https://argocd.example.com"}
	m.state.APIVersion = "v2.10.3"
	m.currentContextName = "prod"
	return m
}

// v6TreeModel shows the resource tree of the first web app. The apps list
// is never on screen: the view is the tree.
func v6TreeModel(cols, rows int) *Model {
	m := v6Model(cols, rows)
	m.state.Apps = v6Apps()
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: v6Str("team-a"),
		DestNamespace: v6Str("web-a"), Project: v6Str("alpha")}
	healthy, progressing := "Healthy", "Progressing"
	tree := api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "d1", Kind: "Deployment", Name: "web", Namespace: v6Str("web-a"), Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "s1", Kind: "Service", Name: "web", Namespace: v6Str("web-a"), Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "c1", Kind: "ConfigMap", Name: "web-config", Namespace: v6Str("web-a"), Health: &api.ResourceHealth{Status: &progressing}},
	}}
	m.treeView.SetClock(func() time.Time { return v6TreeNow })
	m.treeView.SetAppMeta("web", "Healthy", "Synced")
	m.treeView.SetData(&tree)
	return m
}

// v6Arm is one row of the View dispatch table: a model setup and the
// renderer whose output View must return for it.
type v6Arm struct {
	name   string
	setup  func(m *Model)
	render func(m *Model) string
}

func v6Mode(mode model.Mode) func(m *Model) {
	return func(m *Model) { m.state.Mode = mode }
}

func v6NotReady(mode model.Mode) func(m *Model) {
	return func(m *Model) {
		m.ready = false
		m.state.Mode = mode
	}
}

// v6WithRollback opens the rollback pane in the given mode.
func v6WithRollback(mode model.Mode) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = mode
		m.now = func() time.Time { return v6TreeNow }
		m.state.Rollback = &model.RollbackState{
			AppName: "web", AppNamespace: v6Str("team-a"), CurrentRevision: "a1b2c3d4e5f6", Mode: "list",
			Rows: []model.RollbackRow{{ID: 2, Revision: "a1b2c3d4e5f6"}, {ID: 1, Revision: "0011223344ff"}},
		}
	}
}

func v6WithDiff(m *Model) {
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "Diff: web", Content: []string{"+ added", "- removed"}}
}

func v6WithError(m *Model) {
	m.state.Mode = model.ModeError
	m.state.CurrentError = &model.ApiError{Message: "boom", StatusCode: 500}
}

func v6WithAppDelete(m *Model) {
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = v6Str("web")
	m.state.Modals.DeleteAppNamespace = v6Str("team-a")
}

func v6WithConfirmSync(m *Model) {
	m.state.Mode = model.ModeConfirmSync
	m.state.Modals.ConfirmTarget = v6Str("web")
}

func v6Starting(m *Model) string { return statusStyle.Render("Starting…") }
func v6Empty(m *Model) string    { return "" }
func v6Main(m *Model) string     { return m.renderMainLayout() }

// v6Arms covers every arm of the View switch, the not-ready guard, and the
// modes that fall through to the main layout.
func v6Arms() []v6Arm {
	arms := []v6Arm{
		{"not_ready_loading", v6NotReady(model.ModeLoading), v6Starting},
		{"not_ready_auth", v6NotReady(model.ModeAuthRequired), v6Starting},
		{"not_ready_normal", v6NotReady(model.ModeNormal), v6Main},
		{"loading", v6Mode(model.ModeLoading), v6Main},
		{"auth_required", v6Mode(model.ModeAuthRequired), func(m *Model) string { return m.renderAuthRequiredView() }},
		{"help", v6Mode(model.ModeHelp), func(m *Model) string { return m.renderHelpModal() }},
		{"rollback", v6WithRollback(model.ModeRollback), func(m *Model) string { return m.renderRollbackLayout() }},
		{"command", v6Mode(model.ModeCommand), v6Main},
		{"command_over_rollback", v6WithRollback(model.ModeCommand), func(m *Model) string { return m.renderRollbackLayout() }},
		{"confirm_app_delete", v6WithAppDelete, v6Main},
		{"external", v6Mode(model.ModeExternal), v6Empty},
		{"diff", v6WithDiff, func(m *Model) string { return m.renderDiffView() }},
		{"rulerline", v6Mode(model.ModeRulerLine), func(m *Model) string { return m.renderOfficeSupplyManager() }},
		{"error", v6WithError, func(m *Model) string { return m.renderErrorView() }},
		{"connection_error", v6Mode(model.ModeConnectionError), func(m *Model) string { return m.renderConnectionErrorView() }},
		{"core_detected", v6Mode(model.ModeCoreDetected), func(m *Model) string { return m.renderCoreDetectedView() }},
		{"confirm_sync", v6WithConfirmSync, v6Main},
	}
	return append(arms, v6DefaultArms()...)
}

// v6DefaultArms are the modes without an arm of their own: View draws the
// main layout for them.
func v6DefaultArms() []v6Arm {
	var arms []v6Arm
	for _, mode := range []model.Mode{
		model.ModeNormal, model.ModeSearch, model.ModeTheme, model.ModeConfirmResourceDelete,
		model.ModeUpgrade, model.ModeUpgradeError, model.ModeUpgradeSuccess, model.ModeNoDiff,
		model.ModeK9sContextSelect, model.ModeK9sError, model.ModeConfirmResourceSync,
		model.ModeDefaultViewWarning, model.ModeResourceAction, model.ModeConfirmTerminate,
		model.ModeConfirmSyncPolicy, model.ModeConfirmPrune, model.Mode("no-such-mode"),
	} {
		arms = append(arms, v6Arm{"default_" + string(mode), v6Mode(mode), v6Main})
	}
	return arms
}

// TestChar_V6_View_Dispatch checks that View returns exactly what the
// renderer of each mode returns on an identical model. It compares with the
// renderer instead of a golden, so it pins no help modal, startup warning or
// command-bar output.
func TestChar_V6_View_Dispatch(t *testing.T) {
	v5PinTheme(t)
	seen := map[string]bool{}
	for _, arm := range v6Arms() {
		for _, size := range []v6Size{{80, 24}, {120, 40}} {
			t.Run(fmt.Sprintf("%s_%dx%d", arm.name, size.cols, size.rows), func(t *testing.T) {
				m, twin := v6TreeModel(size.cols, size.rows), v6TreeModel(size.cols, size.rows)
				arm.setup(m)
				arm.setup(twin)
				got := m.View().Content
				want := arm.render(twin)
				if got != want {
					t.Fatalf("View content differs from the renderer\n--- view ---\n%s\n--- renderer ---\n%s", stripANSI(got), stripANSI(want))
				}
				seen[stripANSI(got)] = true
			})
		}
	}
	if len(seen) < 14 {
		t.Fatalf("only %d distinct screens: a swapped arm could pass unseen", len(seen))
	}
}

// TestChar_V6_View_Frame pins what View does around the content: the render
// counter, the stored plain text, the selection highlight and the view flags.
func TestChar_V6_View_Frame(t *testing.T) {
	v5PinTheme(t)
	m, twin := v6TreeModel(80, 24), v6TreeModel(80, 24)
	sel := &selection.Selection{Start: selection.Position{Row: 1, Col: 2}, End: selection.Position{Row: 3, Col: 9}, HasContent: true}
	m.selection = sel
	m.renderCount = 41

	got := m.View()
	base := twin.renderMainLayout()
	twin.selection = sel
	highlighted := twin.applySelectionHighlight(base)

	if highlighted == base {
		t.Fatal("fixture: the selection does not change the content")
	}
	want := tea.NewView(highlighted)
	want.AltScreen = true
	want.MouseMode = tea.MouseModeAllMotion
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("view = %#v\nwant %#v", got, want)
	}
	if m.renderCount != 42 {
		t.Fatalf("renderCount = %d, want 42", m.renderCount)
	}
	if !reflect.DeepEqual(m.lastRenderedLines, strings.Split(stripANSI(base), "\n")) {
		t.Fatalf("lastRenderedLines do not hold the plain text of the content")
	}
}

// TestChar_V6_View_EmptySelection: an empty selection leaves the content as
// the renderer made it.
func TestChar_V6_View_EmptySelection(t *testing.T) {
	v5PinTheme(t)
	m, twin := v6TreeModel(80, 24), v6TreeModel(80, 24)
	m.selection = &selection.Selection{}
	if got, want := m.View().Content, twin.renderMainLayout(); got != want {
		t.Fatal("an empty selection changed the content")
	}
}

// TestChar_V6_View_Frames: full-frame goldens of View, one per mode that
// shows the tree view or a mode-only screen.
func TestChar_V6_View_Frames(t *testing.T) {
	v5PinTheme(t)
	cases := []v6Arm{
		{"starting", v6NotReady(model.ModeLoading), nil},
		{"normal", v6Mode(model.ModeNormal), nil},
		{"loading", v6Mode(model.ModeLoading), nil},
		{"command", v6Mode(model.ModeCommand), nil},
		{"confirm_app_delete", v6WithAppDelete, nil},
		{"confirm_sync", v6WithConfirmSync, nil},
		{"rulerline", v6Mode(model.ModeRulerLine), nil},
		{"external", v6Mode(model.ModeExternal), nil},
	}
	for _, c := range cases {
		var b strings.Builder
		for _, size := range v6Sizes {
			m := v6TreeModel(size.cols, size.rows)
			c.setup(m)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
			v5Text(&b, m.View().Content)
		}
		compareWithGolden(t, "char_v6_view_"+c.name, b.String())
	}
}

// v6Screen is one call of renderFullScreenViewWithOptions.
type v6Screen struct {
	name                    string
	header, content, status string
	opts                    FullScreenViewOptions
}

func v6Screens() []v6Screen {
	bordered := FullScreenViewOptions{ContentBordered: true, BorderColor: outOfSyncColor}
	return []v6Screen{
		{"all_bordered", "HEADER\nsecond", "body line\nbody 2", "status", bordered},
		{"no_header", "", "body", "status", bordered},
		{"no_status", "HEADER", "body", "", bordered},
		{"no_border_color", "HEADER", "body", "status", FullScreenViewOptions{ContentBordered: true}},
		{"plain", "HEADER", "body line\nbody 2", "status", FullScreenViewOptions{BorderColor: outOfSyncColor}},
		{"plain_content_only", "", "body", "", FullScreenViewOptions{}},
		{"all_empty_bordered", "", "", "", bordered},
		{"tall_header", "h1\nh2\nh3\nh4\nh5\nh6\nh7\nh8", "body", "s1\ns2", bordered},
		{"wide_content", "HEADER", strings.Repeat("x", 120), "status", bordered},
	}
}

func TestChar_V6_FullScreen_Frames(t *testing.T) {
	v5PinTheme(t)
	sizes := []v6Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}, {1, 6}, {30, 4}}
	for _, s := range v6Screens() {
		var b strings.Builder
		for _, size := range sizes {
			m := v6Model(size.cols, size.rows)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", s.name, size.cols, size.rows)
			v5Text(&b, m.renderFullScreenViewWithOptions(s.header, s.content, s.status, s.opts))
		}
		compareWithGolden(t, "char_v6_fullscreen_"+s.name, b.String())
	}
}

// TestChar_V6_FullScreen_LeavesModelAlone: the layout reads the terminal
// size and writes nothing.
func TestChar_V6_FullScreen_LeavesModelAlone(t *testing.T) {
	v5PinTheme(t)
	m := v6Model(80, 24)
	before := fmt.Sprintf("%+v", m.state)
	first := m.renderFullScreenViewWithOptions("H", "c", "s", FullScreenViewOptions{ContentBordered: true})
	second := m.renderFullScreenViewWithOptions("H", "c", "s", FullScreenViewOptions{ContentBordered: true})
	if first != second || fmt.Sprintf("%+v", m.state) != before {
		t.Fatal("renderFullScreenViewWithOptions is not a pure render")
	}
}

// v6SyncCase is one sync-modal setup.
type v6SyncCase struct {
	name  string
	setup func(m *Model)
}

func v6SyncTarget(target string) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = model.ModeConfirmSync
		m.state.Modals.ConfirmTarget = v6Str(target)
	}
}

func v6SyncMulti(n int) func(m *Model) {
	return func(m *Model) {
		v6SyncTarget("__MULTI__")(m)
		m.state.Selections.SelectedApps = map[string]bool{}
		for i := 0; i < n; i++ {
			m.state.Selections.SelectedApps[fmt.Sprintf("app-%d", i)] = true
		}
	}
}

// v6Toggles are the 4 sync-modal toggles.
type v6Toggles struct{ prune, force, dryRun, watch bool }

// v6SyncOpts opens the modal for web with the toggles set.
func v6SyncOpts(t v6Toggles) func(m *Model) {
	return func(m *Model) {
		v6SyncTarget("web")(m)
		m.state.Modals.ConfirmSyncPrune = t.prune
		m.state.Modals.ConfirmSyncForce = t.force
		m.state.Modals.ConfirmSyncDryRun = t.dryRun
		m.state.Modals.ConfirmSyncWatch = t.watch
	}
}

func v6SyncSelected(n int) func(m *Model) {
	return func(m *Model) {
		v6SyncTarget("web")(m)
		m.state.Modals.ConfirmSyncSelected = n
	}
}

func v6SyncCases() []v6SyncCase {
	return []v6SyncCase{
		{"single", v6SyncTarget("web")},
		{"long_name", v6SyncTarget("a-very-long-application-name-that-will-not-fit")},
		{"selected_cancel", v6SyncSelected(1)},
		{"selected_none", v6SyncSelected(2)},
		{"multi_3", v6SyncMulti(3)},
		{"multi_none", v6SyncMulti(0)},
		{"options_all_on", v6SyncOpts(v6Toggles{prune: true, force: true, watch: true})},
		{"prune_only", v6SyncOpts(v6Toggles{prune: true})},
		{"force_only", v6SyncOpts(v6Toggles{force: true})},
		{"dry_run_with_force", v6SyncOpts(v6Toggles{force: true, dryRun: true})},
		{"dry_run_only", v6SyncOpts(v6Toggles{dryRun: true})},
		{"watch_only", v6SyncOpts(v6Toggles{watch: true})},
	}
}

func TestChar_V6_ConfirmSync_Frames(t *testing.T) {
	v5PinTheme(t)
	for _, c := range v6SyncCases() {
		var b strings.Builder
		for _, size := range v6ModalSizes {
			m := v6Model(size.cols, size.rows)
			c.setup(m)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
			v5Text(&b, m.renderConfirmSyncModal())
		}
		compareWithGolden(t, "char_v6_confirm_sync_"+c.name, b.String())
	}
}

// TestChar_V6_ConfirmSync_Widths pins the modal width at every clamp: the
// floor of 36, half the terminal, and the terminal minus 6.
func TestChar_V6_ConfirmSync_Widths(t *testing.T) {
	v5PinTheme(t)
	var got []string
	for _, cols := range []int{10, 16, 40, 41, 42, 60, 72, 73, 74, 75, 100, 160} {
		m := v6Model(cols, 24)
		v6SyncTarget("web")(m)
		out := m.renderConfirmSyncModal()
		got = append(got, fmt.Sprintf("%d:%dx%d", cols, lipgloss.Width(out), lipgloss.Height(out)))
	}
	want := v6WantWidths
	if strings.Join(got, " ") != want {
		t.Fatalf("widths\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestChar_V6_ConfirmSync_NoTarget(t *testing.T) {
	m := v6Model(80, 24)
	m.state.Mode = model.ModeConfirmSync
	m.state.Modals.ConfirmSyncForcePending = true
	if out := m.renderConfirmSyncModal(); out != "" {
		t.Fatalf("no target: got %q, want empty", out)
	}
}

// TestChar_V6_ConfirmSync_ForcePending: with a force confirm pending, the
// modal is the force-sync confirm, for one app and for a selection.
func TestChar_V6_ConfirmSync_ForcePending(t *testing.T) {
	v5PinTheme(t)
	for _, c := range []struct {
		name    string
		setup   func(m *Model)
		target  string
		isMulti bool
	}{
		{"single", v6SyncOpts(v6Toggles{force: true}), "web", false},
		{"multi", v6SyncMulti(2), "__MULTI__", true},
	} {
		m, twin := v6Model(80, 24), v6Model(80, 24)
		c.setup(m)
		c.setup(twin)
		m.state.Modals.ConfirmSyncForcePending = true
		twin.state.Modals.ConfirmSyncForcePending = true
		got := m.renderConfirmSyncModal()
		if want := twin.renderForceSyncConfirm(c.target, c.isMulti); got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", c.name, stripANSI(got), stripANSI(want))
		}
	}
}

// TestChar_V6_DistinctPalette renders the sync modal and a bordered
// full-screen layout under a palette where every slot has its own colour, so
// a swap between 2 slots that share a colour in the default palette shows.
func TestChar_V6_DistinctPalette(t *testing.T) {
	v5PinTheme(t)
	applyTheme(v5DistinctPalette())
	var b strings.Builder
	for _, c := range []v6SyncCase{
		{"single", v6SyncTarget("web")},
		{"selected_cancel", v6SyncSelected(1)},
		{"options_all_on", v6SyncOpts(v6Toggles{prune: true, force: true, watch: true})},
		{"dry_run_with_force", v6SyncOpts(v6Toggles{force: true, dryRun: true})},
	} {
		m := v6Model(80, 24)
		c.setup(m)
		fmt.Fprintf(&b, "=== sync %s\n", c.name)
		v5Text(&b, m.renderConfirmSyncModal())
	}
	m := v6Model(40, 12)
	fmt.Fprintf(&b, "=== fullscreen bordered\n")
	v5Text(&b, m.renderFullScreenViewWithOptions("H", "body", "s", FullScreenViewOptions{ContentBordered: true, BorderColor: outOfSyncColor}))
	compareWithGolden(t, "char_v6_distinct_palette", b.String())
}

// v6Item prints one visible item. An app prints as name@appNamespace
// (ADR-0004 identity) with its destination namespace.
func v6Item(it interface{}) string {
	switch v := it.(type) {
	case model.App:
		appNs, ns := "-", "-"
		if v.AppNamespace != nil {
			appNs = *v.AppNamespace
		}
		if v.Namespace != nil {
			ns = *v.Namespace
		}
		return fmt.Sprintf("app:%s@%s/%s", v.Name, appNs, ns)
	case string:
		return "str:" + v
	default:
		return fmt.Sprintf("%T:%v", it, it)
	}
}

// v6Items prints a result, telling nil from an empty slice.
func v6Items(items []interface{}) string {
	if items == nil {
		return "nil"
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = v6Item(it)
	}
	return "[" + strings.Join(out, " ") + "]"
}

// v6VisibleCase is one row of the getVisibleItems table.
type v6VisibleCase struct {
	name  string
	setup func(m *Model)
	want  string
}

func v6View(view model.View, filter string) func(m *Model) {
	return func(m *Model) {
		m.state.Navigation.View = view
		m.state.UI.ActiveFilter = filter
	}
}

func v6Then(fns ...func(m *Model)) func(m *Model) {
	return func(m *Model) {
		for _, fn := range fns {
			fn(m)
		}
	}
}

func v6Sort(field model.SortField, dir model.SortDirection) func(m *Model) {
	return func(m *Model) { m.state.UI.Sort = model.SortConfig{Field: field, Direction: dir} }
}

func v6Scope(kind string, values ...string) func(m *Model) {
	return func(m *Model) {
		set := map[string]bool{}
		for _, v := range values {
			set[v] = true
		}
		switch kind {
		case "cluster":
			m.state.Selections.ScopeClusters = set
		case "namespace":
			m.state.Selections.ScopeNamespaces = set
		case "project":
			m.state.Selections.ScopeProjects = set
		case "appset":
			m.state.Selections.ScopeApplicationSets = set
		}
	}
}

func v6Search(query string) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = model.ModeSearch
		m.state.UI.SearchQuery = query
	}
}

func v6NoApps(m *Model) { m.state.Apps = nil }

// v6WithLedger adds an app whose name, namespace and project have capitals,
// so the filter must lower-case each field it compares.
func v6WithLedger(m *Model) {
	m.state.Apps = append(m.state.Apps, model.App{Name: "Ledger", AppNamespace: v6Str("argocd"),
		Namespace: v6Str("Pay-NS"), Project: v6Str("Finance"), Sync: "Synced", Health: "Healthy"})
}

// v6StaleIndex sets an index built from the api app only.
func v6StaleIndex(m *Model) { m.state.Index = model.BuildAppIndex(v6Apps()[1:2]) }

func v6VisibleModel() *Model {
	m := v6Model(100, 30)
	m.state.Apps = v6Apps()
	m.state.Index = nil
	m.state.ContextNames = []string{"prod-ctx", "Staging", "dev"}
	m.state.UI.Sort = model.DefaultSortConfig()
	m.state.Selections = *model.NewSelectionState()
	return m
}

func TestChar_V6_GetVisibleItems(t *testing.T) {
	for _, c := range v6VisibleCases() {
		t.Run(c.name, func(t *testing.T) {
			m := v6VisibleModel()
			c.setup(m)
			appsBefore := fmt.Sprintf("%v", v6AppIdentities(m.state.Apps))
			got := v6Items(m.getVisibleItems())
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			if after := fmt.Sprintf("%v", v6AppIdentities(m.state.Apps)); after != appsBefore {
				t.Errorf("getVisibleItems reordered m.state.Apps: %s -> %s", appsBefore, after)
			}
		})
	}
}

func v6AppIdentities(apps []model.App) []string {
	out := make([]string, len(apps))
	for i, a := range apps {
		out[i] = v6Item(a)
	}
	return out
}

// TestChar_V6_GetVisibleItems_Index: a missing index is built from the apps
// and stored; a present one is used as it is; no apps leave it nil.
func TestChar_V6_GetVisibleItems_Index(t *testing.T) {
	m := v6VisibleModel()
	m.state.Navigation.View = model.ViewClusters
	m.getVisibleItems()
	if m.state.Index == nil {
		t.Fatal("index not stored")
	}
	if want := model.BuildAppIndex(v6Apps()); !reflect.DeepEqual(m.state.Index, want) {
		t.Fatalf("stored index = %+v, want %+v", m.state.Index, want)
	}

	stale := model.BuildAppIndex(v6Apps()[:1])
	m.state.Index = stale
	if got := v6Items(m.getVisibleItems()); got != "[str:prod]" {
		t.Fatalf("present index: got %s", got)
	}
	if m.state.Index != stale {
		t.Fatal("present index replaced")
	}

	empty := v6VisibleModel()
	empty.state.Apps = nil
	empty.state.Navigation.View = model.ViewClusters
	empty.getVisibleItems()
	if empty.state.Index != nil {
		t.Fatal("index built with no apps")
	}
}

// TestChar_V6_GetVisibleItems_ReturnsFreshSlice: the apps view returns a
// sorted copy, so a caller that changes it does not change m.state.Apps.
func TestChar_V6_GetVisibleItems_ReturnsFreshSlice(t *testing.T) {
	m := v6VisibleModel()
	m.state.Navigation.View = model.ViewApps
	items := m.getVisibleItems()
	items[0] = "changed"
	if m.state.Apps[0].Name != "web" || v6Items(m.getVisibleItems()) == v6Items(items) {
		t.Fatal("the visible items share storage with the model")
	}
}

// v6VisibleCases is the getVisibleItems table.
func v6VisibleCases() []v6VisibleCase {
	cases := append(v6VisibleAppCases(), v6VisibleFilterCases()...)
	return append(cases, v6VisibleOtherViewCases()...)
}

// v6VisibleAppCases are the apps view without a filter: sort, scopes and the index.
func v6VisibleAppCases() []v6VisibleCase {
	return []v6VisibleCase{
		{"apps_default_sort", v6View(model.ViewApps, ""), "[app:api@argocd/api app:db@argocd/data app:orphan@-/- app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_name_desc", v6Then(v6View(model.ViewApps, ""), v6Sort(model.SortFieldName, model.SortDesc)), "[app:web@team-a/web-a app:web@team-b/web-b app:orphan@-/- app:db@argocd/data app:api@argocd/api]"},
		{"apps_sync_asc", v6Then(v6View(model.ViewApps, ""), v6Sort(model.SortFieldSync, model.SortAsc)), "[app:api@argocd/api app:web@team-b/web-b app:orphan@-/- app:db@argocd/data app:web@team-a/web-a]"},
		{"apps_health_desc", v6Then(v6View(model.ViewApps, ""), v6Sort(model.SortFieldHealth, model.SortDesc)), "[app:web@team-a/web-a app:web@team-b/web-b app:db@argocd/data app:orphan@-/- app:api@argocd/api]"},
		{"apps_scope_cluster", v6Then(v6View(model.ViewApps, ""), v6Scope("cluster", "prod")), "[app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_scope_namespace", v6Then(v6View(model.ViewApps, ""), v6Scope("namespace", "data")), "[app:db@argocd/data]"},
		{"apps_scope_project", v6Then(v6View(model.ViewApps, ""), v6Scope("project", "beta")), "[app:api@argocd/api app:web@team-b/web-b]"},
		{"apps_scope_appset", v6Then(v6View(model.ViewApps, ""), v6Scope("appset", "web-set")), "[app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_scope_cluster_and_project", v6Then(v6View(model.ViewApps, ""), v6Scope("cluster", "prod"), v6Scope("project", "alpha")), "[app:web@team-a/web-a]"},
		{"apps_no_apps", v6Then(v6View(model.ViewApps, ""), v6NoApps), "nil"},
		{"apps_no_apps_filter", v6Then(v6View(model.ViewApps, "web"), v6NoApps), "[]"},
		{"apps_stale_index", v6Then(v6View(model.ViewApps, ""), v6StaleIndex), "[app:api@argocd/api app:db@argocd/data app:orphan@-/- app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_stale_index_positions_point_into_current_apps", v6Then(v6View(model.ViewApps, ""), v6StaleIndex, v6Scope("cluster", "staging")), "[app:web@team-a/web-a]"},
	}
}

// v6VisibleFilterCases are the apps view with a filter or a search.
func v6VisibleFilterCases() []v6VisibleCase {
	return []v6VisibleCase{
		{"apps_filter_name_any_case", v6View(model.ViewApps, "WEB"), "[app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_filter_sync_only", v6View(model.ViewApps, "outofsync"), "[app:api@argocd/api app:web@team-b/web-b]"},
		{"apps_filter_health_only", v6View(model.ViewApps, "degraded"), "[app:api@argocd/api]"},
		{"apps_filter_dest_namespace_only", v6View(model.ViewApps, "dat"), "[app:db@argocd/data]"},
		{"apps_filter_project_only", v6View(model.ViewApps, "alph"), "[app:db@argocd/data app:web@team-a/web-a]"},
		{"apps_filter_cluster_not_matched", v6View(model.ViewApps, "staging"), "[]"},
		{"apps_filter_appset_not_matched", v6View(model.ViewApps, "-set"), "[]"},
		{"apps_filter_app_namespace_not_matched", v6View(model.ViewApps, "team-b"), "[]"},
		{"apps_filter_missing_fields", v6View(model.ViewApps, "missing"), "[app:orphan@-/-]"},
		{"apps_filter_no_match", v6View(model.ViewApps, "zzz"), "[]"},
		{"apps_filter_upper_name", v6Then(v6View(model.ViewApps, "ledger"), v6WithLedger), "[app:Ledger@argocd/Pay-NS]"},
		{"apps_filter_upper_dest_namespace", v6Then(v6View(model.ViewApps, "pay-ns"), v6WithLedger), "[app:Ledger@argocd/Pay-NS]"},
		{"apps_filter_upper_project", v6Then(v6View(model.ViewApps, "finance"), v6WithLedger), "[app:Ledger@argocd/Pay-NS]"},
		{"apps_filter_after_scope", v6Then(v6View(model.ViewApps, "web"), v6Scope("cluster", "prod"), v6Sort(model.SortFieldSync, model.SortDesc)), "[app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_search_overrides_filter", v6Then(v6View(model.ViewApps, "web"), v6Search("API")), "[app:api@argocd/api]"},
		{"apps_search_empty_ignores_filter", v6Then(v6View(model.ViewApps, "web"), v6Search("")), "[app:api@argocd/api app:db@argocd/data app:orphan@-/- app:web@team-a/web-a app:web@team-b/web-b]"},
		{"apps_filter_ignores_search_query", v6Then(v6View(model.ViewApps, "db"), func(m *Model) { m.state.UI.SearchQuery = "api" }), "[app:db@argocd/data]"},
	}
}

// v6VisibleOtherViewCases are the views that list strings, and the tree view.
func v6VisibleOtherViewCases() []v6VisibleCase {
	return append(v6VisibleScopeViewCases(), v6VisibleListViewCases()...)
}

// v6VisibleScopeViewCases are the clusters and namespaces views.
func v6VisibleScopeViewCases() []v6VisibleCase {
	return []v6VisibleCase{
		{"clusters", v6View(model.ViewClusters, ""), "[str:prod str:staging]"},
		{"clusters_filter", v6View(model.ViewClusters, "PROD"), "[str:prod]"},
		{"clusters_ignore_scope", v6Then(v6View(model.ViewClusters, ""), v6Scope("cluster", "prod")), "[str:prod str:staging]"},
		{"clusters_no_apps", v6Then(v6View(model.ViewClusters, ""), v6NoApps), "nil"},
		{"clusters_stale_index", v6Then(v6View(model.ViewClusters, ""), v6StaleIndex), "[str:staging]"},
		{"namespaces", v6View(model.ViewNamespaces, ""), "[str:api str:data str:web-a str:web-b]"},
		{"namespaces_scope_cluster", v6Then(v6View(model.ViewNamespaces, ""), v6Scope("cluster", "staging")), "[str:api str:data]"},
		{"namespaces_ignore_project_scope", v6Then(v6View(model.ViewNamespaces, ""), v6Scope("project", "beta")), "[str:api str:data str:web-a str:web-b]"},
		{"namespaces_filter", v6View(model.ViewNamespaces, "WEB"), "[str:web-a str:web-b]"},
		{"namespaces_no_apps", v6Then(v6View(model.ViewNamespaces, ""), v6NoApps), "nil"},
	}
}

// v6VisibleListViewCases are the projects, application sets, contexts and tree views.
func v6VisibleListViewCases() []v6VisibleCase {
	return []v6VisibleCase{
		{"projects", v6View(model.ViewProjects, ""), "[str:alpha str:beta]"},
		{"projects_scope_cluster", v6Then(v6View(model.ViewProjects, ""), v6Scope("cluster", "prod")), "[str:alpha str:beta]"},
		{"projects_scope_cluster_drops_ledger", v6Then(v6View(model.ViewProjects, ""), v6WithLedger, v6Scope("cluster", "prod")), "[str:alpha str:beta]"},
		{"projects_with_ledger", v6Then(v6View(model.ViewProjects, ""), v6WithLedger), "[str:Finance str:alpha str:beta]"},
		{"projects_scope_namespace", v6Then(v6View(model.ViewProjects, ""), v6Scope("namespace", "data")), "[str:alpha]"},
		{"projects_scope_cluster_and_namespace", v6Then(v6View(model.ViewProjects, ""), v6Scope("cluster", "prod"), v6Scope("namespace", "web-b")), "[str:beta]"},
		{"projects_filter", v6View(model.ViewProjects, "ET"), "[str:beta]"},
		{"projects_no_apps", v6Then(v6View(model.ViewProjects, ""), v6NoApps), "nil"},
		{"appsets", v6View(model.ViewApplicationSets, ""), "[str:db-set str:web-set]"},
		{"appsets_ignore_scope", v6Then(v6View(model.ViewApplicationSets, ""), v6Scope("cluster", "staging")), "[str:db-set str:web-set]"},
		{"appsets_filter", v6View(model.ViewApplicationSets, "DB"), "[str:db-set]"},
		{"appsets_no_apps", v6Then(v6View(model.ViewApplicationSets, ""), v6NoApps), "nil"},
		{"contexts", v6View(model.ViewContexts, ""), "[str:prod-ctx str:Staging str:dev]"},
		{"contexts_filter_any_case", v6View(model.ViewContexts, "stag"), "[str:Staging]"},
		{"contexts_search", v6Then(v6View(model.ViewContexts, ""), v6Search("D")), "[str:prod-ctx str:dev]"},
		{"contexts_no_apps", v6Then(v6View(model.ViewContexts, ""), v6NoApps), "[str:prod-ctx str:Staging str:dev]"},
		{"contexts_none", v6Then(v6View(model.ViewContexts, ""), func(m *Model) { m.state.ContextNames = nil }), "nil"},
		{"tree", v6View(model.ViewTree, ""), "nil"},
		{"tree_filter", v6View(model.ViewTree, "web"), "[]"},
	}
}

const v6WantWidths = "10:30x14 16:14x32 40:36x14 41:37x14 42:38x14 60:38x14 72:38x14 73:38x14 74:39x14 75:39x14 100:52x14 160:82x14"
