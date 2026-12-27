package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

func TestCommandBar_StaysOpenAndNamesTheUnknownValue(t *testing.T) {
	for command, want := range map[string]string{
		"cluster nope":   "(Unknown cluster: nope)",
		"namespace nope": "(Unknown namespace: nope)",
		"ns nope":        "(Unknown namespace: nope)",
		"project nope":   "(Unknown project: nope)",
		"appset nope":    "(Unknown ApplicationSet: nope)",
		"theme nope":     "(Unknown theme: nope)",
		"THEME nope":     "(Unknown theme: nope)",
	} {
		t.Run(command, func(t *testing.T) {
			m, _ := namedTerminateListModel(t)

			s4Enter(m, command)

			expectOpenCommandBar(t, m, "⚠ "+command+" "+want)
		})
	}
}

func TestCommandBar_StaysOpenAndShowsTheAllowedFormOfTheCommand(t *testing.T) {
	const (
		sortForm      = "(use :sort name|sync|health asc|desc)"
		eventsForm    = "(use :events on|off [always])"
		deltaHintForm = "(use :delta-hint on|off)"
	)
	for command, want := range map[string]string{
		"sort nope":           sortForm,
		"sort name nope":      sortForm,
		"sort name asc extra": sortForm,
		"events":              eventsForm,
		"events nope":         eventsForm,
		"events on nope":      eventsForm,
		"eve":                 eventsForm,
		"event":               eventsForm,
		"delta-hint":          deltaHintForm,
		"delta":               deltaHintForm,
		"delta-hint nope":     deltaHintForm,
		"delta-hint on extra": deltaHintForm,
	} {
		t.Run(command, func(t *testing.T) {
			m, _ := namedTerminateListModel(t)

			s4Enter(m, command)

			expectOpenCommandBar(t, m, "⚠ "+command)
			expectOpenCommandBar(t, m, want)
		})
	}
}

func TestCommandBar_CutsEveryReasonToStayOnOneLine(t *testing.T) {
	const longValue = "payments-gateway-production-eu-west-1-blue"
	for command, want := range map[string]string{
		"zzz " + longValue:     "(unknown command, see...)",
		"cluster " + longValue: "(Unknown cluster:...)",
		"sort " + longValue:    "(use :sort name|sync...)",
	} {
		t.Run(command, func(t *testing.T) {
			m, _ := namedTerminateListModel(t)
			m.state.Terminal.Cols = 80

			s4Enter(m, command)

			expectOpenCommandBar(t, m, "⚠ "+command+" "+want)
			if got := lipgloss.Height(m.renderEnhancedCommandBar()); got != 3 {
				t.Errorf("want 1 line of text between 2 borders, got %d lines", got)
			}
		})
	}
}

func TestCommandBar_CutsAReasonOnlyBetweenWholeCharacters(t *testing.T) {
	m, _ := namedTerminateListModel(t)
	for cols := 40; cols <= 80; cols++ {
		m.state.Terminal.Cols = cols

		s4Enter(m, "theme "+strings.Repeat("界", 10))

		if bar := m.renderEnhancedCommandBar(); !utf8.ValidString(bar) {
			t.Errorf("at %d columns the bar holds a part of a character: %q", cols, stripANSI(bar))
		}
	}
}
