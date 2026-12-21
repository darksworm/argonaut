package main

// Characterization tests for slice M5: delta hint, sync policy, events pane,
// pager and selection. They pin what the target functions do today.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/selection"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// m5Model is a fresh model with the standard fixture in the apps view.
func m5Model() *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

// m5Call runs f on m and returns a transcript block, as charStep does.
func m5Call(t *testing.T, m *Model, head string, f func() tea.Cmd, exec bool) string {
	t.Helper()
	text, cmd := m5Build(t, m, head, f)
	return text + "cmd: " + charCmd(t, cmd, exec) + "\n"
}

// m5Build runs f on m and returns the head and state diff, plus the command.
func m5Build(t *testing.T, m *Model, head string, f func() tea.Cmd) (string, tea.Cmd) {
	t.Helper()
	r := charStepResult{head: "== " + head + "\n", before: charDump(m), m: m, next: m}
	r.cmd = f()
	return strings.TrimSuffix(charBlock(t, r, ""), "cmd: \n"), r.cmd
}

// m5Handle is m5Call for a handler that returns a model and a command.
func m5Handle(t *testing.T, m *Model, head string, f func() (tea.Model, tea.Cmd), exec bool) string {
	t.Helper()
	r := charStepResult{head: "== " + head + "\n", before: charDump(m), m: m}
	r.next, r.cmd = f()
	return charBlock(t, r, charCmd(t, r.cmd, exec))
}

// m5Golden compares a transcript with testdata/snapshots/char_m5_<name>.golden.
func m5Golden(t *testing.T, name, got string) {
	t.Helper()
	compareWithGolden(t, "char_m5_"+name, got)
}

// ---------------------------------------------------------------- delta hint

// m5DeltaSeams sets a temp config file and stubs the delta seams.
func m5DeltaSeams(t *testing.T, env installEnv, onPath bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", path)
	origOnPath, origEnv, origTick := deltaOnPath, detectInstallEnv, deltaHintTick
	t.Cleanup(func() { deltaOnPath, detectInstallEnv, deltaHintTick = origOnPath, origEnv, origTick })
	deltaOnPath = func() bool { return onPath }
	detectInstallEnv = func() installEnv { return env }
	deltaHintTick = func() tea.Cmd { return func() tea.Msg { return deltaHintExpiredMsg{} } }
	return path
}

var m5Debian = installEnv{GOOS: "linux", OSID: "debian"}

// m5SavedHint reads the delta tip fields of the saved config file.
func m5SavedHint(t *testing.T) string {
	t.Helper()
	path := config.GetArgonautConfigPath()
	if _, err := os.Stat(path); err != nil {
		return "saved: no file"
	}
	cfg, err := config.LoadArgonautConfig()
	if err != nil {
		t.Fatalf("load saved config: %v", err)
	}
	return fmt.Sprintf("saved: delta_hint=%s shown=%d", m5BoolPtr(cfg.Diff.DeltaHint), cfg.Diff.DeltaHintShown)
}

func m5BoolPtr(b *bool) string {
	if b == nil {
		return "nil"
	}
	return fmt.Sprint(*b)
}

// m5SaveHint writes a config file with the given delta tip fields.
func m5SaveHint(t *testing.T, on bool, shown int) {
	t.Helper()
	cfg := config.GetDefaultConfig()
	cfg.Diff.DeltaHint = &on
	cfg.Diff.DeltaHintShown = shown
	if err := config.SaveArgonautConfig(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
}

func m5Offer(t *testing.T, m *Model, head string) string {
	t.Helper()
	return m5Call(t, m, head, m.maybeOfferDeltaHint, true) + m5SavedHint(t) + "\n"
}

type m5HintCase struct {
	name  string
	env   installEnv
	path  bool
	setup func(t *testing.T, m *Model)
}

var m5HintCases = []m5HintCase{
	{"offers with the install command", m5Debian, false, nil},
	{"offers without a command on an unknown system", installEnv{GOOS: "linux", OSID: "plan9"}, false, nil},
	{"delta already installed", m5Debian, true, nil},
	{"no config in the model", m5Debian, false, func(t *testing.T, m *Model) { m.config = nil }},
	{"already shown this session", m5Debian, false, func(t *testing.T, m *Model) { m.deltaHintOffered = true }},
	{"turned off in memory", m5Debian, false, func(t *testing.T, m *Model) { off := false; m.config.Diff.DeltaHint = &off }},
	{"own formatter", m5Debian, false, func(t *testing.T, m *Model) { m.config.Diff.Formatter = "cat" }},
	{"upgrade notice showing", m5Debian, false, func(t *testing.T, m *Model) { m.state.UI.IsVersionOutdated = true }},
	{"upgrade notice expired", m5Debian, false, func(t *testing.T, m *Model) {
		m.state.UI.IsVersionOutdated = true
		m.state.UI.UpdateInfo = &model.UpdateInfo{NotificationShownAt: &time.Time{}}
	}},
	{"what's new notice showing", m5Debian, false, func(t *testing.T, m *Model) { m.state.UI.ShowWhatsNew = true }},
	{"what's new notice expired", m5Debian, false, func(t *testing.T, m *Model) {
		m.state.UI.ShowWhatsNew = true
		m.state.UI.WhatsNewShownAt = &time.Time{}
	}},
	{"both notices showing", m5Debian, false, func(t *testing.T, m *Model) {
		m.state.UI.IsVersionOutdated = true
		m.state.UI.ShowWhatsNew = true
	}},
	{"too narrow for any tip", m5Debian, false, func(t *testing.T, m *Model) { m.state.Terminal.Cols = 30 }},
	{"narrow keeps the command for later", m5Debian, false, func(t *testing.T, m *Model) { m.state.Terminal.Cols = 70 }},
	{"saved file used up the sessions", m5Debian, false, func(t *testing.T, m *Model) { m5SaveHint(t, true, 3) }},
	{"saved file turned the tip off", m5Debian, false, func(t *testing.T, m *Model) { m5SaveHint(t, false, 1) }},
	{"saved file counts more than memory", m5Debian, false, func(t *testing.T, m *Model) { m5SaveHint(t, true, 2) }},
	{"memory counts more than the saved file", m5Debian, false, func(t *testing.T, m *Model) {
		m5SaveHint(t, true, 0)
		m.config.Diff.DeltaHintShown = 2
	}},
}

func TestChar_M5_MaybeOfferDeltaHint(t *testing.T) {
	var b strings.Builder
	for _, c := range m5HintCases {
		m5DeltaSeams(t, c.env, c.path)
		m := m5Model()
		if c.setup != nil {
			c.setup(t, m)
		}
		cfg := m.config
		b.WriteString(m5Offer(t, m, "maybeOfferDeltaHint: "+c.name))
		if cfg != nil {
			fmt.Fprintf(&b, "memory: delta_hint=%s shown=%d\n", m5BoolPtr(cfg.Diff.DeltaHint), cfg.Diff.DeltaHintShown)
		}
		fmt.Fprintf(&b, "deltaHintOffered=%t deltaHint=%q shownAt set=%t\n\n", m.deltaHintOffered, m.deltaHint, !m.deltaHintShownAt.IsZero())
	}
	m5Golden(t, "delta_hint_offer", b.String())
}

// A second diff in the same session does not show the tip again.
func TestChar_M5_MaybeOfferDeltaHint_TwiceInOneSession(t *testing.T) {
	m5DeltaSeams(t, m5Debian, false)
	m := m5Model()
	got := m5Offer(t, m, "first diff") + m5Offer(t, m, "second diff")
	m5Golden(t, "delta_hint_twice", got)
}

// A save that fails still shows the tip. The config file cannot be written
// because its directory is read-only; reading it finds no file.
func TestChar_M5_MaybeOfferDeltaHint_SaveFails(t *testing.T) {
	m5DeltaSeams(t, m5Debian, false)
	dir := t.TempDir()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	err := config.UpdateArgonautConfig(func(*config.ArgonautConfig) {})
	if err == nil || errors.Is(err, config.ErrUnreadableConfig) {
		t.Fatalf("setup: want a write failure, got %v", err)
	}
	m := m5Model()
	got := m5Offer(t, m, "maybeOfferDeltaHint: save fails")
	got += fmt.Sprintf("memory: shown=%d deltaHintOffered=%t deltaHint=%q\n", m.config.Diff.DeltaHintShown, m.deltaHintOffered, m.deltaHint)
	m5Golden(t, "delta_hint_save_fails", got)
}

// The tip shows for 20 seconds from the moment it was offered.
func TestChar_M5_MaybeOfferDeltaHint_StampsTheTime(t *testing.T) {
	m5DeltaSeams(t, m5Debian, false)
	m := m5Model()
	before := time.Now()
	m.maybeOfferDeltaHint()
	if m.deltaHintShownAt.Before(before) || m.deltaHintShownAt.After(time.Now()) {
		t.Fatalf("deltaHintShownAt = %v, want the time of the call", m.deltaHintShownAt)
	}
	if !m.deltaHintVisible() {
		t.Fatal("the tip is not visible right after it was offered")
	}
}

func TestChar_M5_DeltaInstallCommand(t *testing.T) {
	cases := []struct {
		env  installEnv
		want string
	}{
		{installEnv{GOOS: "darwin", HasBrew: true}, "brew install git-delta"},
		{installEnv{GOOS: "darwin"}, ""},
		{installEnv{GOOS: "darwin", HasNix: true}, ""},
		{installEnv{GOOS: "darwin", OSID: "arch", HasNix: true}, ""},
		{installEnv{GOOS: "linux", OSID: "fedora"}, "sudo dnf install git-delta"},
		{installEnv{GOOS: "linux", OSID: "fedora", Codenames: []string{"bookworm"}}, "sudo dnf install git-delta"},
		{installEnv{GOOS: "linux", OSID: "nobara", OSIDLike: "fedora"}, ""},
		{installEnv{GOOS: "linux", OSID: "nobara", OSIDLike: "fedora", HasNix: true}, ""},
		{installEnv{GOOS: "linux", OSID: "foo", OSIDLike: "centos", HasNix: true}, ""},
		{installEnv{GOOS: "linux", OSID: "debian"}, "sudo apt install git-delta"},
		{installEnv{GOOS: "linux", OSID: "debian", Codenames: []string{"trixie"}}, "sudo apt install git-delta"},
		{installEnv{GOOS: "linux", OSID: "debian", Codenames: []string{"bookworm"}}, ""},
		{installEnv{GOOS: "linux", OSID: "debian", Codenames: []string{"bookworm"}, HasNix: true}, ""},
		{installEnv{GOOS: "linux", OSID: "ubuntu", Codenames: []string{"noble", "noble"}}, "sudo apt install git-delta"},
		{installEnv{GOOS: "linux", OSID: "ubuntu", Codenames: []string{"jammy"}}, ""},
		{installEnv{GOOS: "linux", OSID: "linuxmint", OSIDLike: "ubuntu debian", Codenames: []string{"wilma", "noble"}}, "sudo apt install git-delta"},
		{installEnv{GOOS: "linux", OSID: "linuxmint", OSIDLike: "ubuntu debian", Codenames: []string{"vanessa", "jammy"}}, ""},
		{installEnv{GOOS: "linux", OSID: "pop", OSIDLike: "ubuntu debian", Codenames: []string{"focal"}}, ""},
		{installEnv{GOOS: "linux", OSID: "rhel", OSIDLike: "fedora"}, ""},
		{installEnv{GOOS: "linux", OSID: "rhel", HasNix: true}, ""},
		{installEnv{GOOS: "linux", OSID: "centos"}, ""},
		{installEnv{GOOS: "linux", OSID: "rocky", OSIDLike: "rhel centos fedora"}, ""},
		{installEnv{GOOS: "linux", OSID: "arch"}, "sudo pacman -S git-delta"},
		{installEnv{GOOS: "linux", OSID: "manjaro", OSIDLike: "arch"}, "sudo pacman -S git-delta"},
		{installEnv{GOOS: "linux", OSID: "foo", OSIDLike: "arch alpine"}, "sudo pacman -S git-delta"},
		{installEnv{GOOS: "linux", OSID: "foo", OSIDLike: "bar alpine"}, "sudo apk add delta"},
		{installEnv{GOOS: "linux", OSID: "alpine"}, "sudo apk add delta"},
		{installEnv{GOOS: "linux", OSID: "nixos"}, "nix profile install nixpkgs#delta"},
		{installEnv{GOOS: "linux", OSID: "gentoo", HasNix: true}, "nix profile install nixpkgs#delta"},
		{installEnv{GOOS: "linux", OSID: "gentoo"}, ""},
		{installEnv{GOOS: "linux", OSID: "gentoo", HasBrew: true}, ""},
		{installEnv{GOOS: "linux"}, ""},
		{installEnv{GOOS: "freebsd", OSID: "arch"}, "sudo pacman -S git-delta"},
		{installEnv{GOOS: "linux", OSID: "Debian"}, ""},
		{installEnv{GOOS: "linux", OSID: "", OSIDLike: "debian", Codenames: []string{"buster"}}, ""},
		{installEnv{GOOS: "linux", OSID: "", OSIDLike: "debian", Codenames: []string{"bullseye"}, HasNix: true}, ""},
	}
	for _, c := range cases {
		if got := deltaInstallCommand(c.env); got != c.want {
			t.Errorf("deltaInstallCommand(%+v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestChar_M5_ParseOSRelease(t *testing.T) {
	cases := []struct {
		content string
		want    string
	}{
		{"", "{OSID: OSIDLike: Codenames:[]}"},
		{"ID=debian\nVERSION_CODENAME=bookworm\n", "{OSID:debian OSIDLike: Codenames:[bookworm]}"},
		{"ID=\"linuxmint\"\nID_LIKE=\"ubuntu debian\"\nVERSION_CODENAME=wilma\nUBUNTU_CODENAME=noble\n", "{OSID:linuxmint OSIDLike:ubuntu debian Codenames:[wilma noble]}"},
		{"  ID='arch'  \nBUILD_ID=rolling\n", "{OSID:arch OSIDLike: Codenames:[]}"},
		{"VERSION_CODENAME=\nUBUNTU_CODENAME=\"\"\nID=ubuntu", "{OSID:ubuntu OSIDLike: Codenames:[]}"},
		{"# comment\nNAME\nID=fedora\nID=nobara\n", "{OSID:nobara OSIDLike: Codenames:[]}"},
		{"ID = arch\nid=alpine\n", "{OSID: OSIDLike: Codenames:[]}"},
		{"ID=a=b\nID_LIKE=x\r\n", "{OSID:a=b OSIDLike:x Codenames:[]}"},
		{"UBUNTU_CODENAME=jammy\nVERSION_CODENAME=\"'focal'\"\n", "{OSID: OSIDLike: Codenames:[jammy focal]}"},
	}
	for _, c := range cases {
		env := parseOSRelease(c.content)
		got := fmt.Sprintf("{OSID:%s OSIDLike:%s Codenames:%v}", env.OSID, env.OSIDLike, env.Codenames)
		if got != c.want {
			t.Errorf("parseOSRelease(%q) = %s, want %s", c.content, got, c.want)
		}
		if env.GOOS != "" || env.HasBrew || env.HasNix {
			t.Errorf("parseOSRelease(%q) set system fields: %+v", c.content, env)
		}
		if c.want == "{OSID: OSIDLike: Codenames:[]}" && env.Codenames != nil {
			t.Errorf("parseOSRelease(%q): Codenames = %#v, want nil", c.content, env.Codenames)
		}
	}
}

// ---------------------------------------------------------------- pager

// m5FakeTools writes a fake delta and a fake formatter into a new directory.
// Each prints its arguments, COLUMNS, DELTA_PAGER, a delta-style header with
// a temp file path, and its stdin.
func m5FakeTools(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"[ \"${M5_SH:-}\" = 1 ] || { echo \"tool called without sh wrapper\" >&2; exit 96; }\n" +
		"echo \"$0 args: $*\"\n" +
		"echo \"COLUMNS=${COLUMNS-unset} DELTA_PAGER=${DELTA_PAGER-unset}\"\n" +
		"printf '\\033[1mΔ %s/live.yaml ⟶ desired\\033[0m\\n' \"$M5_TMP\"\n" +
		"cat\n" +
		"exit ${M5_EXIT:-0}\n"
	for _, name := range []string{"delta", "fmt-tool"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m5WriteShWrapper(t, dir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("M5_TMP", filepath.Join(os.TempDir(), "argonaut-diff"))
	t.Setenv("M5_SH", "")
	t.Setenv("COLUMNS", "inherited")
	return dir
}

func m5WriteShWrapper(t *testing.T, dir string) {
	t.Helper()
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Fatalf("look up sh: %v", err)
	}
	if abs, err := filepath.Abs(shPath); err == nil {
		shPath = abs
	}
	wrapper := "#!" + shPath + "\n" +
		"[ \"$1\" = -lc ] || { echo \"sh called without -lc: $*\" >&2; exit 97; }\n" +
		"shift\n" +
		"export M5_SH=1\n" +
		"exec " + shellEscape(shPath) + " -c \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "sh"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
}

type m5FormatCase struct {
	name      string
	formatter bool // use the fake formatter by its path
	tools     bool // put the fake delta first on PATH; otherwise PATH is an empty dir
	cols      int
	noState   bool
	resource  string
	exit      string
}

var m5FormatCases = []m5FormatCase{
	{name: "configured formatter", formatter: true, tools: true, cols: 100, resource: "web"},
	{name: "configured formatter width unknown", formatter: true, tools: true, cols: 0, resource: "web"},
	{name: "configured formatter no state", formatter: true, tools: true, noState: true, resource: "web"},
	{name: "configured formatter fails", formatter: true, tools: true, cols: 100, resource: "web", exit: "3"},
	{name: "delta with a resource", tools: true, cols: 120, resource: "web"},
	{name: "delta without a resource", tools: true, cols: 120},
	{name: "delta width unknown", tools: true, cols: 0, resource: "api"},
	{name: "delta no state", tools: true, noState: true, resource: "api"},
	{name: "delta fails", tools: true, cols: 80, resource: "web", exit: "1"},
	{name: "no formatter and no delta", cols: 100, resource: "web"},
}

func TestChar_M5_RunDiffFormatterWithTitle(t *testing.T) {
	const diff = "--- live\n+++ desired\n-a\n+b\n"
	for _, c := range m5FormatCases {
		t.Run(c.name, func(t *testing.T) {
			tools := m5FakeTools(t)
			if c.tools {
				t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
			} else {
				t.Setenv("PATH", t.TempDir())
			}
			if c.exit != "" {
				t.Setenv("M5_EXIT", c.exit)
			}
			m := m5Model()
			if c.formatter {
				m.config.Diff.Formatter = shellEscape(filepath.Join(tools, "fmt-tool")) + " --flag"
			}
			m.state.Terminal.Cols = c.cols
			if c.noState {
				m.state = nil
			}
			out, err := m.runDiffFormatterWithTitle(diff, c.resource)
			got := strings.ReplaceAll(out, tools, "<tools>")
			got = strings.ReplaceAll(got, os.TempDir(), "<tmp>")
			m5Golden(t, "formatter_"+strings.ReplaceAll(c.name, " ", "_"), fmt.Sprintf("err: %v\n%q\n", err, got))
		})
	}
}

func TestChar_M5_RewriteDeltaHeader(t *testing.T) {
	tmp := os.TempDir()
	cases := []struct{ in, want string }{
		{"Δ " + tmp + "/a ⟶ b\nbody", "Δ web: Live ⟶ Desired\nbody"},
		{"\x1b[1m\x1b[34mΔ " + tmp + "/a\x1b[0m", "\x1b[1m\x1b[34mΔ web: Live ⟶ Desired\x1b[0m"},
		{"x[0mΔ " + tmp + "/a[0m", "x[0mΔ web: Live ⟶ Desired\x1b[0m"},
		{"Δ /elsewhere/a\nΔ " + tmp + "/1\nΔ " + tmp + "/2", "Δ /elsewhere/a\nΔ web: Live ⟶ Desired\nΔ " + tmp + "/2"},
		{tmp + "/no-delta-sign", tmp + "/no-delta-sign"},
		{"", ""},
		{"head\n" + tmp + " Δ tail\x1b[0m", "head\n" + tmp + " Δ web: Live ⟶ Desired\x1b[0m"},
		{"pre Δ " + tmp + "\n", "pre Δ web: Live ⟶ Desired\n"},
	}
	for _, c := range cases {
		if got := rewriteDeltaHeader(c.in, "web"); got != c.want {
			t.Errorf("rewriteDeltaHeader(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// ---------------------------------------------------------------- selection

type m5SelectionCase struct {
	name       string
	start, end selection.Position
	kind       string // "" drags from start to end; "nil", "inactive" or "finalized"
}

const m5Frame = "first line\n\x1b[31mred\x1b[0m line two\nthird\n\nfünf ✓ wide"

func m5Pos(row, col int) selection.Position { return selection.Position{Row: row, Col: col} }

var m5SelectionCases = []m5SelectionCase{
	{name: "no selection", kind: "nil"},
	{name: "inactive selection with bounds", start: m5Pos(0, 1), end: m5Pos(0, 5), kind: "inactive"},
	{name: "finalized selection", start: m5Pos(0, 1), end: m5Pos(1, 5), kind: "finalized"},
	{name: "empty selection", start: m5Pos(1, 2), end: m5Pos(1, 2)},
	{name: "one line", start: m5Pos(0, 2), end: m5Pos(0, 7)},
	{name: "one line from the start", start: m5Pos(0, 0), end: m5Pos(0, 5)},
	{name: "styled line", start: m5Pos(1, 1), end: m5Pos(1, 4)},
	{name: "three lines", start: m5Pos(0, 6), end: m5Pos(2, 3)},
	{name: "backwards", start: m5Pos(2, 3), end: m5Pos(0, 6)},
	{name: "end past the line", start: m5Pos(2, 1), end: m5Pos(2, 40)},
	{name: "end one past the line", start: m5Pos(2, 1), end: m5Pos(2, 6)},
	{name: "start one past the line", start: m5Pos(2, 6), end: m5Pos(3, 0)},
	{name: "start past the line", start: m5Pos(2, 9), end: m5Pos(3, 0)},
	{name: "start past the line, next line too", start: m5Pos(2, 9), end: m5Pos(4, 3)},
	{name: "empty middle line", start: m5Pos(2, 4), end: m5Pos(4, 2)},
	{name: "wide runes", start: m5Pos(4, 1), end: m5Pos(4, 6)},
	{name: "rows past the content", start: m5Pos(3, 0), end: m5Pos(9, 2)},
	{name: "start below the content", start: m5Pos(7, 0), end: m5Pos(9, 2)},
	{name: "whole frame", start: m5Pos(0, 0), end: m5Pos(4, 99)},
	{name: "end column 0", start: m5Pos(0, 3), end: m5Pos(1, 0)},
}

func m5Highlight(c m5SelectionCase) string {
	m := m5Model()
	switch c.kind {
	case "nil":
	case "inactive":
		m.selection = &selection.Selection{Start: c.start, End: c.end}
	default:
		m.selection = selection.New()
		m.selection.SetStart(c.start)
		m.selection.SetEnd(c.end)
		if c.kind == "finalized" {
			m.selection.Finalize()
		}
	}
	return m.applySelectionHighlight(m5Frame)
}

func TestChar_M5_ApplySelectionHighlight(t *testing.T) {
	var b strings.Builder
	for _, c := range m5SelectionCases {
		fmt.Fprintf(&b, "== %s\n", c.name)
		for _, line := range strings.Split(m5Highlight(c), "\n") {
			fmt.Fprintf(&b, "%q\n", line)
		}
	}
	m5Golden(t, "selection_highlight", b.String())
}

// The highlight does not depend on the terminal's colour support.
func TestChar_M5_ApplySelectionHighlight_SameUnderAnyTerminal(t *testing.T) {
	want := make([]string, len(m5SelectionCases))
	for i, c := range m5SelectionCases {
		want[i] = m5Highlight(c)
	}
	for _, env := range []map[string]string{
		{"TERM": "dumb", "NO_COLOR": "1", "COLORTERM": ""},
		{"TERM": "xterm-256color", "COLORTERM": "truecolor", "CLICOLOR_FORCE": "1"},
	} {
		for k, v := range env {
			t.Setenv(k, v)
		}
		for i, c := range m5SelectionCases {
			if got := m5Highlight(c); got != want[i] {
				t.Errorf("%s under %v: %q, want %q", c.name, env, got, want[i])
			}
		}
	}
}

// ---------------------------------------------------------------- watchers

func TestChar_M5_CleanupTreeWatchers(t *testing.T) {
	m := m5PaneModel("0")
	calls := []string{}
	m.treeWatchCleanups = []func(){
		func() { calls = append(calls, "first") },
		nil,
		func() { calls = append(calls, "third") },
	}
	old := m.treeStreamDone
	if old == nil {
		t.Fatal("setup: NewModel leaves treeStreamDone nil")
	}
	m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}}
	got := m5Call(t, m, "cleanupTreeWatchers", func() tea.Cmd {
		if r := m.cleanupTreeWatchers(); r != m {
			t.Errorf("cleanupTreeWatchers returned another model")
		}
		return nil
	}, false)
	got += fmt.Sprintf("calls: %v\n", calls)
	m5Golden(t, "cleanup_tree_watchers", got)
	select {
	case <-old:
	default:
		t.Error("the old treeStreamDone is still open")
	}
	select {
	case <-m.treeStreamDone:
		t.Error("the new treeStreamDone is closed")
	default:
	}
	if m.treeStreamDone == old {
		t.Error("treeStreamDone was not replaced")
	}

	// A second cleanup with nothing to stop still replaces the channel.
	second := m.treeStreamDone
	m.cleanupTreeWatchers()
	if m.treeStreamDone == second || m.treeWatchCleanups != nil {
		t.Errorf("second cleanup: channel replaced=%t cleanups=%v", m.treeStreamDone != second, m.treeWatchCleanups)
	}

	// Without a stream channel the cleanup leaves it nil.
	m.treeStreamDone = nil
	m.treeWatchCleanups = []func(){}
	m.state.Events = &model.EventsState{}
	m.cleanupTreeWatchers()
	if m.treeStreamDone != nil || m.treeWatchCleanups != nil || m.state.Events != nil {
		t.Errorf("nil channel: treeStreamDone=%v cleanups=%#v events=%v", m.treeStreamDone, m.treeWatchCleanups, m.state.Events)
	}
}

// ---------------------------------------------------------------- events pane

// m5PaneModel is the tree view of web (team-b): its root, a Pod, and a
// ConfigMap that is missing from the cluster (no UID).
func m5PaneModel(interval string) *Model {
	m := m5Model()
	m.config.Events.RefreshInterval = interval
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
	m.treeView = treeview.NewTreeView(100, 30)
	m.treeView.SetAppMeta("web", "Missing", "OutOfSync")
	ns, healthy, missing, msg := "web", "Healthy", "Missing", "not found"
	m.treeView.UpsertAppTree("web", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "pod-uid", Version: "v1", Kind: "Pod", Name: "web-1", Namespace: &ns, Status: "Synced",
			Health: &api.ResourceHealth{Status: &healthy}},
		{UID: "", Version: "v1", Kind: "ConfigMap", Name: "web-cm", Namespace: &ns, Status: "OutOfSync",
			Health: &api.ResourceHealth{Status: &missing, Message: &msg}},
	}})
	return m
}

// m5SelectRow moves the tree cursor to the row of the named resource, or
// to the application root for "".
func m5SelectRow(t *testing.T, m *Model, name string) {
	t.Helper()
	for i := 0; i < m.treeView.VisibleCount(); i++ {
		m.treeView.SetSelectedIndex(i)
		detail, ok := m.treeView.SelectedResourceDetail()
		if (name == "" && !ok) || (ok && detail.Name == name) {
			return
		}
	}
	t.Fatalf("no tree row %q", name)
}

// m5CmdShape prints a command without running a timer to its end: a batch
// prints its size; a single command runs only when it returns within 3 s (the 200 ms
// fetch debounce does; the 1 s age tick and the refresh never run alone).
func m5CmdShape(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return "nil"
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			return fmt.Sprintf("tea.BatchMsg of %d", len(batch))
		}
		return strings.TrimSuffix(charMsgHead(msg), "\n")
	case <-time.After(3 * time.Second):
		return "a command that waits longer than 3 s"
	}
}

func m5Details() *model.SyncStatusDetails {
	return &model.SyncStatusDetails{Phase: "Succeeded", Revision: "abc123"}
}

type m5PaneCase struct {
	name     string
	interval string
	row      string
	prev     *model.EventsState
}

var m5PaneCases = []m5PaneCase{
	{"no pane", "0", "web-1", nil},
	{"same target", "0", "", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details(), LoadSeq: 4}},
	{"to a resource, details carried", "0", "web-1", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details(), LoadSeq: 4}},
	{"to a resource, details carried, refresh on", "30s", "web-1", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details(), LoadSeq: 4}},
	{"details still loading", "0", "web-1", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, DetailsLoading: true, LoadSeq: 4}},
	{"details failed", "0", "web-1", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details(), DetailsError: "boom", LoadSeq: 4}},
	{"same name, other namespace", "0", "", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-a"}, Details: m5Details(), LoadSeq: 4}},
	{"other app", "0", "", &model.EventsState{Target: model.EventsTarget{AppName: "api", AppNamespace: "team-b"}, Details: m5Details(), LoadSeq: 4}},
	{"to a missing resource, details carried", "0", "web-cm", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details(), LoadSeq: 4}},
	{"to a missing resource, details carried, refresh on", "30s", "web-cm", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details(), LoadSeq: 4}},
	{"to a missing resource, details loading", "0", "web-cm", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, DetailsLoading: true, LoadSeq: 4}},
	{"to a missing resource, details loading, refresh on", "30s", "web-cm", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, DetailsLoading: true, LoadSeq: 4}},
	{"back to the root from a resource", "0", "", &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b",
		Resource: model.EventsResource{Kind: "Pod", Namespace: "web", Name: "web-1", UID: "pod-uid"}}, Details: m5Details(), LoadSeq: 4}},
}

func TestChar_M5_RetargetOpenPane(t *testing.T) {
	var b strings.Builder
	for _, c := range m5PaneCases {
		m := m5PaneModel(c.interval)
		m.paneLoadSeq = 4
		m.switchEpoch = 2
		m5SelectRow(t, m, c.row)
		m.state.Events = c.prev
		text, cmd := m5Build(t, m, "retargetOpenPane: "+c.name, m.retargetOpenPane)
		b.WriteString(text + "cmd: " + m5CmdShape(t, cmd) + "\n\n")
	}
	m5Golden(t, "retarget_open_pane", b.String())
}

// A debounced fetch from before a context switch is dropped.
func TestChar_M5_RetargetOpenPane_StaleFetchIsDropped(t *testing.T) {
	m := m5PaneModel("0")
	m5SelectRow(t, m, "")
	m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "web", AppNamespace: "team-b"}, Details: m5Details()}
	m5SelectRow(t, m, "web-1")
	m.retargetOpenPane()
	seq := m.paneLoadSeq
	m.switchEpoch++
	got := charStep(t, m, model.PaneFetchDueMsg{SwitchEpoch: m.switchEpoch - 1, LoadSeq: seq})
	got += charStep(t, m, model.PaneFetchDueMsg{SwitchEpoch: m.switchEpoch, LoadSeq: seq - 1})
	m5Golden(t, "retarget_stale_fetch", got)
}

func TestChar_M5_ResolveAppNamespace(t *testing.T) {
	cases := []struct {
		name    string
		treeApp *model.TreeAppInfo
		app     string
		want    string
	}{
		{"tree app first", &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}, "web", "team-b"},
		{"tree app with an empty namespace", &model.TreeAppInfo{Name: "web", AppNamespace: charStr("")}, "web", ""},
		{"tree app without a namespace scans the list", &model.TreeAppInfo{Name: "web"}, "web", "team-a"},
		{"other app scans the list", &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}, "api", "argocd"},
		{"no tree app, first-listed web", nil, "web", "team-a"},
		{"listed app without a namespace", nil, "bare", ""},
		{"unknown app", nil, "ghost", ""},
		{"name match is exact", nil, "Web", ""},
	}
	for _, c := range cases {
		m := m5Model()
		m.state.Apps = append(m.state.Apps, model.App{Name: "bare"}, model.App{Name: "bare", AppNamespace: charStr("late")})
		m.state.UI.TreeApp = c.treeApp
		if got := m.resolveAppNamespace(c.app); got != c.want {
			t.Errorf("%s: resolveAppNamespace(%q) = %q, want %q", c.name, c.app, got, c.want)
		}
	}
}

// ---------------------------------------------------------------- sync policy

// m5PolicyModel opens the sync-policy dialog for web (team-a), worker and
// web (team-b): every control starts mixed.
func m5PolicyModel(t *testing.T) *Model {
	t.Helper()
	m := m5Model()
	m.state.Apps[2].AutoSyncSelfHeal = true
	m.state.Apps[3].AutoSyncPrune = true
	m.openSyncPolicy([]model.App{m.state.Apps[0], m.state.Apps[2], m.state.Apps[3]})
	if m.state.Mode != model.ModeConfirmSyncPolicy {
		t.Fatalf("setup: the dialog did not open")
	}
	return m
}

func m5PolicyKey(t *testing.T, m *Model, key string) string {
	t.Helper()
	return m5Handle(t, m, fmt.Sprintf("key %q", key), func() (tea.Model, tea.Cmd) {
		return m.handleConfirmSyncPolicyKeys(charKey(key))
	}, true)
}

func TestChar_M5_HandleConfirmSyncPolicyKeys(t *testing.T) {
	var b strings.Builder
	m := m5PolicyModel(t)
	for _, key := range []string{"right", "left", "l", "h", "a", "a", "p", "p", "s", "x", "enter", "q", "y", "esc"} {
		b.WriteString(m5PolicyKey(t, m, key))
	}
	b.WriteString("\n== fresh dialogs\n")
	for _, keys := range [][]string{{"q"}, {"esc"}, {"ctrl+c"}, {"right", "enter"}, {"l", "y"}, {"s", "s", "s"}, {"p", "enter"}} {
		m := m5PolicyModel(t)
		for _, key := range keys {
			b.WriteString(m5PolicyKey(t, m, key))
		}
	}
	b.WriteString("\n== mixed controls whose stored value is on\n")
	m = m5PolicyModel(t)
	m.state.Modals.SyncPolicy.Enabled, m.state.Modals.SyncPolicy.Prune, m.state.Modals.SyncPolicy.SelfHeal = true, true, true
	for _, key := range []string{"a", "p", "s"} {
		b.WriteString(m5PolicyKey(t, m, key))
	}
	b.WriteString("\n== no dialog state\n")
	m = m5Model()
	m.state.Mode = model.ModeConfirmSyncPolicy
	b.WriteString(m5PolicyKey(t, m, "a"))
	m5Golden(t, "sync_policy_keys", b.String())
}

// m5PolicyAPI is a model whose server is the fake API, with patches for
// web and api answered.
func m5PolicyAPI(t *testing.T) (*Model, *charAPILog, string) {
	t.Helper()
	srv, log := charAPI(t)
	log.answer("PATCH /api/v1/applications/web", http.StatusOK, "{}")
	log.answer("PATCH /api/v1/applications/api", http.StatusOK, "{}")
	m := m5Model()
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
	m.state.APIVersion = "v2.13.0"
	m.switchEpoch = 5
	return m, log, srv.URL
}

func m5Write(app model.App, enabled, prune, selfHeal bool) syncPolicyWrite {
	return syncPolicyWrite{target: model.AppActionTarget{AppName: app.Name, AppNamespace: app.AppNamespace},
		enabled: enabled, prune: prune, selfHeal: selfHeal}
}

type m5PolicyCmdCase struct {
	name   string
	setup  func(m *Model, log *charAPILog)
	writes func(apps []model.App) []syncPolicyWrite
}

var m5PolicyCmdCases = []m5PolicyCmdCase{
	{"no server", func(m *Model, _ *charAPILog) { m.state.Server = nil }, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[3], true, false, false), m5Write(a[1], true, true, true)}
	}},
	{"known version, two apps", nil, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[3], true, true, false), m5Write(a[1], false, true, true)}
	}},
	{"unknown version is looked up", func(m *Model, _ *charAPILog) { m.state.APIVersion = "" }, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[0], false, true, false)}
	}},
	{"unknown version is looked up and picks the patch", func(m *Model, _ *charAPILog) { m.state.APIVersion = "" }, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[3], true, false, true)}
	}},
	{"version lookup fails", func(m *Model, log *charAPILog) {
		m.state.APIVersion = ""
		log.answer("GET /api/version", http.StatusNotFound, "{\"error\":\"no version\",\"code\":5}")
	}, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[0], true, false, true)}
	}},
	{"one of two fails", nil, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[0], true, true, true), m5Write(a[2], false, false, false)}
	}},
	{"every write fails", nil, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[2], true, false, false), m5Write(model.App{Name: "ghost"}, true, false, false)}
	}},
	{"no writes", nil, func(a []model.App) []syncPolicyWrite { return nil }},
	{"locks already made", func(m *Model, _ *charAPILog) { m.syncPolicyLocks = newSyncPolicyTargetLocks() }, func(a []model.App) []syncPolicyWrite {
		return []syncPolicyWrite{m5Write(a[1], true, false, false)}
	}},
}

// TestChar_M5_SyncPolicyCmd builds each command, then changes the epoch, the
// server and the version before it runs: the command must use the values
// of the moment it was built (ADR-0003).
func TestChar_M5_SyncPolicyCmd(t *testing.T) {
	var b strings.Builder
	for _, c := range m5PolicyCmdCases {
		m, log, url := m5PolicyAPI(t)
		if c.setup != nil {
			c.setup(m, log)
		}
		writes := c.writes(m.state.Apps)
		text, cmd := m5Build(t, m, "syncPolicyCmd: "+c.name, func() tea.Cmd { return m.syncPolicyCmd(writes, 7) })
		m.switchEpoch = 99
		m.state.Server = &model.Server{BaseURL: "http://127.0.0.1:1", Token: "other"}
		m.state.APIVersion = "v0.0.1"
		run := charCmd(t, cmd, true)
		out := text + "cmd: " + run + "\nrequests:\n" + charIndent(log.String()+"-")
		b.WriteString(strings.ReplaceAll(out, url, "<srv>") + "\n")
	}
	m5Golden(t, "sync_policy_cmd", b.String())
}

// The version lookup waits for the target's lock, so a later save cannot
// write first.
func TestChar_M5_SyncPolicyCmd_LooksUpTheVersionUnderTheLock(t *testing.T) {
	m, log, _ := m5PolicyAPI(t)
	m.state.APIVersion = ""
	locks := newSyncPolicyTargetLocks()
	m.syncPolicyLocks = locks
	write := m5Write(m.state.Apps[3], true, false, false)
	key := []syncPolicyAppKey{syncPolicyKey(write.target)}
	locks.lockAll(key)
	cmd := m.syncPolicyCmd([]syncPolicyWrite{write}, 1)
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	time.Sleep(150 * time.Millisecond)
	if got := log.String(); got != "" {
		t.Fatalf("requests before the lock was free:\n%s", got)
	}
	locks.unlockAll(key)
	select {
	case msg := <-done:
		if _, ok := msg.(model.SyncPolicyCompletedMsg); !ok {
			t.Fatalf("got %#v", msg)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not finish")
	}
	if got := log.String(); !strings.HasPrefix(got, "GET /api/version\nPATCH /api/v1/applications/web") {
		t.Fatalf("requests:\n%s", got)
	}
}

// A completion from before a context switch is dropped.
func TestChar_M5_SyncPolicyCompleted_StaleEpochIsDropped(t *testing.T) {
	m := m5PolicyModel(t)
	m.switchEpoch = 3
	m.state.Modals.SyncPolicy.SaveSeq = 1
	targets := m.state.Modals.SyncPolicy.Targets
	applied := []model.SyncPolicyApplied{{Target: targets[0], Enabled: true}}
	got := charStep(t, m, model.SyncPolicyCompletedMsg{Targets: targets, Applied: applied, SaveSeq: 1, SwitchEpoch: 2})
	got += charStep(t, m, model.SyncPolicyErrorMsg{Targets: targets, Applied: applied, Error: "x", SaveSeq: 1, SwitchEpoch: 2})
	m5Golden(t, "sync_policy_stale", got)
}

func m5Applied(app model.App, enabled, prune, selfHeal bool) model.SyncPolicyApplied {
	return model.SyncPolicyApplied{Target: model.AppActionTarget{AppName: app.Name, AppNamespace: app.AppNamespace},
		Enabled: enabled, Prune: prune, SelfHeal: selfHeal}
}

func TestChar_M5_RememberSyncPolicy(t *testing.T) {
	m := m5Model()
	a := charApps()
	steps := []struct {
		name    string
		applied []model.SyncPolicyApplied
		seq     int
		before  func()
	}{
		{"nothing applied", nil, 1, nil},
		{"web in team-b only", []model.SyncPolicyApplied{m5Applied(a[3], true, true, false)}, 2, nil},
		{"the same save again", []model.SyncPolicyApplied{m5Applied(a[3], false, false, false)}, 2, nil},
		{"an older save", []model.SyncPolicyApplied{m5Applied(a[3], false, false, true)}, 1, nil},
		{"a newer save, web in both namespaces", []model.SyncPolicyApplied{m5Applied(a[0], true, false, true), m5Applied(a[3], false, true, true)}, 3, nil},
		{"the watch wrote api after the save started", []model.SyncPolicyApplied{m5Applied(a[1], true, true, true)}, 4, func() {
			key := syncPolicyKey(model.AppActionTarget{AppName: "api", AppNamespace: a[1].AppNamespace})
			m.syncPolicyIssuedAtWatch = map[syncPolicyIssueKey]int{{saveSeq: 4, app: key}: 1}
			m.syncPolicyWatchSeq = map[syncPolicyAppKey]int{key: 2}
		}},
		{"the watch wrote api before the save started", []model.SyncPolicyApplied{m5Applied(a[1], true, false, false)}, 5, func() {
			key := syncPolicyKey(model.AppActionTarget{AppName: "api", AppNamespace: a[1].AppNamespace})
			m.syncPolicyIssuedAtWatch[syncPolicyIssueKey{saveSeq: 5, app: key}] = 2
		}},
		{"an app that is not listed", []model.SyncPolicyApplied{m5Applied(model.App{Name: "ghost"}, true, true, true)}, 6, nil},
		{"web without a namespace matches neither", []model.SyncPolicyApplied{m5Applied(model.App{Name: "web"}, true, true, true)}, 7, nil},
		{"a save number of 0", []model.SyncPolicyApplied{m5Applied(a[2], false, true, false)}, 0, nil},
		{"a save number of 0 again", []model.SyncPolicyApplied{m5Applied(a[2], true, true, true)}, 0, nil},
	}
	var b strings.Builder
	for _, s := range steps {
		if s.before != nil {
			s.before()
		}
		// The index does not hold the policy: a rebuild shows only in Total.
		m.state.Index = model.BuildAppIndex(m.state.Apps)
		m.state.Index.Total = -1
		b.WriteString(m5Call(t, m, "rememberSyncPolicy: "+s.name, func() tea.Cmd {
			m.rememberSyncPolicy(s.applied, s.seq)
			return nil
		}, false))
	}
	m5Golden(t, "remember_sync_policy", b.String())
}

// m5AppList prints apps as name/namespace.
func m5AppList(apps []model.App) string {
	parts := make([]string, len(apps))
	for i, a := range apps {
		ns := "<nil>"
		if a.AppNamespace != nil {
			ns = *a.AppNamespace
		}
		parts[i] = a.Name + "/" + ns
	}
	return fmt.Sprintf("%d %v", len(apps), parts)
}

func TestChar_M5_SyncPolicyCommandMatches(t *testing.T) {
	m := m5Model()
	m.state.Apps = append(m.state.Apps, model.App{Name: "bare"})
	cases := map[string]string{
		"web":          "2 [web/team-a web/team-b]",
		"WEB":          "2 [web/team-a web/team-b]",
		"team-b/web":   "1 [web/team-b]",
		"TEAM-A/Web":   "1 [web/team-a]",
		"team-c/web":   "0 []",
		"argocd/api":   "1 [api/argocd]",
		"/web":         "0 []",
		"team-a/":      "0 []",
		"a/b/web":      "0 []",
		"bare":         "1 [bare/<nil>]",
		"x/bare":       "0 []",
		"worker":       "1 [worker/argocd]",
		"argocd/web":   "0 []",
		"":             "0 []",
		"team-b/web/x": "0 []",
	}
	keys := make([]string, 0, len(cases))
	for k := range cases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, arg := range keys {
		if got := m5AppList(m.syncPolicyCommandMatches(arg)); got != cases[arg] {
			t.Errorf("syncPolicyCommandMatches(%q) = %s, want %s", arg, got, cases[arg])
		}
	}
	if got := m.syncPolicyCommandMatches("ghost"); got != nil {
		t.Errorf("no match returns %#v, want nil", got)
	}
}

func TestChar_M5_AppsForSyncPolicy(t *testing.T) {
	type pick struct {
		name  string
		setup func(m *Model)
	}
	picks := []pick{
		{"apps view, selection of two names", func(m *Model) { m.state.Selections.SelectedApps = map[string]bool{"api": true, "worker": true} }},
		{"apps view, selection of a shared name", func(m *Model) { m.state.Selections.SelectedApps = map[string]bool{"web": true, "api": true} }},
		{"apps view, selection of an unknown name", func(m *Model) { m.state.Selections.SelectedApps = map[string]bool{"ghost": true} }},
		{"apps view, cursor on row 0", func(m *Model) { m.state.Navigation.SelectedIdx = 0 }},
		{"apps view, cursor on row 3", func(m *Model) { m.state.Navigation.SelectedIdx = 3 }},
		{"apps view, cursor past the list", func(m *Model) { m.state.Navigation.SelectedIdx = 9 }},
		{"apps view, cursor before the list", func(m *Model) { m.state.Navigation.SelectedIdx = -1 }},
		{"tree view of web in team-b", func(m *Model) {
			m.state.Navigation.View = model.ViewTree
			m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-b")}
		}},
		{"tree view ignores the selection", func(m *Model) {
			m.state.Navigation.View = model.ViewTree
			m.state.Selections.SelectedApps = map[string]bool{"api": true}
			m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-a")}
		}},
		{"tree view of an app no longer listed", func(m *Model) {
			m.state.Navigation.View = model.ViewTree
			m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: charStr("team-z")}
		}},
		{"tree view without an app", func(m *Model) { m.state.Navigation.View = model.ViewTree }},
		{"projects view", func(m *Model) { m.state.Navigation.View = model.ViewProjects }},
		{"projects view with a selection", func(m *Model) {
			m.state.Navigation.View = model.ViewProjects
			m.state.Selections.SelectedApps = map[string]bool{"api": true}
		}},
	}
	var b strings.Builder
	for _, p := range picks {
		m := m5Model()
		p.setup(m)
		apps, ambiguous := m.appsForSyncPolicy()
		fmt.Fprintf(&b, "%s: apps=%s nil=%t ambiguous=%q\n", p.name, m5AppList(apps), apps == nil, ambiguous)
	}
	m5Golden(t, "apps_for_sync_policy", b.String())
}

func TestChar_M5_SyncPolicyWrites(t *testing.T) {
	a := charApps()
	a[0].AutoSyncPrune = true
	a[3].AutoSyncSelfHeal = true
	targets := []model.AppActionTarget{
		{AppName: "web", AppNamespace: a[0].AppNamespace},
		{AppName: "worker", AppNamespace: a[2].AppNamespace},
		{AppName: "web", AppNamespace: a[3].AppNamespace},
		{AppName: "ghost"},
	}
	states := []model.SyncPolicyState{
		{Enabled: true, Prune: false, SelfHeal: true},
		{Enabled: false, EnabledMixed: true, Prune: true, SelfHeal: true},
		{Enabled: true, Prune: false, PruneMixed: true, SelfHeal: false},
		{Enabled: true, Prune: true, SelfHeal: false, SelfHealMixed: true},
		{EnabledMixed: true, PruneMixed: true, SelfHealMixed: true},
	}
	var b strings.Builder
	for i, st := range states {
		m := m5Model()
		m.state.Apps = a
		st.Targets = targets
		writes := m.syncPolicyWrites(&st)
		fmt.Fprintf(&b, "state %d: len=%d cap=%d\n", i, len(writes), cap(writes))
		for _, w := range writes {
			fmt.Fprintf(&b, "  %s/%s enabled=%t prune=%t selfHeal=%t\n", w.target.AppName, m5BoolStr(w.target.AppNamespace), w.enabled, w.prune, w.selfHeal)
		}
	}
	empty := m5Model().syncPolicyWrites(&model.SyncPolicyState{})
	fmt.Fprintf(&b, "no targets: nil=%t len=%d\n", empty == nil, len(empty))
	m5Golden(t, "sync_policy_writes", b.String())
}

func m5BoolStr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
