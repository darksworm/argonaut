package main

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestStartupWarningModal_NamesTheUnreadableConfigBeforeTheInvalidDefaultView(t *testing.T) {
	config, view := "config text", "view text"
	for _, tc := range []struct {
		name         string
		config, view *string
		title, text  string
	}{
		{"unreadable config", &config, nil, "Could not read config", config},
		{"invalid default_view", nil, &view, "Invalid default_view", view},
		{"both", &config, &view, "Could not read config", config},
	} {
		m := buildBaseModel(100, 30)
		m.state.Modals.ConfigLoadWarning, m.state.Modals.DefaultViewWarning = tc.config, tc.view

		out := stripANSI(m.renderDefaultViewWarningModal())

		if !strings.Contains(out, tc.title) || !strings.Contains(out, tc.text) {
			t.Errorf("%s: want title %q and text %q, got:\n%s", tc.name, tc.title, tc.text, out)
		}
	}
	if out := buildBaseModel(100, 30).renderDefaultViewWarningModal(); out != "" {
		t.Errorf("no warning: want an empty modal, got:\n%s", out)
	}
}

func TestStyleWarningBody_AccentsQuotedAndHintValuesAndDimsTheRest(t *testing.T) {
	tandemKeepTheme(t)
	applyTheme(tandemOwnColourPalette())
	accent := lipgloss.NewStyle().Foreground(cyanBright).Bold(true)
	dim := lipgloss.NewStyle().Foreground(dimColor)
	text := lipgloss.NewStyle().Foreground(whiteBright)

	got := strings.Split(styleWarningBody("Unknown view \"foobar\" here\nValid options: apps, clusters\nExample: default_view\nFalling back to apps"), "\n")

	want := []string{
		text.Render("Unknown view ") + accent.Render("\"foobar\"") + text.Render(" here"),
		dim.Render("Valid options:") + accent.Render(" apps, clusters"),
		dim.Render("Example:") + accent.Render(" default_view"),
		dim.Render("Falling back to apps"),
	}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Errorf("line %d: got %q, want %q", i, got, want[i])
		}
	}
}
