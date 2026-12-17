package main

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

// v3Size is one terminal size.
type v3Size struct{ cols, rows int }

// v3Case is one model setup.
type v3Case struct {
	name  string
	setup func(m *Model)
}

// v3Sizes are the standard sizes of the slice, one terminal under 20 columns,
// and one so narrow that the modal's inner width clamps to 0.
var v3Sizes = []v3Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}, {10, 24}}

// v3PinTheme renders with the real default palette whatever ran before:
// other tests call applyTheme, and the package starts with basic colors.
func v3PinTheme(t *testing.T) {
	t.Helper()
	withRealPalette(t)
	t.Cleanup(v3SaveGlobals())
	applyTheme(theme.Default())
}

// v3SaveGlobals saves every global that applyTheme writes and returns the
// function that puts them back.
func v3SaveGlobals() func() {
	colors, styles := v3ThemeColors(), v3ThemeStyles()
	savedColors := make([]color.Color, len(colors))
	for i, c := range colors {
		savedColors[i] = *c
	}
	savedStyles := make([]lipgloss.Style, len(styles))
	for i, s := range styles {
		savedStyles[i] = *s
	}
	return func() {
		for i, c := range colors {
			*c = savedColors[i]
		}
		for i, s := range styles {
			*s = savedStyles[i]
		}
	}
}

func v3ThemeColors() []*color.Color {
	return []*color.Color{
		&magentaBright, &yellowBright, &dimColor, &syncedColor, &outOfSyncColor,
		&progressColor, &unknownColor, &cyanBright, &whiteBright, &redColor,
		&helpTitleColor, &helpSectionColor, &helpHighlightColor, &helpTextColor,
		&helpDimColor, &helpUrlColor, &mutedBG, &textOnSelected, &textOnCursorSelected,
		&keycapBG, &neutralBG, &inactiveBG, &tableBorderColor, &tableSelectedFG,
		&tableSelectedBG, &textOnAccent, &textOnInfo, &textOnDanger,
	}
}

func v3ThemeStyles() []*lipgloss.Style {
	return []*lipgloss.Style{
		&contentBorderStyle, &headerStyle, &selectedStyle, &statusStyle,
		&cursorOnSelectedStyle, &refreshFlashStyle,
	}
}

// v3DistinctPalette gives every palette slot its own colour. In the default
// palette some slots share a value, so a swap between those globals would not
// show in the other goldens.
func v3DistinctPalette() theme.Palette {
	c := func(n int) color.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", 13*n, 250-11*n, 9*n)) }
	return theme.NewPalette(
		c(1), c(2), c(3),
		c(4), c(5), c(6), c(7),
		c(8), c(9), c(10),
		c(11), c(12), c(13), c(14),
		c(15), c(16), c(17),
	)
}

// v3Model is a ready model at a size with no modal open. No apps: no golden
// shows the apps list.
func v3Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Navigation.View = model.ViewTree
	m.state.Modals = model.ModalState{}
	return m
}

// v3Text prints a rendered string: the stripped text with each line between
// bars (trailing spaces stay visible), then the raw text quoted.
func v3Text(b *strings.Builder, raw string) {
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(b, "|%s|\n", line)
	}
	fmt.Fprintf(b, "raw: %q\n", raw)
}

// v3Frames renders each case at each size with render.
func v3Frames(cases []v3Case, sizes []v3Size, render func(m *Model) string) string {
	var b strings.Builder
	for _, c := range cases {
		for _, size := range sizes {
			m := v3Model(size.cols, size.rows)
			c.setup(m)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
			v3Text(&b, render(m))
		}
	}
	return b.String()
}

func v3Str(s string) *string { return &s }

const v3LongError = "rpc error: code = PermissionDenied desc = permission denied: applications, delete, default/web, sub: alice, iat: 2026-12-17T04:00:00Z"

// v3AppDel is one app delete modal setup.
type v3AppDel struct {
	name, ns, key, policy string
	cascade               bool
	err                   *string
	selected              []string
}

func v3AppDelete(d v3AppDel) func(m *Model) {
	return func(m *Model) {
		m.state.Modals.DeleteAppName = v3Str(d.name)
		if d.ns != "" {
			m.state.Modals.DeleteAppNamespace = v3Str(d.ns)
		}
		m.state.Modals.DeleteConfirmationKey = d.key
		m.state.Modals.DeleteCascade = d.cascade
		m.state.Modals.DeletePropagationPolicy = d.policy
		m.state.Modals.DeleteError = d.err
		m.state.Selections.SelectedApps = v3Set(d.selected)
	}
}

func v3Set(keys []string) map[string]bool {
	out := map[string]bool{}
	for _, k := range keys {
		out[k] = true
	}
	return out
}

func v3AppDeleteCases() []v3Case {
	long := strings.Repeat("payments-", 7) + "api"
	return []v3Case{
		{"web_team_a_cascade_foreground", v3AppDelete(v3AppDel{name: "web", ns: "team-a", policy: "foreground", cascade: true})},
		{"web_team_b_key_y_background", v3AppDelete(v3AppDel{name: "web", ns: "team-b", key: "y", policy: "background"})},
		{"key_upper_Y_orphan", v3AppDelete(v3AppDel{name: "web", ns: "team-a", key: "Y", policy: "orphan", cascade: true})},
		{"key_n", v3AppDelete(v3AppDel{name: "web", key: "n", policy: "foreground"})},
		{"key_yy", v3AppDelete(v3AppDel{name: "web", key: "yy", policy: "foreground"})},
		{"policy_unknown", v3AppDelete(v3AppDel{name: "web", policy: "custom", cascade: true})},
		{"policy_empty", v3AppDelete(v3AppDel{name: "web"})},
		{"multi_three", v3AppDelete(v3AppDel{name: "__MULTI__", policy: "foreground", cascade: true, selected: []string{"web", "api", "db"}})},
		{"multi_none", v3AppDelete(v3AppDel{name: "__MULTI__", key: "y", policy: "background"})},
		{"error", v3AppDelete(v3AppDel{name: "web", policy: "foreground", cascade: true, err: v3Str("permission denied")})},
		{"error_empty", v3AppDelete(v3AppDel{name: "web", policy: "foreground", err: v3Str("")})},
		{"long_name_and_error", v3AppDelete(v3AppDel{name: long, key: "y", policy: "orphan", err: v3Str(v3LongError)})},
	}
}

func v3RenderAppDelete(m *Model) string { return m.renderAppDeleteConfirmModal() }

func TestChar_V3_AppDeleteConfirm(t *testing.T) {
	v3PinTheme(t)
	compareWithGolden(t, "char_v3_app_delete", v3Frames(v3AppDeleteCases(), v3Sizes, v3RenderAppDelete))
}

func TestChar_V3_AppDeleteConfirm_NilNameIsEmpty(t *testing.T) {
	v3PinTheme(t)
	m := v3Model(80, 24)
	m.state.Modals.DeleteAppNamespace = v3Str("team-a")
	m.state.Modals.DeleteConfirmationKey = "y"
	m.state.Modals.DeleteError = v3Str("boom")
	if got := m.renderAppDeleteConfirmModal(); got != "" {
		t.Fatalf("want empty string without DeleteAppName, got %q", got)
	}
}

// v3ResDel is one resource delete modal setup.
type v3ResDel struct {
	targets        []model.ResourceDeleteTarget
	key, policy    string
	cascade, force bool
	err            *string
}

func v3ResourceDelete(d v3ResDel) func(m *Model) {
	return func(m *Model) {
		m.state.Modals.ResourceDeleteAppName = v3Str("web")
		m.state.Modals.ResourceDeleteAppNamespace = v3Str("team-a")
		m.state.Modals.ResourceDeleteTargets = d.targets
		m.state.Modals.ResourceDeleteConfirmationKey = d.key
		m.state.Modals.ResourceDeletePropagationPolicy = d.policy
		m.state.Modals.ResourceDeleteCascade = d.cascade
		m.state.Modals.ResourceDeleteForce = d.force
		m.state.Modals.ResourceDeleteError = d.err
	}
}

// v3DelTarget is a resource of app web; ns is the resource's namespace.
func v3DelTarget(kind, ns, name string) model.ResourceDeleteTarget {
	return model.ResourceDeleteTarget{AppName: "web", Group: "apps", Kind: kind, Namespace: ns, Name: name, Version: "v1"}
}

func v3ResourceDeleteCases() []v3Case {
	teamA, teamB := v3DelTarget("Deployment", "team-a", "web"), v3DelTarget("Deployment", "team-b", "web")
	cluster := v3DelTarget("ClusterRole", "", "web")
	long := v3DelTarget("CustomResourceDefinition", "platform-observability", "prometheusrules.monitoring.coreos.com")
	return []v3Case{
		{"one_team_a_cascade_foreground", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamA}, policy: "foreground", cascade: true})},
		{"one_team_b_key_y_background_force", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamB}, key: "y", policy: "background", force: true})},
		{"cluster_scoped_key_Y_orphan", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{cluster}, key: "Y", policy: "orphan", cascade: true, force: true})},
		{"key_n_policy_unknown", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamA}, key: "n", policy: "custom"})},
		{"key_yy_policy_empty", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamA}, key: "yy"})},
		{"no_targets", v3ResourceDelete(v3ResDel{policy: "foreground", cascade: true})},
		{"two_same_name", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamA, teamB}, key: "y", policy: "foreground", cascade: true})},
		{"error", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamA}, policy: "foreground", err: v3Str("permission denied")})},
		{"error_empty", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{teamA}, policy: "background", err: v3Str("")})},
		{"long_target_and_error", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{long}, key: "y", policy: "orphan", force: true, err: v3Str(v3LongError)})},
	}
}

func v3RenderResourceDelete(m *Model) string { return m.renderResourceDeleteConfirmModal() }

func TestChar_V3_ResourceDeleteConfirm(t *testing.T) {
	v3PinTheme(t)
	compareWithGolden(t, "char_v3_resource_delete", v3Frames(v3ResourceDeleteCases(), v3Sizes, v3RenderResourceDelete))
}

func TestChar_V3_ResourceDeleteConfirm_NilAppIsEmpty(t *testing.T) {
	v3PinTheme(t)
	m := v3Model(80, 24)
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{v3DelTarget("Deployment", "team-a", "web")}
	m.state.Modals.ResourceDeleteError = v3Str("boom")
	if got := m.renderResourceDeleteConfirmModal(); got != "" {
		t.Fatalf("want empty string without ResourceDeleteAppName, got %q", got)
	}
}

// v3ResSync is one resource sync modal setup.
type v3ResSync struct {
	targets      []model.ResourceSyncTarget
	selected     int
	prune, force bool
	err          *string
}

func v3ResourceSync(s v3ResSync) func(m *Model) {
	return func(m *Model) {
		m.state.Modals.ResourceSyncAppName = v3Str("web")
		m.state.Modals.ResourceSyncTargets = s.targets
		m.state.Modals.ResourceSyncConfirmSelected = s.selected
		m.state.Modals.ResourceSyncPrune = s.prune
		m.state.Modals.ResourceSyncForce = s.force
		m.state.Modals.ResourceSyncError = s.err
	}
}

func v3SyncTarget(kind, ns, name string) model.ResourceSyncTarget {
	return model.ResourceSyncTarget{AppName: "web", Group: "apps", Kind: kind, Namespace: ns, Name: name}
}

func v3ResourceSyncCases() []v3Case {
	teamA, teamB := v3SyncTarget("Deployment", "team-a", "web"), v3SyncTarget("Deployment", "team-b", "web")
	cluster := v3SyncTarget("ClusterRole", "", "web")
	long := v3SyncTarget("CustomResourceDefinition", "platform-observability", "prometheusrules.monitoring.coreos.com")
	return []v3Case{
		{"one_team_a_sync_selected", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{teamA}})},
		{"one_team_b_cancel_prune_force", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{teamB}, selected: 1, prune: true, force: true})},
		{"cluster_scoped_selected_2_prune", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{cluster}, selected: 2, prune: true})},
		{"selected_negative_force", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{teamA}, selected: -1, force: true})},
		{"no_targets", v3ResourceSync(v3ResSync{})},
		{"two_same_name", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{teamA, teamB}, prune: true})},
		{"error", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{teamA}, err: v3Str("permission denied")})},
		{"error_empty", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{teamA}, selected: 1, err: v3Str("")})},
		{"long_target_and_error", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{long}, prune: true, force: true, err: v3Str(v3LongError)})},
	}
}

func v3RenderResourceSync(m *Model) string { return m.renderResourceSyncConfirmModal() }

func TestChar_V3_ResourceSyncConfirm(t *testing.T) {
	v3PinTheme(t)
	compareWithGolden(t, "char_v3_resource_sync", v3Frames(v3ResourceSyncCases(), v3Sizes, v3RenderResourceSync))
}

func TestChar_V3_ResourceSyncConfirm_NilAppIsEmpty(t *testing.T) {
	v3PinTheme(t)
	m := v3Model(80, 24)
	m.state.Modals.ResourceSyncTargets = []model.ResourceSyncTarget{v3SyncTarget("Deployment", "team-a", "web")}
	m.state.Modals.ResourceSyncError = v3Str("boom")
	if got := m.renderResourceSyncConfirmModal(); got != "" {
		t.Fatalf("want empty string without ResourceSyncAppName, got %q", got)
	}
}

func v3Policy(st model.SyncPolicyState) func(m *Model) {
	return func(m *Model) {
		s := st
		m.state.Modals.SyncPolicy = &s
	}
}

func v3PolicyTargets(nss ...string) []model.AppActionTarget {
	out := make([]model.AppActionTarget, len(nss))
	for i, ns := range nss {
		out[i] = model.AppActionTarget{AppName: "web", AppNamespace: v3Str(ns)}
	}
	return out
}

func v3SyncPolicyCases() []v3Case {
	long := []model.AppActionTarget{{AppName: strings.Repeat("payments-", 7) + "api"}}
	return []v3Case{
		{"one_team_a_all_off_save", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a")})},
		{"one_team_b_all_on_cancel", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-b"), Enabled: true, Prune: true, SelfHeal: true, ConfirmSelected: 1})},
		{"selected_2_no_button_active", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), Enabled: true, ConfirmSelected: 2})},
		{"selected_negative", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), Prune: true, ConfirmSelected: -1})},
		{"prune_only", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), Prune: true})},
		{"self_heal_only", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), SelfHeal: true})},
		{"prune_mixed_only", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a", "team-b"), Prune: true, PruneMixed: true})},
		{"self_heal_mixed_only", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a", "team-b"), SelfHealMixed: true})},
		{"mixed_all", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a", "team-b"), Enabled: true, EnabledMixed: true, PruneMixed: true, SelfHeal: true, SelfHealMixed: true})},
		{"no_targets", v3Policy(model.SyncPolicyState{})},
		{"two_same_name", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a", "team-b"), Enabled: true})},
		{"loading_flag_ignored", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), Loading: true, SaveSeq: 3})},
		{"error", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), Error: "permission denied"})},
		{"error_one_char", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a"), Error: "x"})},
		{"long_name_and_error", v3Policy(model.SyncPolicyState{Targets: long, Enabled: true, Prune: true, Error: v3LongError})},
	}
}

func v3RenderSyncPolicy(m *Model) string { return m.renderSyncPolicyConfirmModal() }

func TestChar_V3_SyncPolicyConfirm(t *testing.T) {
	v3PinTheme(t)
	compareWithGolden(t, "char_v3_sync_policy", v3Frames(v3SyncPolicyCases(), v3Sizes, v3RenderSyncPolicy))
}

func TestChar_V3_SyncPolicyConfirm_NilIsEmpty(t *testing.T) {
	v3PinTheme(t)
	m := v3Model(80, 24)
	if got := m.renderSyncPolicyConfirmModal(); got != "" {
		t.Fatalf("want empty string without SyncPolicy, got %q", got)
	}
}

// v3OptsCase is one call of renderSyncOptions.
type v3OptsCase struct {
	name  string
	opts  []syncOption
	width int
}

func v3SyncOptionsCases() []v3OptsCase {
	prune := syncOption{Key: "p", Label: "Prune", On: true, Clause: "removes extras", Danger: true}
	return []v3OptsCase{
		{"nil", nil, 40},
		{"empty", []syncOption{}, 40},
		{"off_with_clause", []syncOption{{Key: "p", Label: "Prune", Clause: "removes extras", Danger: true}}, 40},
		{"on_plain", []syncOption{{Key: "w", Label: "Watch", On: true}}, 40},
		{"on_clause_fits", []syncOption{prune}, 40},
		{"on_clause_exact_fit", []syncOption{prune}, 33},
		{"on_clause_one_short", []syncOption{prune}, 32},
		{"on_clause_width_0", []syncOption{prune}, 0},
		{"multibyte_clause_byte_fit", []syncOption{{Key: "x", Label: "Größe", On: true, Clause: "für"}}, 23},
		{"multibyte_clause_rune_fit_only", []syncOption{{Key: "x", Label: "Größe", On: true, Clause: "für"}}, 22},
		{"mixed_on_with_clause", []syncOption{{Key: "p", Label: "Prune", On: true, Mixed: true, Clause: "removes extras", Danger: true}}, 60},
		{"mixed_off", []syncOption{{Key: "a", Label: "Auto-sync", Mixed: true}}, 60},
		{"on_danger", []syncOption{{Key: "f", Label: "Force", On: true, Danger: true}}, 60},
		{"on_info", []syncOption{{Key: "d", Label: "Dry run", On: true, Clause: "validates only", Info: true}}, 60},
		{"on_inert_beats_danger", []syncOption{{Key: "f", Label: "Force", On: true, Clause: "inert in dry run", Inert: true, Danger: true}}, 60},
		{"on_danger_beats_info", []syncOption{{Key: "z", Label: "Zap", On: true, Danger: true, Info: true}}, 60},
		{"off_flags_ignored", []syncOption{{Key: "f", Label: "Force", Clause: "c", Inert: true, Danger: true, Info: true}}, 60},
		{"long_label_and_key", []syncOption{{Key: "ctrl+p", Label: "Prune propagation", On: true, Clause: "x"}}, 60},
		{"confirm_sync_rows", []syncOption{
			prune,
			{Key: "f", Label: "Force", On: true, Clause: "inert in dry run", Inert: true},
			{Key: "d", Label: "Dry run", On: true, Clause: "validates only", Info: true},
			{Key: "w", Label: "Watch"},
		}, 34},
	}
}

func v3SyncOptionsFrames(cases []v3OptsCase) string {
	var b strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&b, "=== %s width=%d\n", c.name, c.width)
		v3Text(&b, renderSyncOptions(c.opts, c.width))
	}
	return b.String()
}

func TestChar_V3_SyncOptions(t *testing.T) {
	v3PinTheme(t)
	compareWithGolden(t, "char_v3_sync_options", v3SyncOptionsFrames(v3SyncOptionsCases()))
}

// TestChar_V3_SyncOptions_ClauseFit pins the fit rule: the clause shows when
// the value column, the value, 2 spaces and the clause fit in innerWidth,
// counted in bytes.
func TestChar_V3_SyncOptions_ClauseFit(t *testing.T) {
	v3PinTheme(t)
	prune := []syncOption{{Key: "p", Label: "Prune", On: true, Clause: "removes extras"}}
	if got := stripANSI(renderSyncOptions(prune, 33)); !strings.HasSuffix(got, "On  removes extras") {
		t.Errorf("width 33: want the clause, got %q", got)
	}
	if got := stripANSI(renderSyncOptions(prune, 32)); !strings.HasSuffix(got, "On") {
		t.Errorf("width 32: want no clause, got %q", got)
	}
	wide := []syncOption{{Key: "x", Label: "Größe", On: true, Clause: "für"}}
	if got := stripANSI(renderSyncOptions(wide, 22)); strings.Contains(got, "für") {
		t.Errorf("width 22: a 4-byte clause must not fit, got %q", got)
	}
}

// v3Render is one target renderer with its cases.
type v3Render struct {
	name   string
	cases  []v3Case
	render func(m *Model) string
}

func v3AllRenders() []v3Render {
	return []v3Render{
		{"app_delete", v3AppDeleteCases(), v3RenderAppDelete},
		{"resource_delete", v3ResourceDeleteCases(), v3RenderResourceDelete},
		{"resource_sync", v3ResourceSyncCases(), v3RenderResourceSync},
		{"sync_policy", v3SyncPolicyCases(), v3RenderSyncPolicy},
	}
}

// v3WidthSizes sit on the edges of the modal width rule
// min(max(36, cols/2), cols-6): 42 and 60 give the 36-column minimum, 75 the
// first width above it from an odd half.
var v3WidthSizes = []v3Size{{42, 24}, {60, 24}, {75, 24}}

// TestChar_V3_ModalWidths renders the first 2 cases of each modal at the edges
// of the width rule.
func TestChar_V3_ModalWidths(t *testing.T) {
	v3PinTheme(t)
	var b strings.Builder
	for _, r := range v3AllRenders() {
		b.WriteString(v3Frames(r.cases[:2], v3WidthSizes, r.render))
	}
	compareWithGolden(t, "char_v3_widths", b.String())
}

func TestChar_V3_DistinctPalette(t *testing.T) {
	v3PinTheme(t)
	applyTheme(v3DistinctPalette())
	var b strings.Builder
	for _, r := range v3AllRenders() {
		b.WriteString(v3Frames(r.cases, v3Sizes[:1], r.render))
	}
	b.WriteString(v3SyncOptionsFrames(v3SyncOptionsCases()))
	compareWithGolden(t, "char_v3_distinct_palette", b.String())
}

// TestChar_V3_RenderersLeaveModelAlone checks that the renderers read the
// model and leave it as it was: 2 renders give the same bytes, and the modal
// and selection state (pointed-to values included) does not change.
func TestChar_V3_RenderersLeaveModelAlone(t *testing.T) {
	v3PinTheme(t)
	for _, r := range v3AllRenders() {
		for _, c := range r.cases {
			v3LeavesModelAlone(t, r, c)
		}
	}
}

func v3State(t *testing.T, m *Model) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Modals     model.ModalState
		Selections model.SelectionState
		Terminal   model.TerminalState
	}{m.state.Modals, m.state.Selections, m.state.Terminal})
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	return string(b)
}

func v3LeavesModelAlone(t *testing.T, r v3Render, c v3Case) {
	t.Helper()
	m := v3Model(80, 24)
	c.setup(m)
	before := v3State(t, m)
	first, second := r.render(m), r.render(m)
	if first != second {
		t.Errorf("%s/%s: 2 renders differ", r.name, c.name)
	}
	if after := v3State(t, m); before != after {
		t.Errorf("%s/%s: state changed:\nbefore %s\nafter  %s", r.name, c.name, before, after)
	}
}

// TestChar_V3_SameNameAppsKeepNamespace covers 2 apps named web in team-a and
// team-b (ADR-0004). The app delete and sync policy modals show the name only,
// so both render the same bytes; each model keeps its own namespace. The
// resource modals show the resource's namespace in the subject.
func TestChar_V3_SameNameAppsKeepNamespace(t *testing.T) {
	v3PinTheme(t)
	for _, r := range v3SameNamePairs() {
		v3CheckSameNamePair(t, r)
	}
}

// v3SameNamePair renders the same modal for the team-a and team-b app.
type v3SameNamePair struct {
	name       string
	a, b       v3Case
	render     func(m *Model) string
	sameOutput bool
	namespace  func(m *Model) string
}

func v3SameNamePairs() []v3SameNamePair {
	return []v3SameNamePair{
		{"app_delete",
			v3Case{"a", v3AppDelete(v3AppDel{name: "web", ns: "team-a", policy: "foreground", cascade: true})},
			v3Case{"b", v3AppDelete(v3AppDel{name: "web", ns: "team-b", policy: "foreground", cascade: true})},
			v3RenderAppDelete, true, func(m *Model) string { return *m.state.Modals.DeleteAppNamespace }},
		{"sync_policy",
			v3Case{"a", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-a")})},
			v3Case{"b", v3Policy(model.SyncPolicyState{Targets: v3PolicyTargets("team-b")})},
			v3RenderSyncPolicy, true, func(m *Model) string { return *m.state.Modals.SyncPolicy.Targets[0].AppNamespace }},
		{"resource_delete",
			v3Case{"a", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{v3DelTarget("Deployment", "team-a", "web")}})},
			v3Case{"b", v3ResourceDelete(v3ResDel{targets: []model.ResourceDeleteTarget{v3DelTarget("Deployment", "team-b", "web")}})},
			v3RenderResourceDelete, false, func(m *Model) string { return m.state.Modals.ResourceDeleteTargets[0].Namespace }},
		{"resource_sync",
			v3Case{"a", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{v3SyncTarget("Deployment", "team-a", "web")}})},
			v3Case{"b", v3ResourceSync(v3ResSync{targets: []model.ResourceSyncTarget{v3SyncTarget("Deployment", "team-b", "web")}})},
			v3RenderResourceSync, false, func(m *Model) string { return m.state.Modals.ResourceSyncTargets[0].Namespace }},
	}
}

func v3CheckSameNamePair(t *testing.T, p v3SameNamePair) {
	t.Helper()
	ma, mb := v3Model(80, 24), v3Model(80, 24)
	p.a.setup(ma)
	p.b.setup(mb)
	outA, outB := p.render(ma), p.render(mb)
	if (outA == outB) != p.sameOutput {
		t.Errorf("%s: same output = %v, want %v:\n%s\n%s", p.name, outA == outB, p.sameOutput, stripANSI(outA), stripANSI(outB))
	}
	if got := p.namespace(ma); got != "team-a" {
		t.Errorf("%s: team-a model now has namespace %q", p.name, got)
	}
	if got := p.namespace(mb); got != "team-b" {
		t.Errorf("%s: team-b model now has namespace %q", p.name, got)
	}
	if !p.sameOutput && !strings.Contains(stripANSI(outB), "Deployment/team-b/web") {
		t.Errorf("%s: want the team-b subject, got:\n%s", p.name, stripANSI(outB))
	}
}
