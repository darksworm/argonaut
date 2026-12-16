package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// v9Case is one model setup.
type v9Case struct {
	name  string
	setup func(m *Model)
}

type v9Size struct{ cols, rows int }

// v9Renderer builds a model at a size and renders one part of the screen.
type v9Renderer struct {
	base   func(cols, rows int) *Model
	render func(m *Model) string
}

var (
	v9StatusLineRenderer = v9Renderer{buildTestModelWithApps, func(m *Model) string { return m.renderStatusLine() }}
	v9BannerRenderer     = v9Renderer{v9BannerModel, func(m *Model) string { return m.renderBanner() }}
)

// v9Sizes are the standard sizes of the slice, plus one tiny terminal.
var v9Sizes = []v9Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}}

// v9PinTheme renders with the real default palette whatever ran before:
// other tests call applyTheme, and the package starts with basic colors.
func v9PinTheme(t *testing.T) {
	t.Helper()
	withRealPalette(t)
	t.Cleanup(v9SaveGlobals())
	applyTheme(theme.Default())
	appVersion = "dev"
}

// v9SaveGlobals saves every global that applyTheme writes, and appVersion,
// and returns the function that puts them back.
func v9SaveGlobals() func() {
	colors, styles := v9ThemeColors(), v9ThemeStyles()
	savedColors := make([]color.Color, len(colors))
	for i, c := range colors {
		savedColors[i] = *c
	}
	savedStyles := make([]lipgloss.Style, len(styles))
	for i, s := range styles {
		savedStyles[i] = *s
	}
	version := appVersion
	return func() {
		for i, c := range colors {
			*c = savedColors[i]
		}
		for i, s := range styles {
			*s = savedStyles[i]
		}
		appVersion = version
	}
}

func v9ThemeColors() []*color.Color {
	return []*color.Color{
		&magentaBright, &yellowBright, &dimColor, &syncedColor, &outOfSyncColor,
		&progressColor, &unknownColor, &cyanBright, &whiteBright, &redColor,
		&helpTitleColor, &helpSectionColor, &helpHighlightColor, &helpTextColor,
		&helpDimColor, &helpUrlColor, &mutedBG, &textOnSelected, &textOnCursorSelected,
		&keycapBG, &neutralBG, &inactiveBG, &tableBorderColor, &tableSelectedFG,
		&tableSelectedBG, &textOnAccent, &textOnInfo, &textOnDanger,
	}
}

func v9ThemeStyles() []*lipgloss.Style {
	return []*lipgloss.Style{
		&contentBorderStyle, &headerStyle, &selectedStyle, &statusStyle,
		&cursorOnSelectedStyle, &refreshFlashStyle,
	}
}

// v9Frame renders one case at one size: the stripped text with each line
// between bars (trailing spaces stay visible), then the raw text quoted.
func v9Frame(r v9Renderer, c v9Case, size v9Size) string {
	m := r.base(size.cols, size.rows)
	c.setup(m)
	raw := r.render(m)
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(&b, "|%s|\n", line)
	}
	fmt.Fprintf(&b, "raw: %q\n", raw)
	return b.String()
}

// v9Sweep renders each case at every width from lo to hi, stripped only:
// it pins where each width threshold sits.
func v9Sweep(r v9Renderer, cases []v9Case, rows int) string {
	var b strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&b, "=== %s (rows %d)\n", c.name, rows)
		for cols := 4; cols <= 120; cols++ {
			m := r.base(cols, rows)
			c.setup(m)
			lines := strings.Split(stripANSI(r.render(m)), "\n")
			fmt.Fprintf(&b, "%3d |%s|\n", cols, strings.Join(lines, "|\n    |"))
		}
	}
	return b.String()
}

// v9FarFuture makes a stored "shown at" timestamp read as "just now".
func v9FarFuture() *time.Time {
	ts := time.Date(2999, 1, 1, 0, 0, 0, 0, time.UTC)
	return &ts
}

// v9LongAgo makes a stored "shown at" timestamp read as "long ago".
func v9LongAgo() *time.Time {
	ts := time.Time{}
	return &ts
}

// v9TreeModel shows "test-app" in the tree view with one Pod row, so the
// tree has 2 visible rows.
func v9TreeModel(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "test-app"}
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("test-app", "Healthy", "Synced")
	ns := "demo"
	m.treeView.UpsertAppTree("test-app", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "pod-uid", Version: "v1", Kind: "Pod", Name: "web-1", Namespace: &ns},
	}})
}

// v9EmptyTree is the tree view with no rows, so the position is empty.
func v9EmptyTree(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
}

func v9Rollback(mode string, selected int) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = model.ModeRollback
		m.state.Rollback = &model.RollbackState{
			AppName:     "app-a",
			Rows:        []model.RollbackRow{{ID: 3, Revision: "c3"}, {ID: 2, Revision: "b2"}, {ID: 1, Revision: "a1"}},
			SelectedIdx: selected,
			Mode:        mode,
		}
	}
}

func v9Upgrade(m *Model)  { m.state.UI.IsVersionOutdated = true }
func v9WhatsNew(m *Model) { m.state.UI.ShowWhatsNew = true }

func v9DeltaHint(installCmd string) func(m *Model) {
	return func(m *Model) {
		m.deltaHintOffered = true
		m.deltaHintShownAt = *v9FarFuture()
		m.deltaHint = installCmd
	}
}

// v9All applies several setups in order.
func v9All(setups ...func(m *Model)) func(m *Model) {
	return func(m *Model) {
		for _, s := range setups {
			s(m)
		}
	}
}

// v9SameNameApps lists 2 apps named "app-a" in different namespaces, the
// first one selected.
func v9SameNameApps(m *Model) {
	nsA, nsB := "ns-a", "ns-b"
	m.state.Apps = []model.App{
		{Name: "app-a", Sync: "Synced", Health: "Healthy", Namespace: &nsA, AppNamespace: &nsA},
		{Name: "app-b", Sync: "Synced", Health: "Healthy", Namespace: &nsA},
		{Name: "app-a", Sync: "OutOfSync", Health: "Degraded", Namespace: &nsB, AppNamespace: &nsB},
	}
	m.state.Index = nil
	m.state.Navigation.SelectedIdx = 0
}

// v9StatusCases cover every branch of renderStatusLine and statusLeftText.
var v9StatusCases = []v9Case{
	{"apps", func(m *Model) {}},
	{"apps_same_name_first_selected", v9SameNameApps},
	{"apps_empty_list", func(m *Model) { m.state.Apps = nil }},
	{"apps_filter", func(m *Model) { m.state.UI.ActiveFilter = "app" }},
	{"appset_scope", func(m *Model) {
		m.state.Selections.ScopeApplicationSets = map[string]bool{"zeta-set": true, "alpha-set": true}
	}},
	{"appset_scope_filter", func(m *Model) {
		m.state.Selections.ScopeApplicationSets = map[string]bool{"zeta-set": true, "alpha-set": true}
		m.state.UI.ActiveFilter = "app"
	}},
	{"clusters_view_with_filter_and_appset", func(m *Model) {
		m.state.Navigation.View = model.ViewClusters
		m.state.Selections.ScopeApplicationSets = map[string]bool{"alpha-set": true}
		m.state.UI.ActiveFilter = "zzz"
	}},
	{"tree", v9TreeModel},
	{"tree_selected_pod", func(m *Model) { v9TreeModel(m); m.treeView.SetSelectedIndex(1) }},
	{"tree_pane_open", func(m *Model) { v9TreeModel(m); m.state.Events = &model.EventsState{} }},
	{"tree_filter_matches", func(m *Model) { v9TreeModel(m); m.treeView.SetFilter("web") }},
	{"tree_filter_no_matches", func(m *Model) { v9TreeModel(m); m.treeView.SetFilter("zzz") }},
	{"tree_search_mode", func(m *Model) { v9TreeModel(m); m.state.Mode = model.ModeSearch }},
	{"tree_empty", v9EmptyTree},
	{"tree_app_filter_ignored", func(m *Model) { v9TreeModel(m); m.state.UI.ActiveFilter = "app" }},
	{"rollback_list", v9Rollback("list", 1)},
	{"rollback_confirm", v9Rollback("confirm", 0)},
	{"rollback_selected_past_end", v9Rollback("list", 7)},
	{"rollback_mode_without_state", func(m *Model) { m.state.Mode = model.ModeRollback }},
	{"copied", func(m *Model) { m.state.UI.SelectionCopied = true }},
	{"footer_notice", func(m *Model) { m.state.UI.FooterNotice = "Refused: read-only" }},
	{"copied_and_notice_in_tree", v9All(v9TreeModel, func(m *Model) {
		m.state.UI.SelectionCopied = true
		m.state.UI.FooterNotice = "Refused: read-only"
	})},
	{"upgrade", v9Upgrade},
	{"upgrade_just_shown", v9All(v9Upgrade, func(m *Model) {
		m.state.UI.UpdateInfo = &model.UpdateInfo{NotificationShownAt: v9FarFuture()}
	})},
	{"upgrade_timed_out", v9All(v9Upgrade, func(m *Model) {
		m.state.UI.UpdateInfo = &model.UpdateInfo{NotificationShownAt: v9LongAgo()}
	})},
	{"upgrade_and_whats_new", v9All(v9Upgrade, v9WhatsNew)},
	{"upgrade_timed_out_and_whats_new", v9All(v9Upgrade, v9WhatsNew, func(m *Model) {
		m.state.UI.UpdateInfo = &model.UpdateInfo{NotificationShownAt: v9LongAgo()}
	})},
	{"upgrade_in_tree", v9All(v9TreeModel, v9Upgrade)},
	{"upgrade_in_empty_tree", v9All(v9EmptyTree, v9Upgrade)},
	{"upgrade_in_rollback", v9All(v9Rollback("list", 0), v9Upgrade)},
	{"upgrade_and_notice", v9All(v9Upgrade, func(m *Model) { m.state.UI.FooterNotice = "Refused: read-only" })},
	{"whats_new", v9WhatsNew},
	{"whats_new_just_shown", v9All(v9WhatsNew, func(m *Model) { m.state.UI.WhatsNewShownAt = v9FarFuture() })},
	{"whats_new_timed_out", v9All(v9WhatsNew, func(m *Model) { m.state.UI.WhatsNewShownAt = v9LongAgo() })},
	{"whats_new_in_tree", v9All(v9TreeModel, v9WhatsNew)},
	{"whats_new_in_empty_tree", v9All(v9EmptyTree, v9WhatsNew)},
	{"whats_new_and_delta_hint", v9All(v9WhatsNew, v9DeltaHint("sudo apt install git-delta"))},
	{"delta_hint", v9DeltaHint("sudo apt install git-delta")},
	{"delta_hint_without_command", v9DeltaHint("")},
	{"delta_hint_expired", v9All(v9DeltaHint("sudo apt install git-delta"), func(m *Model) { m.deltaHintShownAt = time.Time{} })},
	{"delta_hint_and_notice", v9All(v9DeltaHint("sudo apt install git-delta"), func(m *Model) {
		m.state.UI.FooterNotice = "Refused: read-only"
	})},
	{"delta_hint_in_tree", v9All(v9TreeModel, v9DeltaHint("sudo apt install git-delta"))},
}

// v9StatusSweepCases are the cases whose output depends on the width.
func v9StatusSweepCases() []v9Case {
	want := map[string]bool{
		"apps": true, "upgrade": true, "upgrade_in_tree": true, "upgrade_in_empty_tree": true,
		"upgrade_and_notice": true, "whats_new": true, "whats_new_in_empty_tree": true,
		"delta_hint": true, "delta_hint_without_command": true, "delta_hint_and_notice": true,
		"tree": true, "tree_pane_open": true, "rollback_list": true, "rollback_confirm": true,
		"copied_and_notice_in_tree": true, "appset_scope_filter": true, "tree_filter_matches": true,
	}
	var out []v9Case
	for _, c := range v9StatusCases {
		if want[c.name] {
			out = append(out, c)
		}
	}
	return out
}

func TestChar_V9_StatusLine_Frames(t *testing.T) {
	v9PinTheme(t)
	var b strings.Builder
	for _, c := range v9StatusCases {
		for _, size := range v9Sizes {
			b.WriteString(v9Frame(v9StatusLineRenderer, c, size))
		}
	}
	compareWithGolden(t, "char_v9_status_line", b.String())
}

func TestChar_V9_StatusLine_WidthSweep(t *testing.T) {
	v9PinTheme(t)
	compareWithGolden(t, "char_v9_status_line_sweep", v9Sweep(v9StatusLineRenderer, v9StatusSweepCases(), 24))
}

// The left text alone, for every view and filter combination.
func TestChar_V9_StatusLeftText(t *testing.T) {
	v9PinTheme(t)
	var b strings.Builder
	for _, c := range v9StatusCases {
		m := buildTestModelWithApps(80, 24)
		c.setup(m)
		fmt.Fprintf(&b, "%s: %q\n", c.name, m.statusLeftText())
	}
	compareWithGolden(t, "char_v9_status_left_text", b.String())
}

// The status line reads the model and does not change it.
func TestChar_V9_StatusLine_LeavesModelAlone(t *testing.T) {
	v9PinTheme(t)
	for _, c := range v9StatusCases {
		m := buildTestModelWithApps(80, 24)
		c.setup(m)
		before := fmt.Sprintf("%+v", m.state.UI)
		first := m.renderStatusLine()
		if second := m.renderStatusLine(); second != first {
			t.Errorf("%s: second render differs:\n%q\n%q", c.name, first, second)
		}
		if after := fmt.Sprintf("%+v", m.state.UI); after != before {
			t.Errorf("%s: UI state changed:\n%s\n%s", c.name, before, after)
		}
	}
}

// v9BannerModel is a model with no apps list on screen: the banner reads
// only the server, context, scopes and API version.
func v9BannerModel(cols, rows int) *Model {
	m := buildTestModelWithApps(cols, rows)
	m.state.Server = &model.Server{BaseURL: "https://argo.example.com"}
	return m
}

func v9Scopes(cls, ns, proj []string) func(m *Model) {
	return func(m *Model) {
		m.state.Selections.ScopeClusters = model.StringSetFromSlice(cls)
		m.state.Selections.ScopeNamespaces = model.StringSetFromSlice(ns)
		m.state.Selections.ScopeProjects = model.StringSetFromSlice(proj)
	}
}

func v9Context(name string) func(m *Model) {
	return func(m *Model) { m.currentContextName = name }
}

// v9BannerCases cover renderBanner, renderContextBlock and, at low heights,
// renderCompactBanner.
var v9BannerCases = []v9Case{
	{"no_server", func(m *Model) { m.state.Server = nil }},
	{"no_server_with_context", v9All(v9Context("prod-ctx"), func(m *Model) { m.state.Server = nil })},
	{"server_only", func(m *Model) {}},
	{"server_without_host", func(m *Model) { m.state.Server.BaseURL = "not a url" }},
	{"server_empty_url", func(m *Model) { m.state.Server.BaseURL = "" }},
	{"server_api_version", func(m *Model) { m.state.APIVersion = "v2.11.3" }},
	{"context_full", v9All(v9Context("prod-ctx"),
		v9Scopes([]string{"in-cluster"}, []string{"payments", "billing"}, []string{"team-a"}),
		func(m *Model) { m.state.APIVersion = "v2.11.3" })},
	{"context_only", v9Context("prod-ctx")},
	{"scopes_without_context", v9Scopes([]string{"in-cluster", "edge"}, nil, []string{"team-a"})},
	{"tree_app_fallback", v9TreeApp("payments", "billing")},
	{"tree_app_blank_fallback", v9TreeApp("  ", "")},
	{"tree_app_scope_wins", v9All(v9TreeApp("payments", "billing"), v9Scopes(nil, []string{"scoped-ns"}, []string{"scoped-proj"}))},
	{"tall_context_block", v9All(v9Context("prod-ctx"),
		v9Scopes([]string{"c1\nc2\nc3"}, []string{"payments"}, []string{"team-a"}),
		func(m *Model) { m.state.APIVersion = "v2.11.3" })},
	{"long_names", v9All(v9Context("production-eu-west-1-primary"),
		v9Scopes([]string{"in-cluster-long-name"}, []string{"payments-namespace"}, []string{"billing-project"}))},
}

// v9TreeApp opens the tree of app-a, deployed to ns in project proj.
func v9TreeApp(ns, proj string) func(m *Model) {
	return func(m *Model) {
		m.state.Navigation.View = model.ViewTree
		m.state.UI.TreeApp = &model.TreeAppInfo{Name: "app-a", DestNamespace: &ns, Project: &proj}
	}
}

// v9BannerSizes add the boundaries of renderBanner: compact at 22 rows and
// below, narrow at 100 columns and below, the version at 72 and above.
var v9BannerSizes = []v9Size{
	{80, 24}, {100, 30}, {40, 24}, {16, 24},
	{101, 30}, {120, 30}, {72, 24}, {71, 24},
	{80, 22}, {80, 23}, {40, 20}, {100, 22},
}

func TestChar_V9_Banner_Frames(t *testing.T) {
	v9PinTheme(t)
	var b strings.Builder
	for _, c := range v9BannerCases {
		for _, size := range v9BannerSizes {
			b.WriteString(v9Frame(v9BannerRenderer, c, size))
		}
	}
	compareWithGolden(t, "char_v9_banner", b.String())
}

// v9CompactCases pick name lengths that reach each fallback of the compact
// banner: one line, two lines with the badge, two lines without it, each of
// the 3 dropped parts, and the clipped single line.
func v9CompactCases() []v9Case {
	long := strings.Repeat("x", 44)
	named := func(ctx, cls, ns, proj string) func(m *Model) {
		return v9All(v9Context(ctx), v9Scopes([]string{cls}, []string{ns}, []string{proj}))
	}
	return []v9Case{
		{"nothing", func(m *Model) { m.state.Server = nil }},
		{"server_only", func(m *Model) {}},
		{"short_names", named("ctx", "cls", "ns", "proj")},
		{"medium_names", named("prod-ctx", "in-cluster", "payments", "team-a")},
		{"long_context", named("ctx-"+long, "cls", "ns", "proj")},
		{"long_cluster", named("ctx", "cls-"+long, "ns", "proj")},
		{"long_namespace", named("ctx", "cls", "ns-"+long, "proj")},
		{"long_project", named("ctx", "cls", "ns", "proj-"+long)},
		{"tree_app_fallback", v9TreeApp("payments", "billing")},
	}
}

func TestChar_V9_CompactBanner_WidthSweep(t *testing.T) {
	v9PinTheme(t)
	compareWithGolden(t, "char_v9_compact_banner_sweep", v9Sweep(v9BannerRenderer, v9CompactCases(), 20))
}

// Raw frames of the compact banner, so its styles are pinned too.
func TestChar_V9_CompactBanner_Frames(t *testing.T) {
	v9PinTheme(t)
	sizes := []v9Size{{100, 20}, {80, 20}, {40, 20}, {30, 20}, {16, 20}}
	var b strings.Builder
	for _, c := range v9CompactCases() {
		for _, size := range sizes {
			b.WriteString(v9Frame(v9BannerRenderer, c, size))
		}
	}
	compareWithGolden(t, "char_v9_compact_banner", b.String())
}

// renderContextBlock alone, narrow and wide.
func TestChar_V9_ContextBlock(t *testing.T) {
	v9PinTheme(t)
	var b strings.Builder
	for _, c := range v9BannerCases {
		for _, narrow := range []bool{true, false} {
			m := v9BannerModel(120, 30)
			c.setup(m)
			fmt.Fprintf(&b, "%s narrow=%v: %q\n", c.name, narrow, m.renderContextBlock(narrow))
		}
	}
	compareWithGolden(t, "char_v9_context_block", b.String())
}
