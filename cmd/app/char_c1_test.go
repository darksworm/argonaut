package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

// Characterization tests for slice C1 (input_components.go): validateCommand,
// renderCommandInputWithAutocomplete and renderEnhancedSearchBar. They pin
// what the functions do today, including behaviour that looks wrong.

// c1Palette pins the 4 color globals the command and search bars read, so raw
// goldens do not depend on which test applied a theme before this one.
func c1Palette(t *testing.T) {
	t.Helper()
	withRealPalette(t)
	saved := []color.Color{yellowBright, cyanBright, dimColor, outOfSyncColor}
	p := theme.Default()
	yellowBright, cyanBright, dimColor, outOfSyncColor = p.Warning, p.Info, p.Dim, p.Danger
	t.Cleanup(func() {
		yellowBright, cyanBright, dimColor, outOfSyncColor = saved[0], saved[1], saved[2], saved[3]
	})
}

// c1Model holds apps for every argument kind. The first and the last app are
// both named "web", in different app namespaces (ADR-0004).
func c1Model(cols, rows int) *Model {
	m := buildSyncTestModel(cols, rows)
	s := func(v string) *string { return &v }
	m.state.Apps = []model.App{
		{Name: "web", ClusterLabel: s("prod"), Namespace: s("team-a"), Project: s("alpha"), AppNamespace: s("argocd"), ApplicationSet: s("web-set")},
		{Name: "api", ClusterLabel: s("prod"), Namespace: s("team-b"), Project: s("beta")},
		{Name: "DB", ClusterLabel: s("staging"), Namespace: s("data"), Project: s("gamma"), ApplicationSet: s("DB-Set")},
		{Name: "orphan", Namespace: s("lost"), Project: s("delta")},
		{Name: "web", ClusterLabel: s("staging"), Namespace: s("team-c"), Project: s("alpha"), AppNamespace: s("team-ns")},
	}
	m.state.ContextNames = []string{"dev", "Prod-Ctx"}
	return m
}

func c1Scoped(m *Model) *Model {
	m.state.Selections.ScopeClusters = model.StringSetFromSlice([]string{"staging"})
	m.state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{"data"})
	return m
}

func TestChar_C1_ValidateCommand_Cases(t *testing.T) {
	firstTheme := theme.GetAvailableThemes()[0]
	cases := []struct {
		in   string
		want bool
	}{
		{"", true}, {" ", true}, {"\t \t", true},
		{"zzz", false}, {"zzz on", false}, {"event on", false}, {"Events on", true},
		// commands without an argument accept anything after them
		{"logs", true}, {"logs x", true}, {"LOGS x y", true}, {"q!", true}, {"..", true}, {"?", true},
		{"up extra", true}, {"help me", true}, {"upgrade", true},
		// unchecked arguments
		{"refresh", true}, {"refresh nosuchapp", true}, {"refresh! x", true}, {"ref web", true},
		{"context", true}, {"context anything", true}, {"ctx dev extra", true},
		// scope commands
		{"cluster", true}, {"cluster prod", true}, {"cls PROD", true}, {"clusters nope", false},
		{"ns team-a", true}, {"namespace TEAM-C", true}, {"ns lost", false}, {"ns nope", false},
		{"proj alpha", true}, {"project Delta", false}, {"projects beta x", true},
		{"appset web-set", true}, {"as db-set", true}, {"applicationsets nope", false},
		// app commands match by name only, in every app
		{"app web", true}, {"apps WEB", true}, {"sync db", true}, {"s api", true}, {"diff orphan", true},
		{"d nope", false}, {"rollback web", true}, {"rb x", false}, {"delete api", true}, {"rm nope", false},
		{"res web", true}, {"r nope", false}, {"application web", true},
		{"terminate web", true}, {"terminate now", false},
		// syncpolicy
		{"syncpolicy web", true}, {"syncpolicy argocd/web", true}, {"syncpolicy TEAM-NS/WEB", true},
		{"syncpolicy other/web", false}, {"syncpolicy /web", false}, {"syncpolicy nope", false},
		{"syncpolicy", true},
		// theme
		{"theme", true}, {"theme " + firstTheme, true}, {"themes " + strings.ToUpper(firstTheme), true}, {"theme nope", false},
		// sort
		{"sort", true}, {"sort name", false}, {"sort name asc", true}, {"sort NAME DESC", true},
		{"sort health desc", true}, {"sort sync asc", true}, {"sort nope asc", false}, {"sort name up", false},
		{"sort name asc x", false},
		// events
		{"events", false}, {"events on", true}, {"events off", true}, {"events OFF", true},
		{"events off always", true}, {"events on ALWAYS", true}, {"events off never", false},
		{"events maybe", false}, {"events on always x", false}, {"events maybe always", false},
		// delta-hint
		{"delta-hint", false}, {"delta-hint on", true}, {"delta-hint Off", true},
		{"delta-hint off x", false}, {"delta-hint maybe", false},
		// whitespace
		{"  cluster   prod  ", true}, {"cluster\tprod", true}, {"\tsort\tname\tasc", true},
	}
	m := c1Model(100, 30)
	for _, tc := range cases {
		if got := m.validateCommand(tc.in); got != tc.want {
			t.Errorf("validateCommand(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestChar_C1_ValidateCommand_Scoped(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"cluster prod", true}, // clusters ignore the scope
		{"ns data", true}, {"ns team-a", false}, {"ns team-c", true},
		{"proj gamma", true}, {"proj alpha", false}, {"proj beta", false},
		{"sync web", true}, {"sync api", true}, // app commands ignore the scope
		{"appset web-set", true},
	}
	m := c1Scoped(c1Model(100, 30))
	for _, tc := range cases {
		if got := m.validateCommand(tc.in); got != tc.want {
			t.Errorf("scoped validateCommand(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestChar_C1_ValidateCommand_NoApps(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	for _, in := range []string{"cluster prod", "ns a", "proj a", "appset a", "sync a", "syncpolicy a"} {
		if m.validateCommand(in) {
			t.Errorf("validateCommand(%q) with no apps = true, want false", in)
		}
	}
}

// c1ValidateMatrix lists every alias with argument variants for its kind.
func c1ValidateMatrix() []string {
	valid := map[string]string{
		"cluster": "prod", "namespace": "team-a", "project": "alpha", "app": "web",
		"appset": "web-set", "theme": theme.GetAvailableThemes()[0], "sort": "name asc",
		"events": "off", "on-off": "on", "argocd-context": "dev", "": "x",
	}
	var out []string
	for _, c := range buildSyncTestModel(80, 24).autocompleteEngine.GetAllCommands() {
		for _, alias := range c.Aliases {
			v := valid[c.ArgType]
			for _, word := range []string{alias, strings.ToUpper(alias)} {
				out = append(out, word, word+" ", word+" "+v, word+" "+strings.ToUpper(v),
					word+" nosuch", word+" "+v+" extra", word+" "+v+" always")
			}
		}
	}
	return out
}

func TestChar_C1_ValidateCommand_Matrix(t *testing.T) {
	var b strings.Builder
	for _, label := range []string{"unscoped", "scoped"} {
		m := c1Model(100, 30)
		if label == "scoped" {
			m = c1Scoped(m)
		}
		fmt.Fprintf(&b, "== %s\n", label)
		for _, in := range c1ValidateMatrix() {
			fmt.Fprintf(&b, "%q => %v\n", in, m.validateCommand(in))
		}
	}
	compareWithGolden(t, "char_c1_validate_matrix", b.String())
}

// c1InputCase is one call of renderCommandInputWithAutocomplete.
type c1InputCase struct {
	in      string
	invalid bool
	width   int
}

func c1InputCases() []c1InputCase {
	inputs := []string{
		"", "c", "cl", "cluster", "cluster ", "cluster  ", "cluster p", "cluster prod", "cluster PROD",
		"cluster prod ", "cluster nope", "cluster nope ", "cluster\tprod", "ns  team-a  extra  more", "ns team-a x ",
		"sy", "sync", "sync ", "sync web", "sync nope", "s web", "syncpolicy argocd/web", "logs", "logs x", "zzz",
		"zzz x", "ev", "eve", "events", "events ", "events  ", "events o", "events off", "events off ",
		"events off al", "events off always", "EVENTS ", "Ev", "sort ", "sort name", "sort name ", "sort  name ",
		"sort name asc", "sort name desc x", "theme ", "context ", "context d", "context dev", "delta-hint ",
		"delta-hint o", "q", "r", ":cl", ":", " ", " ev", "cluster\xc2\xa0prod",
	}
	var cases []c1InputCase
	for _, in := range inputs {
		cases = append(cases, c1InputCase{in, false, 80}, c1InputCase{in, true, 80})
	}
	// the invalid hint needs more than 20 free cells
	for _, w := range []int{0, 10, 24, 25, 26, 27, 40} {
		cases = append(cases, c1InputCase{"zz", true, w}, c1InputCase{"cluster nope", true, w})
	}
	cases = append(cases, c1InputCase{"cluster prod", false, 5})
	return cases
}

func c1RenderInput(m *Model, tc c1InputCase) string {
	m.inputComponents.SetCommandValue(tc.in)
	m.state.UI.CommandInvalid = tc.invalid
	return m.renderCommandInputWithAutocomplete(tc.width)
}

func c1InputTable(t *testing.T, plain bool) string {
	t.Helper()
	c1Palette(t)
	var b strings.Builder
	for _, label := range []string{"unscoped", "scoped"} {
		fmt.Fprintf(&b, "== %s\n", label)
		for _, tc := range c1InputCases() {
			m := c1Model(100, 30)
			if label == "scoped" {
				m = c1Scoped(m)
			}
			got := c1RenderInput(m, tc)
			if plain {
				got = stripANSI(got)
			}
			fmt.Fprintf(&b, "in=%q invalid=%v width=%d\n%q\n", tc.in, tc.invalid, tc.width, got)
		}
	}
	return b.String()
}

func TestChar_C1_CommandInput_Raw(t *testing.T) {
	compareWithGolden(t, "char_c1_command_input_raw", c1InputTable(t, false))
}

func TestChar_C1_CommandInput_Plain(t *testing.T) {
	compareWithGolden(t, "char_c1_command_input_plain", c1InputTable(t, true))
}

// A leading blank before "events", or a non-space blank after it, makes the
// hint slice past the suggestion's end: the command bar panics today.
// Pinned, not fixed.
func TestChar_C1_CommandInput_LeadingBlankEventsPanics(t *testing.T) {
	for _, in := range []string{" events", "\tevents", "      events", "events\xc2\xa0"} {
		got := func() (msg string) {
			defer func() {
				if r := recover(); r != nil {
					msg = fmt.Sprint(r)
				}
			}()
			c1RenderInput(c1Model(100, 30), c1InputCase{in, false, 80})
			return ""
		}()
		want := fmt.Sprintf("runtime error: slice bounds out of range [%d:6]", len(in))
		if got != want {
			t.Errorf("render %q: panic %q, want %q", in, got, want)
		}
	}
}

func TestChar_C1_CommandInput_PadsToWidth(t *testing.T) {
	m := c1Model(100, 30)
	for _, w := range []int{1, 2, 3, 6, 7, 10, 80} {
		got := stripANSI(c1RenderInput(m, c1InputCase{"logs", false, w}))
		want := "> logs"
		if len(want) < w {
			want += strings.Repeat(" ", w-len(want))
		}
		if got != want {
			t.Errorf("width %d: got %q, want %q", w, got, want)
		}
	}
}

// c1Bars renders the command bar (no suggestion, then a suggestion) and the
// search bar (empty, then typed) at one size.
func c1Bars(t *testing.T, cols, rows int, plain bool) (cmdBar, searchBar string) {
	t.Helper()
	c1Palette(t)
	conv := func(s string) string {
		if plain {
			return stripANSI(s)
		}
		return s
	}
	var cb, sb strings.Builder
	for _, in := range []string{"logs", "sy"} {
		m := c1Model(cols, rows)
		m.state.Mode = model.ModeCommand
		m.inputComponents.SetCommandValue(in)
		m.inputComponents.FocusCommandInput()
		fmt.Fprintf(&cb, "== %q\n%s\n", in, conv(m.renderEnhancedCommandBar()))
	}
	for _, in := range []string{"", "web"} {
		m := c1Model(cols, rows)
		m.state.Mode = model.ModeSearch
		m.inputComponents.SetSearchValue(in)
		m.inputComponents.FocusSearchInput()
		out := m.renderEnhancedSearchBar()
		fmt.Fprintf(&sb, "== %q inputWidth=%d\n%s\n", in, m.inputComponents.searchInput.Width(), conv(out))
	}
	return cb.String(), sb.String()
}

func TestChar_C1_Bars_Goldens(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {40, 24}, {16, 24}} {
		for _, kind := range []string{"raw", "plain"} {
			name := fmt.Sprintf("%dx%d_%s", size[0], size[1], kind)
			t.Run(name, func(t *testing.T) {
				cmdBar, searchBar := c1Bars(t, size[0], size[1], kind == "plain")
				compareWithGolden(t, "char_c1_command_bar_"+name, cmdBar)
				compareWithGolden(t, "char_c1_search_bar_"+name, searchBar)
			})
		}
	}
}

func TestChar_C1_SearchBar_OtherModesRenderNothing(t *testing.T) {
	for _, mode := range []model.Mode{model.ModeNormal, model.ModeCommand, model.ModeDiff} {
		m := c1Model(80, 24)
		m.state.Mode = mode
		if got := m.renderEnhancedSearchBar(); got != "" {
			t.Errorf("mode %v: got %q, want empty", mode, got)
		}
		if w := m.inputComponents.searchInput.Width(); w != 50 {
			t.Errorf("mode %v: input width %d changed, want 50", mode, w)
		}
	}
}

func TestChar_C1_SearchBar_InputWidth(t *testing.T) {
	// label "Search" (6) + space: input = cols-2-4-7, at least 5
	want := map[int]int{0: 5, 3: 5, 10: 5, 16: 5, 17: 5, 18: 5, 19: 6, 20: 7, 40: 27, 80: 67, 100: 87}
	for cols, w := range want {
		m := c1Model(cols, 24)
		m.state.Mode = model.ModeSearch
		out := m.renderEnhancedSearchBar()
		if got := m.inputComponents.searchInput.Width(); got != w {
			t.Errorf("cols %d: input width %d, want %d", cols, got, w)
		}
		// under 21 columns the placeholder wraps inside the border
		wantLines := map[int]int{10: 6, 16: 4, 17: 4, 18: 4, 19: 4, 20: 4}[cols]
		if wantLines == 0 {
			wantLines = 3
		}
		if lines := strings.Split(stripANSI(out), "\n"); len(lines) != wantLines {
			t.Errorf("cols %d: %d lines, want %d:\n%s", cols, len(lines), wantLines, out)
		}
		// a second render keeps the width
		m.renderEnhancedSearchBar()
		if got := m.inputComponents.searchInput.Width(); got != w {
			t.Errorf("cols %d: second render width %d, want %d", cols, got, w)
		}
	}
}
