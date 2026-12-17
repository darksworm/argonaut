package main

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

// v5Size is one terminal size.
type v5Size struct{ cols, rows int }

// v5Case is one model setup.
type v5Case struct {
	name  string
	setup func(m *Model)
}

// v5Sizes are the standard sizes of the slice, plus one terminal under 20
// columns.
var v5Sizes = []v5Size{{80, 24}, {100, 30}, {40, 24}, {16, 24}}

// v5When is a fixed timestamp for the structured error. It is in UTC, so the
// formatted time does not depend on the local zone.
var v5When = time.Date(2026, 12, 17, 3, 4, 5, 0, time.UTC)

// v5PinTheme renders with the real default palette whatever ran before:
// other tests call applyTheme, and the package starts with basic colors.
func v5PinTheme(t *testing.T) {
	t.Helper()
	withRealPalette(t)
	t.Cleanup(v5SaveGlobals())
	applyTheme(theme.Default())
	appVersion = "dev"
}

// v5SaveGlobals saves every global that applyTheme writes, and appVersion,
// and returns the function that puts them back.
func v5SaveGlobals() func() {
	colors, styles := v5ThemeColors(), v5ThemeStyles()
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

func v5ThemeColors() []*color.Color {
	return []*color.Color{
		&magentaBright, &yellowBright, &dimColor, &syncedColor, &outOfSyncColor,
		&progressColor, &unknownColor, &cyanBright, &whiteBright, &redColor,
		&helpTitleColor, &helpSectionColor, &helpHighlightColor, &helpTextColor,
		&helpDimColor, &helpUrlColor, &mutedBG, &textOnSelected, &textOnCursorSelected,
		&keycapBG, &neutralBG, &inactiveBG, &tableBorderColor, &tableSelectedFG,
		&tableSelectedBG, &textOnAccent, &textOnInfo, &textOnDanger,
	}
}

func v5ThemeStyles() []*lipgloss.Style {
	return []*lipgloss.Style{
		&contentBorderStyle, &headerStyle, &selectedStyle, &statusStyle,
		&cursorOnSelectedStyle, &refreshFlashStyle,
	}
}

// v5UTC makes time.Unix format in UTC for the rest of the test.
func v5UTC(t *testing.T) {
	t.Helper()
	old := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = old })
}

// v5Model is a ready model at a size, with a server and a context name, so
// the banner shows its context block. No apps: no golden shows the apps list.
func v5Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Navigation.View = model.ViewApps
	m.state.Modals = model.ModalState{}
	m.state.Diff = nil
	m.state.Server = &model.Server{BaseURL: "https://argocd.example.com"}
	m.currentContextName = "prod"
	return m
}

func v5NoServer(m *Model) {
	m.state.Server = nil
	m.currentContextName = ""
}

// v5Text prints a rendered string: the stripped text with each line between
// bars (trailing spaces stay visible), then the raw text quoted.
func v5Text(b *strings.Builder, raw string) {
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(b, "|%s|\n", line)
	}
	fmt.Fprintf(b, "raw: %q\n", raw)
}

// v5Frames renders each case at each size with render.
func v5Frames(cases []v5Case, sizes []v5Size, render func(m *Model) string) string {
	var b strings.Builder
	for _, c := range cases {
		for _, size := range sizes {
			m := v5Model(size.cols, size.rows)
			c.setup(m)
			fmt.Fprintf(&b, "=== %s @ %dx%d\n", c.name, size.cols, size.rows)
			v5Text(&b, render(m))
		}
	}
	return b.String()
}

// v5Screen is one renderer, the sizes it is shown at, and the golden
// prefix of its cases.
type v5Screen struct {
	prefix string
	sizes  []v5Size
	render func(m *Model) string
}

// v5CheckCases renders each case into its own golden, char_v5_<prefix>_<case>.
func v5CheckCases(t *testing.T, screen v5Screen, cases []v5Case) {
	t.Helper()
	for _, c := range cases {
		got := v5Frames([]v5Case{c}, screen.sizes, screen.render)
		compareWithGolden(t, "char_v5_"+screen.prefix+"_"+c.name, got)
	}
}

func TestChar_V5_AuthRequired_Frames(t *testing.T) {
	v5PinTheme(t)
	cases := []v5Case{
		{"server", func(m *Model) {}},
		{"no_server", v5NoServer},
		{"server_without_context_name", func(m *Model) { m.currentContextName = "" }},
		// The server line is hidden when the URL equals the placeholder dash.
		{"server_url_is_dash", func(m *Model) { m.state.Server.BaseURL = "—" }},
		{"server_url_empty", func(m *Model) { m.state.Server.BaseURL = "" }},
	}
	v5CheckCases(t, v5Screen{"auth", v5Sizes, func(m *Model) string { return m.renderAuthRequiredView() }}, cases)
}

func v5DiffLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("Line-%02d %s", i+1, []string{"+ added", "- removed", "  same"}[i%3])
	}
	return lines
}

func v5Diff(offset int, query string, n int) func(m *Model) {
	return func(m *Model) {
		m.state.Diff = &model.DiffState{
			Title:       "Diff: demo/web",
			Content:     v5DiffLines(n),
			Offset:      offset,
			SearchQuery: query,
		}
	}
}

// v5DiffRender renders the diff view and prints the offset it leaves behind:
// renderDiffView clamps m.state.Diff.Offset in place.
func v5DiffRender(m *Model) string {
	out := m.renderDiffView()
	if m.state.Diff == nil {
		return out + "\n[diff nil]"
	}
	return out + fmt.Sprintf("\n[offset after: %d]", m.state.Diff.Offset)
}

func v5DiffCases() []v5Case {
	return []v5Case{
		{"nil", func(m *Model) {}},
		{"top", v5Diff(0, "", 40)},
		{"middle", v5Diff(7, "", 40)},
		{"negative_offset", v5Diff(-5, "", 40)},
		{"offset_past_end", v5Diff(999, "", 40)},
		{"short_content", v5Diff(3, "", 2)},
		{"empty_content", v5Diff(0, "", 0)},
		{"query_mixed_case", v5Diff(0, "  ReMoVeD ", 40)},
		{"query_spaces_only", v5Diff(2, "   ", 40)},
		{"query_no_match", v5Diff(4, "nothing", 40)},
		// Only a lower-cased compare finds "Line-1x" for "line-1".
		{"query_lower_case_finds_upper", v5Diff(0, "line-1", 40)},
		{"query_offset_clamped", v5Diff(50, "added", 40)},
	}
}

func TestChar_V5_DiffView_Frames(t *testing.T) {
	v5PinTheme(t)
	v5CheckCases(t, v5Screen{"diff", v5Sizes, v5DiffRender}, v5DiffCases())
}

// Rows small enough that the viewport height hits its floor of 3 rows, and
// the rows just above it.
func TestChar_V5_DiffView_ShortTerminal(t *testing.T) {
	v5PinTheme(t)
	sizes := []v5Size{{60, 4}, {60, 7}, {60, 8}, {60, 9}}
	cases := []v5Case{
		{"top", v5Diff(0, "", 12)},
		{"offset_past_end", v5Diff(99, "", 12)},
	}
	compareWithGolden(t, "char_v5_diff_short_terminal", v5Frames(cases, sizes, v5DiffRender))
}

func TestChar_V5_DiffView_OffsetClamp(t *testing.T) {
	v5PinTheme(t)
	tests := []struct {
		name          string
		rows, n, from int
		query         string
		want          int
	}{
		{"negative to zero", 24, 40, -3, "", 0},
		{"in range kept", 24, 40, 10, "", 10},
		{"last page kept", 24, 40, 21, "", 21},
		{"past last page", 24, 40, 22, "", 21},
		{"content shorter than page", 24, 5, 2, "", 0},
		{"floor height of 3", 4, 10, 99, "", 7},
		{"filtered lines count", 24, 40, 30, "added", 0},
		{"filtered past end", 10, 40, 30, "added", 9},
	}
	for _, tc := range tests {
		m := v5Model(80, tc.rows)
		v5Diff(tc.from, tc.query, tc.n)(m)
		m.renderDiffView()
		if got := m.state.Diff.Offset; got != tc.want {
			t.Errorf("%s: offset after render = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// v5ReadLogs runs readLogContent with ARGONAUT_LOG_FILE set to path ("" means
// unset) and replaces dir in the result, so the golden holds no temp path.
func v5ReadLogs(t *testing.T, path, dir string) string {
	t.Helper()
	if path == "" {
		t.Setenv("ARGONAUT_LOG_FILE", "")
		os.Unsetenv("ARGONAUT_LOG_FILE")
	} else {
		t.Setenv("ARGONAUT_LOG_FILE", path)
	}
	out := v5Model(80, 24).readLogContent()
	if dir != "" {
		out = strings.ReplaceAll(out, dir, "<TMPDIR>")
	}
	return out
}

func v5WriteLog(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestChar_V5_ReadLogContent(t *testing.T) {
	v5PinTheme(t)
	dir := t.TempDir()
	content := strings.Join([]string{
		"2026-12-17T03:04:05+01:00 INFO app: started component=api",
		"",
		"   ",
		"2026-12-17T03:04:06+01:00 WARN sync: slow response took=5s",
		"03:04:07 ERRO watch: stream closed err=\"EOF\"",
		"plain text line",
		"",
	}, "\n")
	cases := []struct{ name, path string }{
		{"unset", ""},
		{"spaces_only", "   "},
		{"missing_file", filepath.Join(dir, "missing.log")},
		{"directory", dir},
		{"empty_file", v5WriteLog(t, filepath.Join(dir, "empty.log"), "")},
		{"newline_only", v5WriteLog(t, filepath.Join(dir, "newline.log"), "\n")},
		{"content", v5WriteLog(t, filepath.Join(dir, "app.log"), content)},
	}
	var b strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&b, "=== %s\n", c.name)
		v5Text(&b, v5ReadLogs(t, c.path, dir))
	}
	compareWithGolden(t, "char_v5_logs", b.String())
}

// The read error names the file; the golden replaces the temp dir, so check
// the full path here too.
func TestChar_V5_ReadLogContent_ErrorNamesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.log")
	got := v5ReadLogs(t, path, "")
	want := "ArgoCD Application Logs\n\nError reading log file: open " + path + ": no such file or directory\n\nPress q to return to main view."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// Each non-blank line goes through HighlightLogLine; blank lines stay as they are.
func TestChar_V5_ReadLogContent_HighlightsEachLine(t *testing.T) {
	v5PinTheme(t)
	lines := []string{"2026-12-17T03:04:05Z INFO a: b", "  ", "", "x DEBUG y"}
	path := v5WriteLog(t, filepath.Join(t.TempDir(), "a.log"), strings.Join(lines, "\n"))
	got := v5ReadLogs(t, path, "")
	want := "ArgoCD Application Logs\n\nPress q to return to main view.\n\n--- Log Content ---\n\n" +
		HighlightLogLine(lines[0]) + "\n  \n\n" + HighlightLogLine(lines[3])
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func v5Structured(e apperrors.ArgonautError) func(m *Model) {
	return func(m *Model) {
		m.state.ErrorState = &model.ErrorState{Current: &e}
	}
}

func v5Legacy(e model.ApiError) func(m *Model) {
	return func(m *Model) {
		m.state.CurrentError = &e
	}
}

func v5StructuredCases() []v5Case {
	full := apperrors.ArgonautError{
		Category:   apperrors.ErrorAPI,
		Code:       "E42",
		Message:    "Request failed",
		UserAction: "Check the server and retry",
		Cause:      errors.New("dial tcp 10.0.0.1:443: connection refused"),
		Context:    map[string]interface{}{"namespace": "argocd"},
		Timestamp:  v5When,
	}
	withCtx := func(key string, value interface{}, msg string) apperrors.ArgonautError {
		return apperrors.ArgonautError{Category: apperrors.ErrorNetwork, Message: msg, Timestamp: v5When,
			Context: map[string]interface{}{key: value}}
	}
	return []v5Case{
		{"full", v5Structured(full)},
		{"minimal", v5Structured(apperrors.ArgonautError{Message: "Something broke"})},
		{"category_double_underscore", v5Structured(apperrors.ArgonautError{Category: "auth__token_expired", Message: "m", Timestamp: v5When})},
		{"ctx_timeout_in_message", v5Structured(withCtx("timeout", "30s", "Request timed out after 30s"))},
		{"ctx_timeout_not_in_message", v5Structured(withCtx("timeout", "30s", "Request timed out"))},
		{"ctx_status_code", v5Structured(withCtx("statusCode", 503, "Service unavailable"))},
		{"ctx_url_only", v5Structured(withCtx("url", "https://argocd.example.com/api/v1/applications", "Not found"))},
		{"ctx_method_only", v5Structured(withCtx("method", "GET", "Not found"))},
		{"ctx_other_key", v5Structured(withCtx("operation", "sync", "Sync failed"))},
		{"also_legacy_set", func(m *Model) {
			v5Structured(full)(m)
			v5Legacy(model.ApiError{Message: "legacy must not show", StatusCode: 500, Timestamp: 1})(m)
		}},
	}
}

func TestChar_V5_ErrorView_Structured(t *testing.T) {
	v5PinTheme(t)
	v5UTC(t)
	v5CheckCases(t, v5Screen{"error", v5Sizes, func(m *Model) string { return m.renderErrorView() }}, v5StructuredCases())
}

func v5LegacyCases() []v5Case {
	full := model.ApiError{Message: "Internal error", StatusCode: 500, ErrorCode: 13, Details: "rpc error: code = Unknown", Timestamp: 1765940645}
	return []v5Case{
		{"legacy_full", v5Legacy(full)},
		{"legacy_minimal", v5Legacy(model.ApiError{Message: "Something broke"})},
		{"legacy_status_only", v5Legacy(model.ApiError{Message: "m", StatusCode: 404, Timestamp: 1765940645})},
		{"legacy_error_code_only", v5Legacy(model.ApiError{Message: "m", ErrorCode: 7, Timestamp: 1765940645})},
		{"legacy_with_empty_error_state", func(m *Model) {
			m.state.ErrorState = &model.ErrorState{}
			v5Legacy(full)(m)
		}},
		{"unknown", func(m *Model) {}},
		{"unknown_empty_error_state", func(m *Model) { m.state.ErrorState = &model.ErrorState{} }},
		{"unknown_no_server", v5NoServer},
	}
}

func TestChar_V5_ErrorView_Legacy(t *testing.T) {
	v5PinTheme(t)
	v5UTC(t)
	v5CheckCases(t, v5Screen{"error", v5Sizes, func(m *Model) string { return m.renderErrorView() }}, v5LegacyCases())
}

// The context lines come from a map, so their order changes from run to run.
// Check the set of lines, not their order.
func TestChar_V5_ErrorView_ContextKeys(t *testing.T) {
	v5PinTheme(t)
	e := apperrors.ArgonautError{
		Category: apperrors.ErrorAPI,
		Message:  "Request timed out after 5s",
		Context: map[string]interface{}{
			"statusCode": 504, "url": "https://x/api", "method": "POST",
			"timeout": "5s", "app": "web", "attempt": 3, "zone": "eu",
		},
		Timestamp: v5When,
	}
	want := []string{"HTTP Status: 504", "app: web", "attempt: 3", "zone: eu"}
	for i := 0; i < 20; i++ {
		m := v5Model(200, 60)
		v5Structured(e)(m)
		if got := v5ContextLines(t, m.renderErrorView()); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("context lines = %q, want %q", got, want)
		}
	}
}

// v5ContextLines returns the sorted, trimmed lines between "Context:" and
// "Time:".
func v5ContextLines(t *testing.T, out string) []string {
	t.Helper()
	plain := stripANSI(out)
	end := strings.Index(plain, "Time:")
	start := strings.LastIndex(plain[:max(0, end)], "Context:")
	if start < 0 || end < start {
		t.Fatalf("no context section in:\n%s", plain)
	}
	var lines []string
	for _, line := range strings.Split(plain[start+len("Context:"):end], "\n") {
		if line = strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "│")); line != "" {
			lines = append(lines, line)
		}
	}
	sort.Strings(lines)
	return lines
}

func TestChar_V5_ConnectionError_Frames(t *testing.T) {
	v5PinTheme(t)
	cases := []v5Case{{"server", func(m *Model) {}}, {"no_server", v5NoServer}}
	v5CheckCases(t, v5Screen{"connection", v5Sizes, func(m *Model) string { return m.renderConnectionErrorView() }}, cases)
}

func TestChar_V5_CoreDetected_Frames(t *testing.T) {
	v5PinTheme(t)
	cases := []v5Case{{"server", func(m *Model) {}}, {"no_server", v5NoServer}}
	v5CheckCases(t, v5Screen{"core", v5Sizes, func(m *Model) string { return m.renderCoreDetectedView() }}, cases)
}

// The renderers other than the diff view leave the model alone, and give the
// same text twice.
func TestChar_V5_RenderersLeaveModelAlone(t *testing.T) {
	v5PinTheme(t)
	v5UTC(t)
	renderers := map[string]func(m *Model) string{
		"auth":       func(m *Model) string { return m.renderAuthRequiredView() },
		"error":      func(m *Model) string { return m.renderErrorView() },
		"connection": func(m *Model) string { return m.renderConnectionErrorView() },
		"core":       func(m *Model) string { return m.renderCoreDetectedView() },
	}
	for name, render := range renderers {
		m := v5Model(80, 24)
		v5Legacy(model.ApiError{Message: "m", StatusCode: 500, Timestamp: 1})(m)
		before := fmt.Sprintf("%+v", m.state.UI)
		first, second := render(m), render(m)
		if first != second {
			t.Errorf("%s: two renders differ", name)
		}
		if after := fmt.Sprintf("%+v", m.state.UI); after != before {
			t.Errorf("%s: state.UI changed: %s -> %s", name, before, after)
		}
	}
}

// v5DistinctPalette gives every palette slot its own colour. In the default
// palette warning equals progress and dim equals unknown, so a swap between
// those globals would not show in the other goldens.
func v5DistinctPalette() theme.Palette {
	c := func(n int) color.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", 14*n, 255-12*n, 7*n)) }
	return theme.NewPalette(
		c(1), c(2), c(3),
		c(4), c(5), c(6), c(7),
		c(8), c(9), c(10),
		c(11), c(12), c(13), c(14),
		c(15), c(16), c(17),
	)
}

func TestChar_V5_DistinctPalette(t *testing.T) {
	v5PinTheme(t)
	v5UTC(t)
	applyTheme(v5DistinctPalette())
	sizes := []v5Size{{80, 24}}
	errorView := func(m *Model) string { return m.renderErrorView() }
	var b strings.Builder
	b.WriteString(v5Frames([]v5Case{{"auth", func(m *Model) {}}}, sizes, func(m *Model) string { return m.renderAuthRequiredView() }))
	b.WriteString(v5Frames([]v5Case{{"diff", v5Diff(7, "", 40)}, {"diff_nil", func(m *Model) {}}}, sizes, v5DiffRender))
	b.WriteString(v5Frames(v5StructuredCases(), sizes, errorView))
	b.WriteString(v5Frames(v5LegacyCases(), sizes, errorView))
	b.WriteString(v5Frames([]v5Case{{"connection", func(m *Model) {}}}, sizes, func(m *Model) string { return m.renderConnectionErrorView() }))
	b.WriteString(v5Frames([]v5Case{{"core", func(m *Model) {}}}, sizes, func(m *Model) string { return m.renderCoreDetectedView() }))
	path := v5WriteLog(t, filepath.Join(t.TempDir(), "app.log"), "2026-12-17T03:04:05Z INFO app: started component=api\n  \nplain")
	b.WriteString("=== logs\n")
	v5Text(&b, v5ReadLogs(t, path, ""))
	compareWithGolden(t, "char_v5_distinct_palette", b.String())
}
