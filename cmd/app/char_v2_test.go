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

// v2Size is one terminal size.
type v2Size struct{ cols, rows int }

// v2Case is one model setup.
type v2Case struct {
	name  string
	setup func(m *Model)
}

// v2Sizes are the standard sizes of the slice, one terminal under 20 columns,
// and one so narrow that the modal's inner width clamps to 0.
var v2Sizes = []v2Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}, {10, 24}}

// v2WidthSizes sit on the edges of min(max(36, cols/2), cols-6): 42 is the
// smallest width where both bounds give 36, 60 the last width where the
// minimum of 36 wins, 75 the first width above it from an odd half, 120 a
// plain half.
var v2WidthSizes = []v2Size{{42, 24}, {60, 24}, {75, 24}, {120, 30}}

// v2PinTheme renders with the real default palette whatever ran before:
// other tests call applyTheme, and the package starts with basic colors.
func v2PinTheme(t *testing.T) {
	t.Helper()
	withRealPalette(t)
	t.Cleanup(v2SaveGlobals())
	applyTheme(theme.Default())
}

// v2SaveGlobals saves every global that applyTheme writes and returns the
// function that puts them back.
func v2SaveGlobals() func() {
	colors, styles := v2ThemeColors(), v2ThemeStyles()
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

func v2ThemeColors() []*color.Color {
	return []*color.Color{
		&magentaBright, &yellowBright, &dimColor, &syncedColor, &outOfSyncColor,
		&progressColor, &unknownColor, &cyanBright, &whiteBright, &redColor,
		&helpTitleColor, &helpSectionColor, &helpHighlightColor, &helpTextColor,
		&helpDimColor, &helpUrlColor, &mutedBG, &textOnSelected, &textOnCursorSelected,
		&keycapBG, &neutralBG, &inactiveBG, &tableBorderColor, &tableSelectedFG,
		&tableSelectedBG, &textOnAccent, &textOnInfo, &textOnDanger,
	}
}

func v2ThemeStyles() []*lipgloss.Style {
	return []*lipgloss.Style{
		&contentBorderStyle, &headerStyle, &selectedStyle, &statusStyle,
		&cursorOnSelectedStyle, &refreshFlashStyle,
	}
}

// v2DistinctPalette gives every palette slot its own colour. In the default
// palette some slots share a value, so a swap between those globals would not
// show in the other goldens.
func v2DistinctPalette() theme.Palette {
	c := func(n int) color.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", 13*n, 250-11*n, 9*n)) }
	return theme.NewPalette(
		c(1), c(2), c(3),
		c(4), c(5), c(6), c(7),
		c(8), c(9), c(10),
		c(11), c(12), c(13), c(14),
		c(15), c(16), c(17),
	)
}

// v2Model is a ready model at a size with no modal open. No apps: no golden
// shows the apps list.
func v2Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Navigation.View = model.ViewTree
	m.state.Mode = model.ModeResourceAction
	m.state.Modals = model.ModalState{}
	return m
}

// v2Text prints a rendered string: the stripped text with each line between
// bars (trailing spaces stay visible), then the raw text quoted.
func v2Text(b *strings.Builder, raw string) {
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(b, "|%s|\n", line)
	}
	fmt.Fprintf(b, "raw: %q\n", raw)
}

// v2Frames renders each case at each size with render.
func v2Frames(cases []v2Case, sizes []v2Size, render func(m *Model) string) string {
	var b strings.Builder
	for _, c := range cases {
		for _, size := range sizes {
			m := v2Model(size.cols, size.rows)
			c.setup(m)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
			v2Text(&b, render(m))
		}
	}
	return b.String()
}

func v2Str(s string) *string { return &s }

// v2Target is a resource of app web in team-a; ns is the resource's namespace.
func v2Target(kind, ns, name string) model.ResourceActionTarget {
	return model.ResourceActionTarget{
		AppName: "web", AppNamespace: v2Str("team-a"),
		Group: "apps", Version: "v1", Kind: kind, Namespace: ns, Name: name,
	}
}

// v2Action opens the actions modal with a copy of st.
func v2Action(st model.ResourceActionState) func(m *Model) {
	return func(m *Model) {
		s := st
		if st.Actions != nil {
			s.Actions = append([]string{}, st.Actions...)
		}
		m.state.Modals.ResourceAction = &s
	}
}

func v2Deploy() model.ResourceActionTarget { return v2Target("Deployment", "team-a", "web") }

const v2LongError = "rpc error: code = PermissionDenied desc = permission denied: applications, action/apps/Deployment/restart, team-a/web"

// v2CapA lower-cases to a rune 1 byte longer, so a filter that matches it is
// longer than the action name.
const (
	v2CapA   = "Ⱥ"
	v2LowerA = "ⱥ"
)

func v2ActionCases() []v2Case {
	deploy := v2Deploy()
	cluster := v2Target("ClusterRole", "", "web")
	rollout := model.ResourceActionTarget{AppName: "checkout", Group: "argoproj.io", Version: "v1alpha1", Kind: "Rollout", Namespace: "team-b", Name: "checkout"}
	six := []string{"abcdef", "ghijkl", "mnopqr", "stuvwx"}
	wide := strings.Repeat("restart-", 5) + "all"
	return []v2Case{
		{"namespaced_first_selected", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"restart", "pause", "resume"}})},
		{"cluster_scoped_second_selected", v2Action(model.ResourceActionState{Target: cluster, Actions: []string{"restart", "pause", "resume"}, SelectedIdx: 1})},
		{"exact_fit_three_of_six", v2Action(model.ResourceActionState{Target: deploy, Actions: six[:3], SelectedIdx: 2})},
		{"wrap_four_of_six", v2Action(model.ResourceActionState{Target: deploy, Actions: six, SelectedIdx: 3})},
		{"wrap_seven_wide_name", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"abcdefg", "b", "c"}, SelectedIdx: 1})},
		{"odd_and_even_names", v2Action(model.ResourceActionState{Target: rollout, Actions: []string{"ab", "abc", "abcd", "abcde"}, SelectedIdx: 1})},
		{"many_actions", v2Action(model.ResourceActionState{Target: rollout, Actions: []string{"abort", "promote-full", "restart", "resume", "retry", "pause", "skip-current-step"}, SelectedIdx: 4})},
		{"filter_mixed_case_match", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"Restart", "Resume", "pause"}, Filter: "re"})},
		{"filter_odd_padding_match", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"ab", "abc", "abcd"}, SelectedIdx: 1, Filter: "ab"})},
		{"filter_whole_name", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"pause", "resume"}, SelectedIdx: 1, Filter: "resume"})},
		{"filter_not_prefix", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"pause", "resume"}, SelectedIdx: 1, Filter: "sum"})},
		{"filter_upper_case_no_match", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"pause", "resume"}, SelectedIdx: 1, Filter: "Res"})},
		{"filter_selected_minus_one", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"restart", "resume"}, SelectedIdx: -1, Filter: "re"})},
		{"filter_selected_past_end", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"restart", "resume"}, SelectedIdx: 2, Filter: "re"})},
		{"filter_lower_case_grows_name", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{v2CapA, "b"}, Filter: v2LowerA})},
		{"filter_lower_case_grows_prefix", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{v2CapA + "x", "b"}, Filter: v2LowerA})},
		{"filter_wide_runes", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"再起動", "pause"}, Filter: "再"})},
		{"filter_with_error", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"restart", "resume"}, SelectedIdx: 1, Filter: "res", Error: "forbidden"})},
		{"error_one_char", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"restart"}, Error: "x"})},
		{"error_long", v2Action(model.ResourceActionState{Target: cluster, Actions: []string{"restart", "pause"}, Error: v2LongError})},
		{"no_actions", v2Action(model.ResourceActionState{Target: deploy})},
		{"one_action_wider_than_modal", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{wide}})},
		{"two_actions_wider_than_modal", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{wide, wide + "x"}, SelectedIdx: 1})},
		{"empty_target", v2Action(model.ResourceActionState{Actions: []string{"x"}})},
	}
}

func v2RenderAction(m *Model) string { return m.renderResourceActionModal() }

func TestChar_V2_ResourceActionModal(t *testing.T) {
	v2PinTheme(t)
	compareWithGolden(t, "char_v2_resource_action", v2Frames(v2ActionCases(), v2Sizes, v2RenderAction))
}

func TestChar_V2_ResourceActionModal_NilStateIsEmpty(t *testing.T) {
	v2PinTheme(t)
	m := v2Model(80, 24)
	if got := m.renderResourceActionModal(); got != "" {
		t.Fatalf("want empty string without ResourceAction state, got %q", got)
	}
}

func v2InfoCases() []v2Case {
	deploy := v2Deploy()
	return []v2Case{
		{"no_error", v2Action(model.ResourceActionState{Target: deploy})},
		{"no_actions_sentinel", v2Action(model.ResourceActionState{Target: deploy, Error: "No actions available for this resource"})},
		{"sentinel_with_dot", v2Action(model.ResourceActionState{Target: deploy, Error: "No actions available for this resource."})},
		{"error_one_char", v2Action(model.ResourceActionState{Target: deploy, Error: "x"})},
		{"error_short", v2Action(model.ResourceActionState{Target: deploy, Error: "permission denied"})},
		{"error_at_min_width", v2Action(model.ResourceActionState{Target: deploy, Error: strings.Repeat("e", 26)})},
		{"error_one_past_min_width", v2Action(model.ResourceActionState{Target: deploy, Error: strings.Repeat("e", 27)})},
		{"error_long", v2Action(model.ResourceActionState{Target: deploy, Actions: []string{"restart"}, Error: v2LongError})},
	}
}

func v2RenderInfo(m *Model) string { return m.renderResourceActionInfoModal() }

// v2InfoSizes: the info modal does not read the terminal size.
var v2InfoSizes = []v2Size{{80, 24}, {10, 24}}

func TestChar_V2_ResourceActionInfoModal(t *testing.T) {
	v2PinTheme(t)
	compareWithGolden(t, "char_v2_resource_action_info", v2Frames(v2InfoCases(), v2InfoSizes, v2RenderInfo))
}

func TestChar_V2_ResourceActionInfoModal_NilStateIsEmpty(t *testing.T) {
	v2PinTheme(t)
	m := v2Model(80, 24)
	if got := m.renderResourceActionInfoModal(); got != "" {
		t.Fatalf("want empty string without ResourceAction state, got %q", got)
	}
}

// TestChar_V2_ModalWidths renders the first 2 action cases at the edges of
// the width rule.
func TestChar_V2_ModalWidths(t *testing.T) {
	v2PinTheme(t)
	compareWithGolden(t, "char_v2_widths", v2Frames(v2ActionCases()[:2], v2WidthSizes, v2RenderAction))
}

func TestChar_V2_DistinctPalette(t *testing.T) {
	v2PinTheme(t)
	applyTheme(v2DistinctPalette())
	var b strings.Builder
	b.WriteString(v2Frames(v2ActionCases(), v2Sizes[:1], v2RenderAction))
	b.WriteString(v2Frames(v2InfoCases(), v2Sizes[:1], v2RenderInfo))
	compareWithGolden(t, "char_v2_distinct_palette", b.String())
}

// TestChar_V2_RenderersLeaveModelAlone checks that the renderers read the
// model and leave it as it was: 2 renders give the same bytes, and the modal
// state (pointed-to values included) does not change.
func TestChar_V2_RenderersLeaveModelAlone(t *testing.T) {
	v2PinTheme(t)
	for _, c := range v2ActionCases() {
		v2LeavesModelAlone(t, c, v2RenderAction)
	}
	for _, c := range v2InfoCases() {
		v2LeavesModelAlone(t, c, v2RenderInfo)
	}
}

func v2State(t *testing.T, m *Model) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Modals    model.ModalState
		Terminal  model.TerminalState
		Mode      model.Mode
		FilterSeq int
	}{m.state.Modals, m.state.Terminal, m.state.Mode, m.state.Modals.ResourceAction.FilterSeq})
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	return string(b)
}

func v2LeavesModelAlone(t *testing.T, c v2Case, render func(m *Model) string) {
	t.Helper()
	m := v2Model(80, 24)
	c.setup(m)
	before := v2State(t, m)
	first, second := render(m), render(m)
	if first != second {
		t.Errorf("%s: 2 renders differ", c.name)
	}
	if after := v2State(t, m); before != after {
		t.Errorf("%s: state changed:\nbefore %s\nafter  %s", c.name, before, after)
	}
}

// TestChar_V2_SameNameResourcesKeepNamespace covers 2 resources named web in
// team-a and team-b (ADR-0004): the subject shows each one's namespace, and
// each model keeps its own target.
func TestChar_V2_SameNameResourcesKeepNamespace(t *testing.T) {
	v2PinTheme(t)
	actions := []string{"restart", "pause"}
	ma, mb := v2Model(80, 24), v2Model(80, 24)
	v2Action(model.ResourceActionState{Target: v2Target("Deployment", "team-a", "web"), Actions: actions})(ma)
	v2Action(model.ResourceActionState{Target: v2Target("Deployment", "team-b", "web"), Actions: actions})(mb)
	outA, outB := stripANSI(ma.renderResourceActionModal()), stripANSI(mb.renderResourceActionModal())
	if !strings.Contains(outA, "Deployment/team-a/web") || strings.Contains(outA, "team-b") {
		t.Errorf("want only the team-a subject, got:\n%s", outA)
	}
	if !strings.Contains(outB, "Deployment/team-b/web") || strings.Contains(outB, "team-a") {
		t.Errorf("want only the team-b subject, got:\n%s", outB)
	}
	if got := ma.state.Modals.ResourceAction.Target.Namespace; got != "team-a" {
		t.Errorf("team-a model now has namespace %q", got)
	}
	if got := mb.state.Modals.ResourceAction.Target.Namespace; got != "team-b" {
		t.Errorf("team-b model now has namespace %q", got)
	}
}
