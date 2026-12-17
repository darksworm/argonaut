package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

// v4Size is one terminal size.
type v4Size struct{ cols, rows int }

// v4Case is one model setup.
type v4Case struct {
	name  string
	setup func(m *Model)
}

// v4Sizes are the standard sizes of the slice, plus one terminal under 20
// columns.
var v4Sizes = []v4Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}}

// v4PinTheme renders with the real default palette whatever ran before:
// other tests call applyTheme, and the package starts with basic colors.
func v4PinTheme(t *testing.T) {
	t.Helper()
	withRealPalette(t)
	t.Cleanup(v4SaveGlobals())
	applyTheme(theme.Default())
}

// v4SaveGlobals saves every global that applyTheme writes and returns the
// function that puts them back.
func v4SaveGlobals() func() {
	colors, styles := v4ThemeColors(), v4ThemeStyles()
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

func v4ThemeColors() []*color.Color {
	return []*color.Color{
		&magentaBright, &yellowBright, &dimColor, &syncedColor, &outOfSyncColor,
		&progressColor, &unknownColor, &cyanBright, &whiteBright, &redColor,
		&helpTitleColor, &helpSectionColor, &helpHighlightColor, &helpTextColor,
		&helpDimColor, &helpUrlColor, &mutedBG, &textOnSelected, &textOnCursorSelected,
		&keycapBG, &neutralBG, &inactiveBG, &tableBorderColor, &tableSelectedFG,
		&tableSelectedBG, &textOnAccent, &textOnInfo, &textOnDanger,
	}
}

func v4ThemeStyles() []*lipgloss.Style {
	return []*lipgloss.Style{
		&contentBorderStyle, &headerStyle, &selectedStyle, &statusStyle,
		&cursorOnSelectedStyle, &refreshFlashStyle,
	}
}

// v4DistinctPalette gives every palette slot its own colour. In the default
// palette some slots share a value, so a swap between those globals would not
// show in the other goldens.
func v4DistinctPalette() theme.Palette {
	c := func(n int) color.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", 14*n, 255-12*n, 7*n)) }
	return theme.NewPalette(
		c(1), c(2), c(3),
		c(4), c(5), c(6), c(7),
		c(8), c(9), c(10),
		c(11), c(12), c(13), c(14),
		c(15), c(16), c(17),
	)
}

// v4Model is a ready model at a size with no modal open. No apps: no golden
// shows the apps list.
func v4Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Navigation.View = model.ViewApps
	m.state.Modals = model.ModalState{}
	return m
}

// v4Text prints a rendered string: the stripped text with each line between
// bars (trailing spaces stay visible), then the raw text quoted.
func v4Text(b *strings.Builder, raw string) {
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(b, "|%s|\n", line)
	}
	fmt.Fprintf(b, "raw: %q\n", raw)
}

// v4Frames renders each case at each size with render.
func v4Frames(cases []v4Case, sizes []v4Size, render func(m *Model) string) string {
	var b strings.Builder
	for _, c := range cases {
		for _, size := range sizes {
			m := v4Model(size.cols, size.rows)
			c.setup(m)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
			v4Text(&b, render(m))
		}
	}
	return b.String()
}

// v4AtSizes checks that a renderer that does not read the terminal size gives
// the same bytes at every size of the slice as at the first.
func v4AtSizes(t *testing.T, cases []v4Case, render func(m *Model) string) {
	t.Helper()
	for _, c := range cases {
		v4SameAtEverySize(t, c, render)
	}
}

func v4SameAtEverySize(t *testing.T, c v4Case, render func(m *Model) string) {
	t.Helper()
	_, want, _ := strings.Cut(v4Frames([]v4Case{c}, v4Sizes[:1], render), "\n")
	for _, size := range v4Sizes[1:] {
		_, got, _ := strings.Cut(v4Frames([]v4Case{c}, []v4Size{size}, render), "\n")
		if got != want {
			t.Errorf("%s @ %dx%d differs from @ %dx%d:\n%s\nwant:\n%s", c.name, size.cols, size.rows, v4Sizes[0].cols, v4Sizes[0].rows, got, want)
		}
	}
}

func v4Str(s string) *string { return &s }

func v4Upgrade(current, latest string, selected int) func(m *Model) {
	return func(m *Model) {
		m.state.UI.UpdateInfo = &model.UpdateInfo{Available: true, CurrentVersion: current, LatestVersion: latest}
		m.state.Modals.UpgradeSelected = selected
	}
}

func v4UpgradeConfirmCases() []v4Case {
	return []v4Case{
		{"no_update_info", func(m *Model) {}},
		{"upgrade_selected", v4Upgrade("v2.20.1", "v2.21.0", 0)},
		{"cancel_selected", v4Upgrade("v2.20.1", "v2.21.0", 1)},
		{"selected_2", v4Upgrade("v2.20.1", "v2.21.0", 2)},
		{"versions_without_v", v4Upgrade("2.20.1", "2.21.0", 0)},
		{"versions_vv_prefix", v4Upgrade("vv1.0.0", "dev", 1)},
		{"empty_versions", v4Upgrade("", "", 0)},
	}
}

func v4RenderUpgradeConfirm(m *Model) string { return m.renderUpgradeConfirmModal() }

func TestChar_V4_UpgradeConfirm(t *testing.T) {
	v4PinTheme(t)
	compareWithGolden(t, "char_v4_upgrade_confirm", v4Frames(v4UpgradeConfirmCases(), v4Sizes[:1], v4RenderUpgradeConfirm))
	v4AtSizes(t, v4UpgradeConfirmCases(), v4RenderUpgradeConfirm)
}

func TestChar_V4_UpgradeConfirm_NilInfoIsEmpty(t *testing.T) {
	v4PinTheme(t)
	m := v4Model(80, 24)
	m.state.Modals.UpgradeSelected = 1
	if got := m.renderUpgradeConfirmModal(); got != "" {
		t.Fatalf("want empty string without UpdateInfo, got %q", got)
	}
}

func v4RenderUpgradeSuccess(m *Model) string { return m.renderUpgradeSuccessModal() }

func v4UpgradeSuccessCases() []v4Case {
	return []v4Case{
		{"plain", func(m *Model) {}},
		{"with_update_info", v4Upgrade("v2.20.1", "v2.21.0", 1)},
	}
}

func TestChar_V4_UpgradeSuccess(t *testing.T) {
	v4PinTheme(t)
	compareWithGolden(t, "char_v4_upgrade_success", v4Frames(v4UpgradeSuccessCases(), v4Sizes[:1], v4RenderUpgradeSuccess))
	v4AtSizes(t, v4UpgradeSuccessCases(), v4RenderUpgradeSuccess)
}

func v4Contexts(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("ctx-%02d", i)
	}
	return out
}

func v4K9s(options []string, selected int) func(m *Model) {
	return func(m *Model) {
		m.k9sContextOptions = options
		m.k9sContextSelected = selected
	}
}

func v4K9sContextCases() []v4Case {
	long := []string{
		"kind-argonaut",
		"arn:aws:eks:eu-central-1:123456789012:cluster/production-platform-cluster",
		"gke_my-project_europe-west1-b_staging",
	}
	return []v4Case{
		{"no_options", v4K9s(nil, 0)},
		{"empty_options_selected_2", v4K9s([]string{}, 2)},
		{"one_option", v4K9s([]string{"kind-argonaut"}, 0)},
		{"three_first", v4K9s(v4Contexts(3), 0)},
		{"three_last", v4K9s(v4Contexts(3), 2)},
		{"three_selected_past_end", v4K9s(v4Contexts(3), 5)},
		{"three_selected_negative", v4K9s(v4Contexts(3), -1)},
		{"ten_last", v4K9s(v4Contexts(10), 9)},
		{"eleven_selected_9", v4K9s(v4Contexts(11), 9)},
		{"eleven_selected_10", v4K9s(v4Contexts(11), 10)},
		{"twelve_first", v4K9s(v4Contexts(12), 0)},
		{"twelve_middle", v4K9s(v4Contexts(12), 5)},
		{"twelve_selected_10", v4K9s(v4Contexts(12), 10)},
		{"twelve_last", v4K9s(v4Contexts(12), 11)},
		{"long_names_selected_long", v4K9s(long, 1)},
		{"long_names_selected_other", v4K9s(long, 2)},
	}
}

func v4RenderK9sContext(m *Model) string { return m.renderK9sContextSelectionModal() }

func TestChar_V4_K9sContextSelection(t *testing.T) {
	v4PinTheme(t)
	compareWithGolden(t, "char_v4_k9s_context", v4Frames(v4K9sContextCases(), v4Sizes[:1], v4RenderK9sContext))
	v4AtSizes(t, v4K9sContextCases(), v4RenderK9sContext)
}

func TestChar_V4_K9sContextSelection_NoOptionsIsEmpty(t *testing.T) {
	v4PinTheme(t)
	m := v4Model(80, 24)
	if got := m.renderK9sContextSelectionModal(); got != "" {
		t.Fatalf("want empty string without options, got %q", got)
	}
}

func v4K9sError(msg string) func(m *Model) {
	return func(m *Model) { m.state.Modals.K9sError = v4Str(msg) }
}

func v4K9sErrorCases() []v4Case {
	return []v4Case{
		{"no_error", func(m *Model) {}},
		{"short", v4K9sError("k9s not found in PATH")},
		{"empty", v4K9sError("")},
		{"long_wrapping", v4K9sError("failed to start k9s: exec: \"k9s\": executable file not found in $PATH; install it from https://k9scli.io/topics/install/ and try again")},
		{"multi_line", v4K9sError("k9s exited with status 1\ncontext \"prod\" not found in kubeconfig")},
	}
}

func v4RenderK9sError(m *Model) string { return m.renderK9sErrorModal() }

func TestChar_V4_K9sError(t *testing.T) {
	v4PinTheme(t)
	compareWithGolden(t, "char_v4_k9s_error", v4Frames(v4K9sErrorCases(), v4Sizes[:1], v4RenderK9sError))
	v4AtSizes(t, v4K9sErrorCases(), v4RenderK9sError)
}

func TestChar_V4_K9sError_NilIsEmpty(t *testing.T) {
	v4PinTheme(t)
	m := v4Model(80, 24)
	if got := m.renderK9sErrorModal(); got != "" {
		t.Fatalf("want empty string without an error, got %q", got)
	}
}

// v4ThemeOpts builds n theme options. The names are made up, so no golden
// pins the preset list of pkg/theme. The option at warnAt (if any) carries a
// warning.
func v4ThemeOpts(n, warnAt int) []themeOption {
	out := make([]themeOption, n)
	for i := range out {
		name := fmt.Sprintf("theme-%02d", i)
		out[i] = themeOption{Name: name, Display: name}
		if i == warnAt {
			out[i].Display = name + " (low contrast)"
			out[i].Warning = true
			out[i].WarningMessage = "Low contrast in this terminal"
		}
	}
	return out
}

// v4ThemeSel is a theme modal setup: the options, the selected index and the
// scroll offset.
type v4ThemeSel struct {
	opts     []themeOption
	selected int
	offset   int
}

func v4Theme(sel v4ThemeSel) func(m *Model) {
	return func(m *Model) {
		m.themeOptions = sel.opts
		m.state.UI.ThemeSelectedIndex = sel.selected
		m.state.UI.ThemeScrollOffset = sel.offset
	}
}

// v4ThemeMessageOnly selects an option that has a warning message but no
// warning flag: the flag alone decides whether the footer shows.
func v4ThemeMessageOnly(m *Model) {
	opts := v4ThemeOpts(5, -1)
	opts[2].WarningMessage = "Low contrast in this terminal"
	v4Theme(v4ThemeSel{opts, 2, 0})(m)
}

func v4ThemeCases() []v4Case {
	return []v4Case{
		{"five_fit", v4Theme(v4ThemeSel{v4ThemeOpts(5, -1), 2, 0})},
		{"five_fit_offset_2", v4Theme(v4ThemeSel{v4ThemeOpts(5, -1), 2, 2})},
		{"twenty_offset_1", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 1, 1})},
		{"fifteen_fit_exactly", v4Theme(v4ThemeSel{v4ThemeOpts(15, -1), 14, 0})},
		{"sixteen_top", v4Theme(v4ThemeSel{v4ThemeOpts(16, -1), 0, 0})},
		{"twenty_top", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 0, 0})},
		{"twenty_middle", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 10, 4})},
		{"twenty_bottom", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 19, 7})},
		{"twenty_offset_past_end", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 19, 25})},
		{"selected_out_of_view", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 0, 4})},
		{"warning_selected", v4Theme(v4ThemeSel{v4ThemeOpts(5, 3), 3, 0})},
		{"warning_not_selected", v4Theme(v4ThemeSel{v4ThemeOpts(5, 3), 1, 0})},
		{"warning_selected_scrolled_out", v4Theme(v4ThemeSel{v4ThemeOpts(20, 1), 1, 4})},
		{"warning_selected_scrolling", v4Theme(v4ThemeSel{v4ThemeOpts(20, 10), 10, 4})},
		{"warning_selected_first_in_view", v4Theme(v4ThemeSel{v4ThemeOpts(20, 4), 4, 4})},
		{"warning_selected_last_in_view", v4Theme(v4ThemeSel{v4ThemeOpts(20, 12), 12, 0})},
		{"warning_selected_just_below_view", v4Theme(v4ThemeSel{v4ThemeOpts(20, 13), 13, 0})},
		{"warning_selected_just_above_view", v4Theme(v4ThemeSel{v4ThemeOpts(20, 3), 3, 4})},
		{"message_without_warning_selected", v4ThemeMessageOnly},
	}
}

func v4RenderTheme(m *Model) string { return m.renderThemeSelectionModal() }

func TestChar_V4_ThemeSelection(t *testing.T) {
	v4PinTheme(t)
	compareWithGolden(t, "char_v4_theme", v4Frames(v4ThemeCases(), v4Sizes[:1], v4RenderTheme))
}

// TestChar_V4_ThemeSelection_Sizes pins the list height: it follows the
// terminal rows (rows minus 9, at least 5).
func TestChar_V4_ThemeSelection_Sizes(t *testing.T) {
	v4PinTheme(t)
	cases := []v4Case{{"twenty_middle", v4Theme(v4ThemeSel{v4ThemeOpts(20, -1), 10, 4})}}
	sizes := append([]v4Size{}, v4Sizes...)
	sizes = append(sizes, v4Size{80, 15}, v4Size{80, 14}, v4Size{80, 13}, v4Size{80, 0})
	compareWithGolden(t, "char_v4_theme_sizes", v4Frames(cases, sizes, v4RenderTheme))
}

func TestChar_V4_ThemeSelection_LoadsOptions(t *testing.T) {
	v4PinTheme(t)
	m := v4Model(80, 24)
	m.themeOptions = nil
	out := stripANSI(m.renderThemeSelectionModal())
	names := theme.Names()
	if len(m.themeOptions) != len(names) {
		t.Fatalf("want %d options loaded, got %d", len(names), len(m.themeOptions))
	}
	if len(names) == 0 || !strings.Contains(out, "► "+names[0]) {
		t.Fatalf("want the first preset selected in the modal, got:\n%s", out)
	}
}

// v4Render is one target renderer with its cases.
type v4Render struct {
	name   string
	cases  []v4Case
	render func(m *Model) string
}

func v4AllRenders() []v4Render {
	return []v4Render{
		{"upgrade_confirm", v4UpgradeConfirmCases(), v4RenderUpgradeConfirm},
		{"upgrade_success", v4UpgradeSuccessCases()[:1], v4RenderUpgradeSuccess},
		{"k9s_context", v4K9sContextCases(), v4RenderK9sContext},
		{"k9s_error", v4K9sErrorCases(), v4RenderK9sError},
		{"theme", v4ThemeCases(), v4RenderTheme},
	}
}

func TestChar_V4_DistinctPalette(t *testing.T) {
	v4PinTheme(t)
	applyTheme(v4DistinctPalette())
	var b strings.Builder
	for _, r := range v4AllRenders() {
		b.WriteString(v4Frames(r.cases, v4Sizes[:1], r.render))
	}
	compareWithGolden(t, "char_v4_distinct_palette", b.String())
}

// TestChar_V4_RenderersLeaveModelAlone checks that the renderers read the
// model and leave it as it was: 2 renders give the same bytes, and the state
// does not change.
func TestChar_V4_RenderersLeaveModelAlone(t *testing.T) {
	v4PinTheme(t)
	for _, r := range v4AllRenders() {
		for _, c := range r.cases {
			v4LeavesModelAlone(t, r, c)
		}
	}
}

func v4LeavesModelAlone(t *testing.T, r v4Render, c v4Case) {
	t.Helper()
	m := v4Model(80, 24)
	c.setup(m)
	state := func() string {
		return fmt.Sprintf("%+v|%+v|%v|%d|%d", m.state.UI, m.state.Modals, m.k9sContextOptions, m.k9sContextSelected, len(m.themeOptions))
	}
	before := state()
	first, second := r.render(m), r.render(m)
	if first != second {
		t.Errorf("%s/%s: 2 renders differ", r.name, c.name)
	}
	if after := state(); before != after {
		t.Errorf("%s/%s: state changed:\nbefore %s\nafter  %s", r.name, c.name, before, after)
	}
}
