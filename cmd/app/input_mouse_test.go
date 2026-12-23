package main

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestMouseSelectionStart_ForcesFullRepaint(t *testing.T) {
	m := buildEventsPaneTestModel()

	_, cmd := m.handleMouseClickMsg(tea.MouseClickMsg{Button: tea.MouseLeft, X: 3, Y: 2})

	if cmd == nil {
		t.Fatal("expected a command forcing the full repaint, a partial one keeps stale rows after a resize glitch")
	}
	if got, want := reflect.TypeOf(cmd()), reflect.TypeOf(tea.ClearScreen()); got != want {
		t.Errorf("expected a ClearScreen message, got %v", got)
	}
}

func TestMouseRightClick_DoesNotRepaint(t *testing.T) {
	m := buildEventsPaneTestModel()

	_, cmd := m.handleMouseClickMsg(tea.MouseClickMsg{Button: tea.MouseRight, X: 3, Y: 2})

	if cmd != nil {
		t.Error("expected no repaint on non-selection clicks")
	}
}
