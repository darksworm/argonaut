package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestS4_Inputs_TakeTwoHundredCharacters(t *testing.T) {
	ic := NewInputComponents()
	long := strings.Repeat("x", 201)
	ic.SetSearchValue(long)
	ic.SetCommandValue(long)
	if search, command := len(ic.GetSearchValue()), len(ic.GetCommandValue()); search != 200 || command != 200 {
		t.Errorf("the search input keeps %d characters and the command input %d, want 200 each", search, command)
	}
}

func TestS4_CommandBar_InputFillsTheRowInsideBorderAndPadding(t *testing.T) {
	for cols, want := range map[int]int{0: 5, 10: 5, 11: 5, 12: 6, 40: 34, 80: 74} {
		m := s4Model(t)
		m.state.Terminal.Cols = cols
		m.state.Mode = model.ModeCommand
		m.renderEnhancedCommandBar()
		if got := m.inputComponents.commandInput.Width(); got != want {
			t.Errorf("%d columns: the command input is %d wide, want %d", cols, got, want)
		}
	}
}
