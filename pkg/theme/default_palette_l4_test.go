package theme

import (
	"image/color"
	"reflect"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/config"
)

func TestL4_DefaultPaletteKeepsTheStockANSIColours(t *testing.T) {
	want := Palette{
		Accent:           lipgloss.Color("13"),
		Warning:          lipgloss.Color("11"),
		Dim:              lipgloss.Color("8"),
		Success:          lipgloss.Color("10"),
		Danger:           lipgloss.Color("9"),
		Progress:         lipgloss.Color("11"),
		Unknown:          lipgloss.Color("8"),
		Info:             lipgloss.Color("14"),
		Text:             lipgloss.Color("15"),
		Gray:             lipgloss.Color("8"),
		SelectedBG:       lipgloss.Color("13"),
		CursorSelectedBG: lipgloss.Color("14"),
		CursorBG:         lipgloss.Color("14"),
		Border:           lipgloss.Color("13"),
		MutedBG:          lipgloss.Color("238"),
		ShadeBG:          lipgloss.Color("240"),
		DarkBG:           lipgloss.Color("0"),
	}
	if got := Default(); !reflect.DeepEqual(got, want) {
		t.Errorf("Default() = %+v, want %+v", got, want)
	}
}

func TestL4_FromNameWithoutTheDefaultPresetReturnsTheStockPalette(t *testing.T) {
	preset := presets[config.DefaultThemeName]
	delete(presets, config.DefaultThemeName)
	t.Cleanup(func() { presets[config.DefaultThemeName] = preset })
	if got := FromName("no-such-theme"); !reflect.DeepEqual(got, Default()) {
		t.Errorf("FromName = %+v, want the stock palette", got)
	}
}

func TestL4_InheritTerminalPresetUsesOnlyTheTerminalsOwnPalette(t *testing.T) {
	palette := reflect.ValueOf(presets["inherit-terminal"])
	rgb := reflect.TypeOf(lipgloss.Color("#123456"))
	for i := range palette.NumField() {
		if palette.Field(i).Elem().Type() == rgb {
			t.Errorf("%s is a fixed RGB colour, want an ANSI index", palette.Type().Field(i).Name)
		}
	}
}

func TestL4_ColorblindSafePresetUsesTheOkabeItoHues(t *testing.T) {
	p := presets["colorblind-safe"]
	for name, c := range map[string]struct {
		got  color.Color
		want string
	}{
		"reddish purple": {p.Accent, "#cc79a7"},
		"yellow":         {p.Warning, "#f0e442"},
		"bluish green":   {p.Success, "#009e73"},
		"vermillion":     {p.Danger, "#d55e00"},
		"sky blue":       {p.Info, "#56b4e9"},
	} {
		if c.got != lipgloss.Color(c.want) {
			t.Errorf("%s = %v, want %s", name, c.got, c.want)
		}
	}
}
