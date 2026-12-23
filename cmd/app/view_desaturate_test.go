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

func containsDimFG(s string) bool {
	dimAs256Color, dimAs16Color := "\x1b[38;5;8m", "\x1b[90m"
	return strings.Contains(s, dimAs256Color) || strings.Contains(s, dimAs16Color)
}

func TestDesaturateANSI_PlainLineDimmed(t *testing.T) {
	out := desaturateANSI("hello world")
	if !containsDimFG(out) {
		t.Fatalf("expected plain line to be dimmed, got %q", out)
	}
	if !strings.Contains(out, "hello world") {
		t.Fatalf("expected text to be preserved, got %q", out)
	}
}

func TestDesaturateANSI_OnlyForegroundSegmentDimmed(t *testing.T) {
	yellow := lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Render("warning")
	out := desaturateANSI(yellow)
	if !containsDimFG(out) {
		t.Fatalf("expected fg-only segment to be dimmed, got %q", out)
	}
	if strings.Contains(out, "\x1b[38;5;11m") || strings.Contains(out, "\x1b[33m") {
		t.Fatalf("expected original yellow fg to be stripped, got %q", out)
	}
}

func TestDesaturateANSI_BackgroundSegmentPreserved(t *testing.T) {
	bg := lipgloss.NewStyle().
		Background(lipgloss.Color("13")).
		Foreground(lipgloss.Color("0")).
		Render(":upgrade")
	out := desaturateANSI(bg)
	if !bgColorRE.MatchString(out) {
		t.Fatalf("expected bg-styled segment to retain its background, got %q", out)
	}
}

func TestDesaturateANSI_MixedSegmentsOnSameLine(t *testing.T) {
	plain := "Ready • "
	styled := lipgloss.NewStyle().
		Background(lipgloss.Color("13")).
		Foreground(lipgloss.Color("15")).
		Render(":upgrade")
	tail := " • 1/12"
	line := plain + styled + tail

	out := desaturateANSI(line)

	if !bgColorRE.MatchString(out) {
		t.Fatalf("expected styled :upgrade token to keep its background, got %q", out)
	}
	if !containsDimFG(out) {
		t.Fatalf("expected non-bg portions to be dimmed, got %q", out)
	}
	for _, want := range []string{"Ready", ":upgrade", "1/12"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q to survive desaturation, got %q", want, out)
		}
	}
}

func TestDesaturateANSI_TreeRowPrefixDimmedSelectionPreserved(t *testing.T) {
	prefix := lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Render("  ├─ ")
	bg := lipgloss.NewStyle().Background(lipgloss.Color("13")).Foreground(lipgloss.Color("0"))
	kind := bg.Render("Pod")
	name := bg.Render(" [my-pod]")
	line := prefix + kind + name

	out := desaturateANSI(line)

	if !bgColorRE.MatchString(out) {
		t.Fatalf("expected selected row's bg highlight to survive, got %q", out)
	}
	if !containsDimFG(out) {
		t.Fatalf("expected non-bg prefix to be dimmed, got %q", out)
	}
	if !strings.Contains(out, "├─") || !strings.Contains(out, "[my-pod]") {
		t.Fatalf("expected text content to be preserved, got %q", out)
	}
}

func TestDesaturateANSI_PreservesNewlines(t *testing.T) {
	in := "alpha\nbeta\ngamma"
	out := desaturateANSI(in)
	if got := strings.Count(out, "\n"); got != 2 {
		t.Fatalf("expected 2 newlines preserved, got %d in %q", got, out)
	}
}

func TestRender_AppsList_SyncModal_DesaturatesNonSelected(t *testing.T) {
	m := buildTestModelWithApps(100, 30)
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.SelectedApps = map[string]bool{"app-b": true}
	m.state.Mode = model.ModeConfirmSync

	if !m.willDesaturateBase() {
		t.Fatalf("expected willDesaturateBase to be true under ModeConfirmSync")
	}

	listOut := m.renderListView(10)
	desaturated := desaturateANSI(listOut)

	for _, line := range strings.Split(desaturated, "\n") {
		if !strings.Contains(line, "app-a") {
			continue
		}
		if bgColorRE.MatchString(line) {
			t.Fatalf("cursor row (app-a) should not retain bg under desaturating modal: %q", line)
		}
	}

	foundSelectedHighlight := false
	for _, line := range strings.Split(desaturated, "\n") {
		if strings.Contains(line, "app-b") && bgColorRE.MatchString(line) {
			foundSelectedHighlight = true
			break
		}
	}
	if !foundSelectedHighlight {
		t.Fatalf("selected row (app-b) should retain bg highlight; output=\n%s", desaturated)
	}

	for _, line := range strings.Split(desaturated, "\n") {
		if !strings.Contains(line, "app-a") {
			continue
		}
		for _, healthyGreen := range []string{"\x1b[38;5;10m", "\x1b[92m"} {
			if strings.Contains(line, healthyGreen) {
				t.Fatalf("cursor row should not retain status fg %q after desaturation: %q", healthyGreen, line)
			}
		}
	}
}

func TestClipAnsiToWidth_ClosesOpenSGR(t *testing.T) {
	bg := lipgloss.NewStyle().Background(lipgloss.Color("13")).Render("highlighted row content beyond panel width")
	clipped := clipAnsiToWidth(bg, 10)
	if !strings.HasSuffix(clipped, "\x1b[m") && !strings.HasSuffix(clipped, "\x1b[0m") {
		t.Fatalf("clipped output must end with an SGR reset to prevent style bleed; got %q", clipped)
	}
}

func TestClipAnsiToWidth_PlainStringUntouched(t *testing.T) {
	out := clipAnsiToWidth("hello world", 5)
	if out != "hello" {
		t.Fatalf("expected exact clip to %q, got %q", "hello", out)
	}
}

func TestRender_AppsList_SyncModal_NoColorLeaks_RealTheme(t *testing.T) {
	palette, ok := theme.Get("nord")
	if !ok {
		t.Skip("nord theme not available")
	}
	charKeepTheme(t)
	applyTheme(palette)

	m := buildTestModelWithApps(100, 30)
	m.applyThemeToModel()
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.SelectedApps = map[string]bool{"app-b": true}
	m.state.UI.RefreshFlashApps = map[string]bool{"app-c": true}
	m.state.Mode = model.ModeConfirmSync

	out := m.renderMainLayout()

	saturatedSGRs := []string{
		truecolorForegroundParams(palette.Success),
		truecolorForegroundParams(palette.Danger),
		truecolorForegroundParams(palette.Warning),
	}

	for i, line := range strings.Split(out, "\n") {
		plain := stripANSI(line)
		if strings.Contains(plain, "app-b") {
			continue
		}
		if strings.Contains(plain, "Sync") && strings.Contains(plain, "?") {
			continue
		}
		if strings.Contains(plain, "Confirm") || strings.Contains(plain, "[Sync]") {
			continue
		}
		badgeKeepsItsColours := strings.Contains(plain, "Argonaut")
		if badgeKeepsItsColours {
			continue
		}
		for _, sgr := range saturatedSGRs {
			if strings.Contains(line, sgr) {
				t.Errorf("line %d carries saturated truecolor fg %q under sync modal: %q", i, sgr, line)
			}
		}
	}
}

func TestSegmentHasBgColor_TruecolorFgFalsePositives(t *testing.T) {
	fgOnly := []string{
		"\x1b[38;2;191;97;106m",
		"\x1b[38;2;220;50;47m",
		"\x1b[38;2;166;226;46m",
		"\x1b[38;2;158;206;106m",
		"\x1b[38;2;76;86;106m",
		"\x1b[1;38;2;163;190;140m",
		"\x1b[33m", "\x1b[1;33m", "\x1b[38;5;10m",
	}
	for _, c := range fgOnly {
		if segmentHasBgColor(c) {
			t.Errorf("expected fg-only SGR to NOT be classified as bg (an RGB value like 47 or 106 is no background code): %q", c)
		}
	}
	bgPresent := []string{
		"\x1b[40m", "\x1b[42m", "\x1b[47m",
		"\x1b[100m", "\x1b[105m", "\x1b[107m",
		"\x1b[48;5;235m",
		"\x1b[48;2;30;30;80m",
		"\x1b[97;48;2;30;30;80m",
		"\x1b[38;2;255;255;255;48;2;30;30;80m",
	}
	for _, c := range bgPresent {
		if !segmentHasBgColor(c) {
			t.Errorf("expected bg SGR to be classified as bg: %q", c)
		}
	}
}

func TestDesaturateANSI_AllPaletteColorsCollapseToDim(t *testing.T) {
	charKeepTheme(t)

	extractFgSGR := func(s string) string {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			return ""
		}
		j := strings.Index(s[i:], "m")
		if j < 0 {
			return ""
		}
		return s[i : i+j+1]
	}

	type field struct {
		name string
		get  func(p theme.Palette) color.Color
	}
	fields := []field{
		{"Accent", func(p theme.Palette) color.Color { return p.Accent }},
		{"Warning", func(p theme.Palette) color.Color { return p.Warning }},
		{"Dim", func(p theme.Palette) color.Color { return p.Dim }},
		{"Success", func(p theme.Palette) color.Color { return p.Success }},
		{"Danger", func(p theme.Palette) color.Color { return p.Danger }},
		{"Progress", func(p theme.Palette) color.Color { return p.Progress }},
		{"Unknown", func(p theme.Palette) color.Color { return p.Unknown }},
		{"Info", func(p theme.Palette) color.Color { return p.Info }},
		{"Text", func(p theme.Palette) color.Color { return p.Text }},
		{"Gray", func(p theme.Palette) color.Color { return p.Gray }},
	}

	for _, themeName := range []string{
		"nord", "dracula", "solarized-light", "solarized-dark",
		"monokai", "tokyo-night", "gruvbox-dark", "gruvbox-light",
		"one-dark", "one-light",
	} {
		palette, ok := theme.Get(themeName)
		if !ok {
			continue
		}
		t.Run(themeName, func(t *testing.T) {
			applyTheme(palette)
			expected := extractFgSGR(lipgloss.NewStyle().Foreground(dimColor).Render("X"))
			if expected == "" {
				t.Fatalf("could not derive expected dim SGR for theme %s", themeName)
			}
			for _, f := range fields {
				c := f.get(palette)
				if c == nil {
					continue
				}
				styled := lipgloss.NewStyle().Foreground(c).Render("Healthy")
				out := desaturateANSI(styled)
				got := extractFgSGR(out)
				if got != expected {
					t.Errorf("theme=%s field=%s: fg-only color survived desaturation\n  input  = %q\n  output = %q\n  expected fg SGR = %q\n  got fg SGR      = %q",
						themeName, f.name, styled, out, expected, got)
				}
				if !strings.Contains(out, "Healthy") {
					t.Errorf("theme=%s field=%s: visible text lost: %q", themeName, f.name, out)
				}
			}
		})
	}
}

func TestRender_TreeUnderModal_AllThemes_NoStatusColorLeak(t *testing.T) {
	charKeepTheme(t)

	themes := []string{"nord", "dracula", "solarized-light", "solarized-dark", "monokai", "tokyo-night", "gruvbox-dark", "gruvbox-light", "one-dark", "one-light"}
	for _, name := range themes {
		palette, ok := theme.Get(name)
		if !ok {
			continue
		}
		t.Run(name, func(t *testing.T) {
			applyTheme(palette)
			m := buildBaseModel(120, 30)
			m.applyThemeToModel()
			m.state.Navigation.View = model.ViewTree
			m.state.Mode = model.ModeConfirmSync

			out := m.renderMainLayout()

			banned := []string{}
			if palette.Success != nil {
				banned = append(banned, truecolorForegroundParams(palette.Success))
			}
			if palette.Danger != nil {
				banned = append(banned, truecolorForegroundParams(palette.Danger))
			}
			for _, line := range strings.Split(out, "\n") {
				plain := stripANSI(line)
				badgeKeepsItsColours := strings.Contains(plain, "Argonaut")
				if badgeKeepsItsColours {
					continue
				}
				for _, b := range banned {
					if strings.Contains(line, b) {
						t.Errorf("theme %s: tree base under modal still carries banned saturated SGR %q in line: %q", name, b, line)
					}
				}
			}
		})
	}
}

func truecolorForegroundParams(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func TestRender_AppsList_SyncModal_NoColorLeaks(t *testing.T) {
	m := buildTestModelWithApps(100, 30)
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.SelectedApps = map[string]bool{"app-b": true}
	m.state.UI.RefreshFlashApps = map[string]bool{"app-c": true}
	m.state.Mode = model.ModeConfirmSync

	out := m.renderMainLayout()

	saturatedFG := map[string]string{
		"\x1b[32m": "green", "\x1b[92m": "green", "\x1b[38;5;10m": "green",
		"\x1b[31m": "red", "\x1b[91m": "red", "\x1b[38;5;9m": "red",
		"\x1b[33m": "yellow", "\x1b[93m": "yellow", "\x1b[38;5;11m": "yellow",
	}

	for i, line := range strings.Split(out, "\n") {
		plain := stripANSI(line)
		if strings.Contains(plain, "Sync") && strings.Contains(plain, "?") {
			continue
		}
		if strings.Contains(plain, "Confirm") || strings.Contains(plain, "y/n") || strings.Contains(plain, "[Sync]") {
			continue
		}
		isSelectedRow := strings.Contains(plain, "app-b")
		if isSelectedRow {
			continue
		}
		for sgr, colour := range saturatedFG {
			if strings.Contains(line, sgr) {
				t.Errorf("line %d carries saturated %s fg %q under sync modal: %q", i, colour, sgr, line)
			}
		}
	}
}

func TestWillDesaturateBase_TogglesWithModalState(t *testing.T) {
	m := buildTestModelWithApps(80, 24)
	if m.willDesaturateBase() {
		t.Fatal("expected false in normal mode")
	}
	m.state.Mode = model.ModeConfirmSync
	if !m.willDesaturateBase() {
		t.Fatal("expected true under ModeConfirmSync")
	}
	m.state.Mode = model.ModeNormal
	m.state.Modals.ConfirmSyncLoading = true
	if !m.willDesaturateBase() {
		t.Fatal("expected true while ConfirmSyncLoading")
	}
}
