package main

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
)

var s7HelpColorsBeforeAnyTheme = map[string]color.Color{
	"title":     helpTitleColor,
	"section":   helpSectionColor,
	"highlight": helpHighlightColor,
	"text":      helpTextColor,
	"dim":       helpDimColor,
	"url":       helpUrlColor,
}

func TestS7_HelpColorsFallBackToTheTerminalPalette(t *testing.T) {
	want := map[string]color.Color{
		"title":     lipgloss.BrightCyan,
		"section":   lipgloss.BrightYellow,
		"highlight": lipgloss.BrightGreen,
		"text":      lipgloss.BrightWhite,
		"dim":       lipgloss.BrightBlack,
		"url":       lipgloss.BrightBlue,
	}
	for part, fallback := range want {
		if got := s7HelpColorsBeforeAnyTheme[part]; got != fallback {
			t.Errorf("%s: color %v, want %v", part, got, fallback)
		}
	}
}
