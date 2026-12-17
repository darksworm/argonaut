package theme

import (
	"fmt"
	"image/color"
	"reflect"
	"testing"

	"charm.land/lipgloss/v2"
)

// p13Base gives every field its own colour, so a value written to the wrong
// field shows up.
func p13Base() Palette {
	c := func(i int) color.Color { return lipgloss.Color(fmt.Sprintf("#0000%02d", i)) }
	return NewPalette(c(1), c(2), c(3), c(4), c(5), c(6), c(7), c(8), c(9), c(10),
		c(11), c(12), c(13), c(14), c(15), c(16), c(17))
}

// p13Setters lists, for each override key, the fields it is expected to set.
func p13Setters() map[string]func(p *Palette, c color.Color) {
	return map[string]func(p *Palette, c color.Color){
		"accent":             func(p *Palette, c color.Color) { p.Accent, p.SelectedBG = c, c },
		"warning":            func(p *Palette, c color.Color) { p.Warning = c },
		"dim":                func(p *Palette, c color.Color) { p.Dim = c },
		"success":            func(p *Palette, c color.Color) { p.Success = c },
		"danger":             func(p *Palette, c color.Color) { p.Danger = c },
		"progress":           func(p *Palette, c color.Color) { p.Progress = c },
		"unknown":            func(p *Palette, c color.Color) { p.Unknown = c },
		"info":               func(p *Palette, c color.Color) { p.Info = c },
		"text":               func(p *Palette, c color.Color) { p.Text = c },
		"gray":               func(p *Palette, c color.Color) { p.Gray = c },
		"selected_bg":        func(p *Palette, c color.Color) { p.SelectedBG = c },
		"cursor_selected_bg": func(p *Palette, c color.Color) { p.CursorSelectedBG = c },
		"cursor_bg":          func(p *Palette, c color.Color) { p.CursorBG = c },
		"border":             func(p *Palette, c color.Color) { p.Border = c },
		"muted_bg":           func(p *Palette, c color.Color) { p.MutedBG = c },
		"shade_bg":           func(p *Palette, c color.Color) { p.ShadeBG = c },
		"dark_bg":            func(p *Palette, c color.Color) { p.DarkBG = c },
	}
}

func p13SamePalette(t *testing.T, got, want Palette) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got: %+v\nwant: %+v", got, want)
	}
}

func TestChar_P13_ThemeEachOverrideKey(t *testing.T) {
	for key, set := range p13Setters() {
		for _, value := range []string{"#abcdef", "201", "", "not-a-colour"} {
			t.Run(fmt.Sprintf("%s=%q", key, value), func(t *testing.T) {
				want := p13Base()
				set(&want, lipgloss.Color(value))
				p13SamePalette(t, applyOverrides(p13Base(), map[string]string{key: value}), want)
			})
		}
	}
}

func TestChar_P13_ThemeAllKeysButSelectedBG(t *testing.T) {
	overrides := map[string]string{}
	want := p13Base()
	i := 0
	for key, set := range p13Setters() {
		if key == "selected_bg" {
			continue
		}
		i++
		value := fmt.Sprintf("#ff00%02d", i)
		overrides[key] = value
		set(&want, lipgloss.Color(value))
	}
	p13SamePalette(t, applyOverrides(p13Base(), overrides), want)
}

func TestChar_P13_ThemeIgnoresUnknownAndEmpty(t *testing.T) {
	cases := map[string]map[string]string{
		"nil":            nil,
		"empty":          {},
		"unknown keys":   {"Accent": "#111111", "selectedBG": "#222222", "": "#333333", "accent ": "#444444", "background": "#555555"},
		"case sensitive": {"WARNING": "#666666", "Dark_BG": "#777777"},
	}
	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			p13SamePalette(t, applyOverrides(p13Base(), overrides), p13Base())
		})
	}
}

func TestChar_P13_ThemeUnknownKeyBesideKnownKey(t *testing.T) {
	want := p13Base()
	want.Border = lipgloss.Color("#123456")
	got := applyOverrides(p13Base(), map[string]string{"bogus": "#999999", "border": "#123456"})
	p13SamePalette(t, got, want)
}

// With both "accent" and "selected_bg", SelectedBG depends on Go's random map
// order: either value can win. Pinned as it is.
func TestChar_P13_ThemeAccentAndSelectedBGRace(t *testing.T) {
	accent, selected := lipgloss.Color("#aa0000"), lipgloss.Color("#00bb00")
	seen := map[string]int{}
	for i := 0; i < 400; i++ {
		got := applyOverrides(p13Base(), map[string]string{"accent": "#aa0000", "selected_bg": "#00bb00"})
		want := p13Base()
		want.Accent = accent
		want.SelectedBG = got.SelectedBG
		p13SamePalette(t, got, want)
		switch {
		case reflect.DeepEqual(got.SelectedBG, accent):
			seen["accent"]++
		case reflect.DeepEqual(got.SelectedBG, selected):
			seen["selected_bg"]++
		default:
			t.Fatalf("SelectedBG = %v, want one of the two overrides", got.SelectedBG)
		}
	}
	if seen["accent"] == 0 || seen["selected_bg"] == 0 {
		t.Errorf("want both outcomes over 400 calls, saw %v", seen)
	}
}
