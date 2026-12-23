package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/config"
)

type Palette struct {
	Accent  color.Color
	Warning color.Color
	Dim     color.Color

	Success  color.Color
	Danger   color.Color
	Progress color.Color
	Unknown  color.Color

	Info color.Color
	Text color.Color
	Gray color.Color

	SelectedBG       color.Color
	CursorSelectedBG color.Color
	CursorBG         color.Color
	Border           color.Color

	MutedBG color.Color
	ShadeBG color.Color
	DarkBG  color.Color
}

func NewPalette(
	accent, warning, dim color.Color,
	success, danger, progress, unknown color.Color,
	info, text, gray color.Color,
	selectedBG, cursorSelectedBG, cursorBG, border color.Color,
	mutedBG, shadeBG, darkBG color.Color,
) Palette {
	return Palette{
		Accent:           accent,
		Warning:          warning,
		Dim:              dim,
		Success:          success,
		Danger:           danger,
		Progress:         progress,
		Unknown:          unknown,
		Info:             info,
		Text:             text,
		Gray:             gray,
		SelectedBG:       selectedBG,
		CursorSelectedBG: cursorSelectedBG,
		CursorBG:         cursorBG,
		Border:           border,
		MutedBG:          mutedBG,
		ShadeBG:          shadeBG,
		DarkBG:           darkBG,
	}
}

func Default() Palette {
	return NewPalette(
		lipgloss.Color("13"), lipgloss.Color("11"), lipgloss.Color("8"),
		lipgloss.Color("10"), lipgloss.Color("9"), lipgloss.Color("11"), lipgloss.Color("8"),
		lipgloss.Color("14"), lipgloss.Color("15"), lipgloss.Color("8"),
		lipgloss.Color("13"), lipgloss.Color("14"), lipgloss.Color("14"), lipgloss.Color("13"),
		lipgloss.Color("238"), lipgloss.Color("240"), lipgloss.Color("0"),
	)
}

func FromConfig(cfg *config.ArgonautConfig) Palette {
	var base Palette

	base = FromName(cfg.Appearance.Theme)

	if cfg.Appearance.Overrides != nil {
		base = applyOverrides(base, cfg.Appearance.Overrides)
	}

	return base
}

func applyOverrides(base Palette, overrides map[string]string) Palette {
	for key, value := range overrides {
		c := lipgloss.Color(value)
		if set, ok := overrideSetters[key]; ok {
			set(&base, c)
		}
	}
	return base
}

var overrideSetters = map[string]func(p *Palette, c color.Color){
	"accent": func(p *Palette, c color.Color) {
		p.Accent = c
		p.SelectedBG = c
	},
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

func GetAvailableThemes() []string {
	return Names()
}
