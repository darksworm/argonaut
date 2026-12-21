package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

// m4FakeUpdateService stands in for the self-update service: it records
// each DownloadAndReplace call and never downloads anything.
type m4FakeUpdateService struct {
	name  string
	err   error
	calls []string
}

func (f *m4FakeUpdateService) CheckForUpdates(string) (*model.UpdateInfo, error) {
	panic("m4: CheckForUpdates is not part of these scenarios")
}

func (f *m4FakeUpdateService) DetectInstallMethod() model.InstallMethod {
	panic("m4: DetectInstallMethod is not part of these scenarios")
}

func (f *m4FakeUpdateService) DownloadAndReplace(info *model.UpdateInfo) error {
	f.calls = append(f.calls, fmt.Sprintf("%s -> %s via %s", info.CurrentVersion, info.LatestVersion, info.InstallMethod))
	return f.err
}

func (f *m4FakeUpdateService) RestartApplication() error {
	panic("m4: RestartApplication is not part of these scenarios")
}

// m4Info is an update from v1.0.0 to v2.0.0 for an install method.
func m4Info(method model.InstallMethod) *model.UpdateInfo {
	return &model.UpdateInfo{Available: true, CurrentVersion: "v1.0.0", LatestVersion: "v2.0.0", InstallMethod: method}
}

// m4Model is a fresh model in the upgrade modal with a fake update service.
func m4Model(info *model.UpdateInfo, svc *m4FakeUpdateService) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Mode = model.ModeUpgrade
	m.state.UI.UpdateInfo = info
	m.updateService = svc
	return m
}

// m4LogBuffer holds what the default logger wrote during a test.
type m4LogBuffer struct {
	buf bytes.Buffer
}

// m4Logs sends the default logger to a buffer at debug level until the
// test ends, so the transcripts pin the log calls too.
func m4Logs(t *testing.T) *m4LogBuffer {
	t.Helper()
	logs := &m4LogBuffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(&logs.buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return logs
}

// take returns the log lines of the components upgrade and changelog
// since the last call, indented, and empties the buffer.
func (l *m4LogBuffer) take() string {
	var out []string
	for _, line := range strings.Split(l.buf.String(), "\n") {
		if strings.Contains(line, "component=upgrade") || strings.Contains(line, "component=changelog") {
			out = append(out, line)
		}
	}
	l.buf.Reset()
	if len(out) == 0 {
		return "logs: none\n"
	}
	return "logs:\n" + charIndent(strings.Join(out, "\n"))
}

// m4KeyStep calls handleUpgradeModeKeys with a key and returns a transcript
// block; it runs the returned command against the fake service.
func m4KeyStep(t *testing.T, m *Model, key string) string {
	t.Helper()
	r := charStepResult{head: fmt.Sprintf("== key %q\n", key), before: charDump(m), m: m}
	r.next, r.cmd = m.handleUpgradeModeKeys(charKey(key))
	return charBlock(t, r, charCmd(t, r.cmd, true))
}

// m4UpgradeStep builds the executeUpgrade command, runs it and returns a
// transcript block with the state diff and the message.
func m4UpgradeStep(t *testing.T, m *Model, head string) string {
	t.Helper()
	r := charStepResult{head: "== " + head + "\n", before: charDump(m), m: m, next: m}
	r.cmd = m.executeUpgrade()
	return charBlock(t, r, charCmd(t, r.cmd, true))
}

var m4UpgradeKeys = []string{"esc", "q", "left", "h", "right", "l", "enter", "y", "n", "x", "up"}

func TestChar_M4_UpgradeModeKeys(t *testing.T) {
	logs := m4Logs(t)
	var b strings.Builder
	for _, selected := range []int{0, 1, 2} {
		for _, key := range m4UpgradeKeys {
			svc := &m4FakeUpdateService{name: "fake"}
			m := m4Model(m4Info(model.InstallMethodManual), svc)
			m.state.Modals.UpgradeSelected = selected
			fmt.Fprintf(&b, "### selected=%d\n", selected)
			b.WriteString(m4KeyStep(t, m, key))
			b.WriteString(logs.take())
		}
	}
	compareWithGolden(t, "char_m4_upgrade_mode_keys", b.String())
}

// The model goes back to normal mode, or starts the upgrade, as a user
// moves between the buttons and presses enter.
func TestChar_M4_UpgradeModeKeySequences(t *testing.T) {
	logs := m4Logs(t)
	var b strings.Builder
	for _, keys := range [][]string{{"right", "enter"}, {"l", "h", "enter"}, {"right", "right", "left", "enter"}} {
		svc := &m4FakeUpdateService{name: "fake", err: errors.New("disk full")}
		m := m4Model(m4Info(model.InstallMethodAUR), svc)
		fmt.Fprintf(&b, "### keys %q\n", keys)
		for _, key := range keys {
			b.WriteString(m4KeyStep(t, m, key))
		}
		b.WriteString(logs.take())
	}
	compareWithGolden(t, "char_m4_upgrade_mode_key_sequences", b.String())
}

func TestChar_M4_ExecuteUpgrade(t *testing.T) {
	logs := m4Logs(t)
	methods := []model.InstallMethod{model.InstallMethodBrew, model.InstallMethodAUR, model.InstallMethodDocker,
		model.InstallMethodManual, model.InstallMethodUnknown, ""}
	var b strings.Builder
	for _, method := range methods {
		for _, failure := range []error{nil, errors.New("permission denied")} {
			svc := &m4FakeUpdateService{name: "fake", err: failure}
			m := m4Model(m4Info(method), svc)
			b.WriteString(m4UpgradeStep(t, m, fmt.Sprintf("executeUpgrade method=%q failure=%v", method, failure)))
			b.WriteString(logs.take())
		}
	}
	svc := &m4FakeUpdateService{name: "fake"}
	b.WriteString(m4UpgradeStep(t, m4Model(nil, svc), "executeUpgrade without update info"))
	b.WriteString(logs.take())
	compareWithGolden(t, "char_m4_execute_upgrade", b.String())
}

// m4CaptureCase changes the model between building the upgrade command and
// running it.
type m4CaptureCase struct {
	name   string
	info   *model.UpdateInfo
	change func(m *Model)
}

// The command reads the update info when it is built (the pointer, so a
// later change to that struct shows), and the service when it runs.
func TestChar_M4_ExecuteUpgradeCaptureTime(t *testing.T) {
	logs := m4Logs(t)
	later := &m4FakeUpdateService{name: "later", err: errors.New("later failed")}
	cases := []m4CaptureCase{
		{"info replaced after build", m4Info(model.InstallMethodManual), func(m *Model) {
			m.state.UI.UpdateInfo = &model.UpdateInfo{CurrentVersion: "v1.0.0", LatestVersion: "v3.0.0", InstallMethod: model.InstallMethodBrew}
		}},
		{"info cleared after build", m4Info(model.InstallMethodManual), func(m *Model) { m.state.UI.UpdateInfo = nil }},
		{"info set after build", nil, func(m *Model) { m.state.UI.UpdateInfo = m4Info(model.InstallMethodManual) }},
		{"same info edited after build", m4Info(model.InstallMethodManual), func(m *Model) {
			m.state.UI.UpdateInfo.InstallMethod = model.InstallMethodDocker
			m.state.UI.UpdateInfo.LatestVersion = "v2.5.0"
		}},
		{"service replaced after build", m4Info(model.InstallMethodManual), func(m *Model) { m.updateService = later }},
	}
	var b strings.Builder
	for _, c := range cases {
		first := &m4FakeUpdateService{name: "first"}
		m := m4Model(c.info, first)
		cmd := m.executeUpgrade()
		c.change(m)
		fmt.Fprintf(&b, "### %s\n%s\n", c.name, charCmd(t, cmd, true))
		fmt.Fprintf(&b, "first.calls = %q\nlater.calls = %q\n", first.calls, later.calls)
		b.WriteString(logs.take())
		later.calls = nil
	}
	compareWithGolden(t, "char_m4_execute_upgrade_capture_time", b.String())
}

// m4Body is a response body that serves data, then fails with err (or
// io.EOF), and records whether it was closed.
type m4Body struct {
	data   io.Reader
	err    error
	closed bool
}

func (b *m4Body) Read(p []byte) (int, error) {
	n, err := b.data.Read(p)
	if err == io.EOF && b.err != nil {
		return n, b.err
	}
	return n, err
}

func (b *m4Body) Close() error {
	b.closed = true
	return nil
}

// m4Transport serves one canned answer and records each request with the
// time left until its deadline.
type m4Transport struct {
	status   int
	body     *m4Body
	err      error
	requests []string
}

func (rt *m4Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	deadline := "none"
	if d, ok := req.Context().Deadline(); ok {
		deadline = time.Until(d).Round(time.Second).String()
	}
	rt.requests = append(rt.requests, fmt.Sprintf("%s %s deadline=%s", req.Method, req.URL, deadline))
	if rt.err != nil {
		return nil, rt.err
	}
	return &http.Response{StatusCode: rt.status, Header: http.Header{}, Body: rt.body, Request: req}, nil
}

// m4RunFetch runs the fetchChangelog command with rt as the default
// transport, which is restored as soon as the command returns.
func m4RunFetch(t *testing.T, rt *m4Transport) tea.Msg {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	m := m4Model(nil, &m4FakeUpdateService{name: "unused"})
	cmd := m.fetchChangelog()
	http.DefaultTransport = rt
	msg := charRunWithTimeout(t, cmd)
	http.DefaultTransport = old
	return msg
}

type m4FetchCase struct {
	name string
	rt   *m4Transport
}

func m4FetchCases() []m4FetchCase {
	body := func(s string, err error) *m4Body { return &m4Body{data: strings.NewReader(s), err: err} }
	return []m4FetchCase{
		{"ok", &m4Transport{status: http.StatusOK, body: body("# Changelog\n\n## [1.0.0]\n* first\n", nil)}},
		{"empty body", &m4Transport{status: http.StatusOK, body: body("", nil)}},
		{"not found", &m4Transport{status: http.StatusNotFound, body: body("404: Not Found", nil)}},
		{"server error", &m4Transport{status: http.StatusInternalServerError, body: body("oops", nil)}},
		{"created is not ok", &m4Transport{status: http.StatusCreated, body: body("# Changelog\n", nil)}},
		{"transport error", &m4Transport{err: errors.New("connection refused")}},
		{"read error", &m4Transport{status: http.StatusOK, body: body("# Change", errors.New("connection reset"))}},
	}
}

func TestChar_M4_FetchChangelog(t *testing.T) {
	logs := m4Logs(t)
	var b strings.Builder
	for _, c := range m4FetchCases() {
		msg := m4RunFetch(t, c.rt)
		fmt.Fprintf(&b, "### %s\n%s", c.name, charMsgHead(msg))
		fmt.Fprintf(&b, "requests = %q\n", c.rt.requests)
		if c.rt.body != nil {
			fmt.Fprintf(&b, "body closed = %t\n", c.rt.body.closed)
		}
		b.WriteString(logs.take())
	}
	compareWithGolden(t, "char_m4_fetch_changelog", b.String())
}

// A body over 1 MiB is cut at 1 MiB without an error.
func TestChar_M4_FetchChangelogReadLimit(t *testing.T) {
	logs := m4Logs(t)
	const limit = 1 << 20
	for _, size := range []int{limit - 1, limit, limit + 1, 3 * limit} {
		big := &m4Body{data: strings.NewReader(strings.Repeat("x", size))}
		msg, ok := m4RunFetch(t, &m4Transport{status: http.StatusOK, body: big}).(model.ChangelogLoadedMsg)
		if !ok {
			t.Fatalf("size %d: got %T, want model.ChangelogLoadedMsg", size, msg)
		}
		want := min(size, limit)
		if len(msg.Content) != want || msg.Error != nil || !big.closed {
			t.Errorf("size %d: len(Content) = %d, Error = %v, closed = %t; want %d, nil, true",
				size, len(msg.Content), msg.Error, big.closed, want)
		}
		wantLog := fmt.Sprintf("INFO Changelog fetched successfully component=changelog size=%d", want)
		if got := logs.take(); !strings.Contains(got, wantLog) {
			t.Errorf("size %d: logs %q do not hold %q", size, got, wantLog)
		}
	}
}

// m4ChangelogFixtures hold every kind of line FormatChangelog tells apart.
var m4ChangelogFixtures = map[string]string{
	"full": "# Changelog\n" +
		"#NoSpace header\n" +
		"## [2.8.0](https://github.com/darksworm/argonaut/compare/v2.7.0...v2.8.0) (2025-11-29)\n" +
		"## plain [link](u) and **bold** in a version\n" +
		"### Features\n" +
		"#### Deep header\n" +
		"* add **bold** and `code` and [link](https://example.com)\n" +
		"- dash item with [two](a) [links](b)\n" +
		"   * indented bullet\n" +
		"*not a bullet\n" +
		"-also not\n" +
		"* **bold with `code` inside**\n" +
		"* `code with **bold** inside`\n" +
		"* [link with `code`](https://x) and [**bold link**](https://y)\n" +
		"* unclosed **bold and `code\n" +
		"* [](empty) ****  ``\n" +
		"\n\n\n" +
		"   \t \n" +
		"Regular text with **bold** and [a link](z)\n" +
		"   indented regular text keeps its spaces\n" +
		"\ttab-indented text\n" +
		"* \n" +
		"## [1.0.0]\r\n" +
		"windows line\r\n",
	"leading blanks": "\n\n# Title\n\n",
	"empty":          "",
	"no newline":     "* last item",
}

func TestChar_M4_FormatChangelog(t *testing.T) {
	applyTheme(theme.Default())
	t.Cleanup(func() { applyTheme(theme.Default()) })
	for name, input := range m4ChangelogFixtures {
		t.Run(name, func(t *testing.T) {
			got := FormatChangelog(input)
			golden := "char_m4_format_changelog_" + strings.ReplaceAll(name, " ", "_")
			compareWithGolden(t, golden+"_raw", got)
			compareWithGolden(t, golden+"_plain", stripANSI(got))
		})
	}
}

// The styles come from the palette in force when FormatChangelog runs.
func TestChar_M4_FormatChangelogFollowsTheme(t *testing.T) {
	t.Cleanup(func() { applyTheme(theme.Default()) })
	applyTheme(theme.FromName("solarized-light"))
	compareWithGolden(t, "char_m4_format_changelog_solarized_light_raw", FormatChangelog(m4ChangelogFixtures["full"]))
}

// processInlineFormatting keeps a match unchanged when a pattern has no
// group to take the text from.
func TestChar_M4_ProcessInlineFormattingWithoutGroups(t *testing.T) {
	applyTheme(theme.Default())
	t.Cleanup(func() { applyTheme(theme.Default()) })
	link := regexp.MustCompile(`\[[a-z]+\]`)
	code := regexp.MustCompile("`x`")
	bold := regexp.MustCompile(`\*\*`)
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	in := "[ab] `x` ** [cd]"
	if got := processInlineFormatting(in, link, code, bold, red, red); got != in {
		t.Errorf("processInlineFormatting(%q) = %q, want it unchanged", in, got)
	}
	grouped := regexp.MustCompile(`\[([a-z]+)\]`)
	want := red.Render("ab") + " `x` ** " + red.Render("cd")
	if got := processInlineFormatting(in, grouped, code, bold, red, red); got != want {
		t.Errorf("processInlineFormatting(%q) = %q, want %q", in, got, want)
	}
}

// m4Palettes are the palettes the theme tests apply: presets, and palettes
// with the optional fields left nil or with low-contrast text.
func m4Palettes() []m4NamedPalette {
	noOptional := theme.Default()
	noOptional.SelectedBG, noOptional.CursorSelectedBG, noOptional.CursorBG, noOptional.Border = nil, nil, nil, nil
	noAccent := noOptional
	noAccent.Accent = nil
	cursorOnly := theme.Default()
	cursorOnly.CursorSelectedBG, cursorOnly.Border = nil, nil
	lowContrast := m4LowContrastPalette()
	darkCursor := lowContrast
	darkCursor.CursorSelectedBG = lipgloss.Color("#000000")
	noText := theme.Default()
	noText.Text = nil
	return []m4NamedPalette{
		{"default", theme.Default()},
		{"tokyo-night", theme.FromName("tokyo-night")},
		{"solarized-light", theme.FromName("solarized-light")},
		{"high-contrast", theme.FromName("high-contrast")},
		{"inherit-terminal", theme.FromName("inherit-terminal")},
		{"no optional fields", noOptional},
		{"no optional fields and no accent", noAccent},
		{"no cursor-selected bg and no border", cursorOnly},
		{"low contrast", lowContrast},
		{"low contrast with a black cursor", darkCursor},
		{"no text color", noText},
		{"empty", theme.Palette{}},
	}
}

// m4LowContrastPalette has text that is hard to read on its backgrounds.
func m4LowContrastPalette() theme.Palette {
	p := theme.Default()
	p.Text = lipgloss.Color("#777777")
	p.SelectedBG = lipgloss.Color("#808080")
	p.CursorSelectedBG = lipgloss.Color("#eeeeee")
	p.Accent = lipgloss.Color("#f0f0f0")
	p.Info = lipgloss.Color("#101010")
	p.Danger = lipgloss.Color("#767676")
	return p
}

type m4NamedPalette struct {
	name string
	p    theme.Palette
}

// m4Color prints a color as a styled sample and its RGBA value.
func m4Color(c color.Color) string {
	if c == nil {
		return "nil"
	}
	r, g, b, a := c.RGBA()
	return fmt.Sprintf("%q rgba(%d,%d,%d,%d)", lipgloss.NewStyle().Foreground(c).Render("x"), r>>8, g>>8, b>>8, a>>8)
}

type m4NamedColor struct {
	name string
	c    color.Color
}

type m4NamedStyle struct {
	name string
	s    lipgloss.Style
}

// m4ThemeDump prints every package global applyTheme writes.
func m4ThemeDump() string {
	var b strings.Builder
	pv := reflect.ValueOf(currentPalette)
	for i := 0; i < pv.NumField(); i++ {
		c, _ := pv.Field(i).Interface().(color.Color)
		fmt.Fprintf(&b, "currentPalette.%s = %s\n", pv.Type().Field(i).Name, m4Color(c))
	}
	for _, c := range m4ThemeColors() {
		fmt.Fprintf(&b, "%s = %s\n", c.name, m4Color(c.c))
	}
	styles := []m4NamedStyle{
		{"contentBorderStyle", contentBorderStyle}, {"headerStyle", headerStyle}, {"selectedStyle", selectedStyle},
		{"statusStyle", statusStyle}, {"cursorOnSelectedStyle", cursorOnSelectedStyle}, {"refreshFlashStyle", refreshFlashStyle},
	}
	for _, s := range styles {
		fmt.Fprintf(&b, "%s.Render(\"ab\") = %q\n", s.name, s.s.Render("ab"))
	}
	return b.String()
}

// m4ThemeColors lists the color globals applyTheme writes.
func m4ThemeColors() []m4NamedColor {
	return []m4NamedColor{
		{"magentaBright", magentaBright}, {"yellowBright", yellowBright}, {"dimColor", dimColor},
		{"syncedColor", syncedColor}, {"outOfSyncColor", outOfSyncColor}, {"progressColor", progressColor},
		{"unknownColor", unknownColor}, {"cyanBright", cyanBright}, {"whiteBright", whiteBright}, {"redColor", redColor},
		{"helpTitleColor", helpTitleColor}, {"helpSectionColor", helpSectionColor}, {"helpHighlightColor", helpHighlightColor},
		{"helpTextColor", helpTextColor}, {"helpDimColor", helpDimColor}, {"helpUrlColor", helpUrlColor},
		{"mutedBG", mutedBG}, {"textOnSelected", textOnSelected}, {"textOnCursorSelected", textOnCursorSelected},
		{"keycapBG", keycapBG}, {"neutralBG", neutralBG}, {"inactiveBG", inactiveBG},
		{"tableBorderColor", tableBorderColor}, {"tableSelectedFG", tableSelectedFG}, {"tableSelectedBG", tableSelectedBG},
		{"textOnAccent", textOnAccent}, {"textOnInfo", textOnInfo}, {"textOnDanger", textOnDanger},
	}
}

func TestChar_M4_ApplyTheme(t *testing.T) {
	t.Cleanup(func() { applyTheme(theme.Default()) })
	var b strings.Builder
	for _, c := range m4Palettes() {
		applyTheme(c.p)
		fmt.Fprintf(&b, "### %s\n%s", c.name, m4ThemeDump())
	}
	compareWithGolden(t, "char_m4_apply_theme", b.String())
}

// What applyTheme leaves behind depends only on the palette it gets, not
// on the palette applied before it.
func TestChar_M4_ApplyThemeForgetsPreviousPalette(t *testing.T) {
	t.Cleanup(func() { applyTheme(theme.Default()) })
	palettes := m4Palettes()
	for _, c := range palettes {
		m4CheckThemeAfterEach(t, palettes, c)
	}
}

// m4CheckThemeAfterEach applies c after each palette in turn and checks
// that the globals come out the same every time.
func m4CheckThemeAfterEach(t *testing.T, palettes []m4NamedPalette, c m4NamedPalette) {
	t.Helper()
	want := m4ThemeAfter(palettes[0].p, c.p)
	for _, before := range palettes[1:] {
		if got := m4ThemeAfter(before.p, c.p); got != want {
			t.Errorf("%s after %s differs from %s after %s:\n%s", c.name, before.name, c.name, palettes[0].name,
				charDiff(want, got))
		}
	}
}

// m4ThemeAfter applies 2 palettes in turn and dumps what the second leaves.
func m4ThemeAfter(before, p theme.Palette) string {
	applyTheme(before)
	applyTheme(p)
	return m4ThemeDump()
}
