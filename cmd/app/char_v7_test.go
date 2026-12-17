package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

// v7Case is one input string for a target.
type v7Case struct{ name, in string }

// v7Render runs fn over the cases and writes the input, the raw output and
// the stripped output of each, so a golden shows styles and text.
func v7Render(cases []v7Case, fn func(string) string) string {
	var b strings.Builder
	for _, c := range cases {
		out := fn(c.in)
		fmt.Fprintf(&b, "--- %s\nin:  %q\nout: %q\ntxt: %q\n", c.name, c.in, out, stripANSI(out))
	}
	return b.String()
}

// v7HighlightCases cover the prefix steps (timestamp, time, level), every
// level word, the key=value forms, components and plain words.
func v7HighlightCases() []v7Case {
	return []v7Case{
		{"empty", ""},
		{"spaces", "   "},
		{"tab_only", "\t"},
		{"newline_only", "\n"},
		{"one_part", "hello"},
		{"two_parts", "hello world"},
		{"two_parts_wide_spaces", "  hello    world  "},
		{"three_plain", "alpha beta gamma"},
		{"iso_info", "2024-01-15T10:30:45Z INFO server started on port=8080"},
		{"date_time_warn", "2024/01/15 10:30:45 WARN disk almost full"},
		{"date_t_time", "2024/01/15T10:30:45 controller reconcile done"},
		{"date_slash_suffix", "2024/01/15x 10:30:45 x y"},
		{"time_first_twice", "10:30:45 10:30:45 ERROR boom now"},
		{"time_frac_debug", "10:30:45.123 debug cache warmed"},
		{"time_then_time_frac", "2024-01-15 10:30:45.5 INFO a b"},
		{"level_only_prefix", "2024-01-15 10:30:45 INFO"},
		{"level_first", "INFO a b"},
		{"level_trace", "TRACE a b"},
		{"level_debug", "DEBUG a b"},
		{"level_info_lower", "info a b"},
		{"level_warn", "WARN a b"},
		{"level_warning_mixed", "Warning a b"},
		{"level_error", "ERROR a b"},
		{"level_fatal_lower", "fatal a b"},
		{"level_not_prefix", "a b INFO"},
		{"level_twice", "INFO ERROR x"},
		{"no_level_after_time", "10:30:45 notalevel x y"},
		{"kv_plain", "msg starting key=value other=2"},
		{"kv_quoted", "level=info msg=\"hello world\" count=3"},
		{"kv_single_quoted", "a b k='v w'"},
		{"kv_eq_first", "a b =x"},
		{"kv_double_eq", "a b a==b"},
		{"kv_empty_value", "a b k="},
		{"kv_many_quotes", "a b k=\"\"x\"\""},
		{"kv_only_eq", "a b ="},
		{"component_short", "x y a"},
		{"component_dotted", "x y pkg.sub_mod"},
		{"component_digits", "x y 12345"},
		{"component_dash", "x y foo-bar"},
		{"component_paren", "x y (paren)"},
		{"component_unicode", "x y über"},
		{"component_cjk", "x y 日本"},
		{"component_49", "x y " + strings.Repeat("a", 49)},
		{"component_50", "x y " + strings.Repeat("a", 50)},
		{"quoted_middle", "INFO \"quoted part with spaces\" end"},
		{"quoted_unterminated", "x y \"unterminated rest of line"},
		{"tab_inside", "a\tb c d"},
		{"trailing_space", "a b c "},
		{"ansi_input", "\x1b[31mred\x1b[0m a b"},
		{"utf8_split", "héllo wörld ñ"},
		{"realistic_klog", "I1217 06:05:14.815 1 controller.go:42] \"Synced\" app=\"argocd/web\" ns=team-a"},
	}
}

func TestChar_V7_HighlightLogLine(t *testing.T) {
	v5PinTheme(t)
	compareWithGolden(t, "char_v7_highlight", v7Render(v7HighlightCases(), HighlightLogLine))
}

func TestChar_V7_HighlightLogLine_DistinctPalette(t *testing.T) {
	v5PinTheme(t)
	applyTheme(v5DistinctPalette())
	compareWithGolden(t, "char_v7_highlight_distinct", v7Render(v7HighlightCases(), HighlightLogLine))
}

// TestChar_V7_HighlightLogLine_Verbatim pins the inputs that come back as
// they are: blank lines and lines with fewer than 3 parts.
func TestChar_V7_HighlightLogLine_Verbatim(t *testing.T) {
	v5PinTheme(t)
	for _, in := range []string{"", " ", "\t\n", "a", "a b", "  a   b  ", "a\tb c", "\"a b c\"", "a 'b c d'"} {
		if got := HighlightLogLine(in); got != in {
			t.Errorf("HighlightLogLine(%q) = %q, want the input", in, got)
		}
	}
}

type v7PartsCase struct {
	in   string
	want []string
}

func v7PartsCases() []v7PartsCase {
	return []v7PartsCase{
		{"", nil},
		{"   ", nil},
		{"a", []string{"a"}},
		{"a b", []string{"a", "b"}},
		{"  a   b  ", []string{"a", "b"}},
		{"a\tb c", []string{"a\tb", "c"}},
		{"a\nb c", []string{"a\nb", "c"}},
		{"\"a b\" c", []string{"\"a b\"", "c"}},
		{"'a b' c", []string{"'a b'", "c"}},
		{"a\"b c\"d e", []string{"a\"b c\"d", "e"}},
		{"\"a 'b c' d\" e", []string{"\"a 'b c' d\"", "e"}},
		{"'a \"b c\" d' e", []string{"'a \"b c\" d'", "e"}},
		{"x \"unterminated rest", []string{"x", "\"unterminated rest"}},
		{"x 'open", []string{"x", "'open"}},
		{"\"\" b", []string{"\"\"", "b"}},
		{"\"\"", []string{"\"\""}},
		{"k=\"v w\" z", []string{"k=\"v w\"", "z"}},
		{"\"a\"\"b c\"", []string{"\"a\"\"b c\""}},
		{"ü ñ", []string{"ü", "ñ"}},
		{"\x1b[31mred\x1b[0m x", []string{"\x1b[31mred\x1b[0m", "x"}},
	}
}

func TestChar_V7_ParseLogLineParts(t *testing.T) {
	for _, c := range v7PartsCases() {
		got, err := parseLogLineParts(c.in)
		if err != nil {
			t.Errorf("parseLogLineParts(%q) error %v", c.in, err)
		}
		if fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", c.want) {
			t.Errorf("parseLogLineParts(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

type v7BgCase struct {
	in   string
	want bool
}

func v7BgCases() []v7BgCase {
	return []v7BgCase{
		{"", false},
		{"plain text", false},
		{"\x1b[m", false},
		{"\x1b[;m", false},
		{"\x1b[0m", false},
		{"\x1b[1m", false},
		{"\x1b[4m", false},
		{"\x1b[31m", false},
		{"\x1b[39m", false},
		{"\x1b[49m", false},
		{"\x1b[40m", true},
		{"\x1b[44m", true},
		{"\x1b[47m", true},
		{"\x1b[48m", true},
		{"\x1b[04m", false},
		{"\x1b[400m", false},
		{"\x1b[99m", false},
		{"\x1b[100m", true},
		{"\x1b[107m", true},
		{"\x1b[108m", false},
		{"\x1b[010m", false},
		{"\x1b[1;44m", true},
		{"\x1b[48;5;2m", true},
		{"\x1b[48;2;1;2;3m", true},
		{"\x1b[38;5;44m", false},
		{"\x1b[38;5;100m", false},
		{"\x1b[38;2;158;206;106m", false},
		{"\x1b[38;2;40;41;42m", false},
		{"\x1b[38;2;48;48;48m", false},
		{"\x1b[38;5;48m", false},
		{"\x1b[38;48m", true},
		{"\x1b[38;7;44m", true},
		{"\x1b[38m", false},
		{"\x1b[38;5m", false},
		{"\x1b[38;2;1;2m", false},
		{"\x1b[38;5;1;44m", true},
		{"\x1b[38;5;1;2;45m", true},
		{"\x1b[38;2;1;2;3;44m", true},
		{"\x1b[38;2;1;2;3;4;44m", true},
		{"\x1b[38;5;1;48;5;2m", true},
		{"\x1b[38;2;1;2;3;38;5;44m", false},
		{"\x1b[31mx\x1b[42my", true},
		{"\x1b[42mx\x1b[31my", true},
		{"\x1b[31mx\x1b[0my\x1b[1mz", false},
		{"\x1b[2J\x1b[44", false},
		{"\x1b44m", false},
		{"[44m", false},
	}
}

func TestChar_V7_SegmentHasBgColor(t *testing.T) {
	for _, c := range v7BgCases() {
		if got := segmentHasBgColor(c.in); got != c.want {
			t.Errorf("segmentHasBgColor(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// v7DesaturateCases cover plain lines, fg-only and bg runs with and without
// a reset, both reset forms, empty segments and lines, and real lipgloss
// output.
func v7DesaturateCases() []v7Case {
	fg := lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Render("fg")
	bg := lipgloss.NewStyle().Background(lipgloss.Color("4")).Foreground(lipgloss.Color("15")).Render("bg")
	tc := lipgloss.NewStyle().Foreground(lipgloss.Color("#9ece6a")).Render("truecolor")
	return []v7Case{
		{"empty", ""},
		{"plain", "plain text"},
		{"plain_lines", "a\nb\n\nc"},
		{"trailing_newline", "a\n"},
		{"fg_reset0", "\x1b[31mred\x1b[0m"},
		{"fg_reset_short", "\x1b[31mred\x1b[m tail"},
		{"fg_no_reset", "\x1b[31mred"},
		{"bg_reset0", "\x1b[42mbg\x1b[0m tail"},
		{"bg_reset_short", "\x1b[42mbg\x1b[m tail"},
		{"bg_no_reset", "\x1b[42mbg no reset"},
		{"bg_then_fg", "\x1b[44mA\x1b[0m\x1b[31mB\x1b[0m C"},
		{"fg_then_bg", "\x1b[31mA\x1b[0m\x1b[44mB\x1b[0m"},
		{"double_reset", "\x1b[0m\x1b[0m"},
		{"only_reset", "\x1b[0m"},
		{"only_short_reset", "\x1b[m"},
		{"text_then_reset", "x\x1b[0m"},
		{"reset_then_text", "\x1b[0mx"},
		{"nested", "\x1b[44m\x1b[31mA\x1b[0m rest"},
		{"bg_attr_change", "\x1b[1;44mtext\x1b[22;49m rest"},
		{"bare_esc", "a\x1bb"},
		{"non_sgr_csi", "\x1b[2Jclear"},
		{"non_sgr_with_reset", "\x1b[2Ja\x1b[0mb"},
		{"truecolor_fg_blue_106", "\x1b[38;2;158;206;106mgreen\x1b[0m"},
		{"truecolor_bg", "\x1b[48;2;1;2;3mbg\x1b[0m x"},
		{"mixed_lines", "plain\n\x1b[31mred\x1b[0m\n\n\x1b[44mbg\x1b[0m"},
		{"carriage_return", "a\r\x1b[31mb\x1b[0m"},
		{"lipgloss_fg", fg + " and " + fg},
		{"lipgloss_bg", "x " + bg + " y"},
		{"lipgloss_truecolor", tc},
		{"lipgloss_mixed_lines", fg + "\n" + bg + "\n" + tc + bg},
		{"unicode", "\x1b[31mü\x1b[0mñ 日本"},
	}
}

func TestChar_V7_DesaturateANSI(t *testing.T) {
	v5PinTheme(t)
	compareWithGolden(t, "char_v7_desaturate", v7Render(v7DesaturateCases(), desaturateANSI))
}

func TestChar_V7_DesaturateANSI_DistinctPalette(t *testing.T) {
	v5PinTheme(t)
	applyTheme(v5DistinctPalette())
	compareWithGolden(t, "char_v7_desaturate_distinct", v7Render(v7DesaturateCases(), desaturateANSI))
}
