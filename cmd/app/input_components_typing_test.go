package main

import "testing"

func TestS4_OpeningABar_DropsLeftoverTextAndTakesTyping(t *testing.T) {
	m := s4Model(t)
	m.inputComponents.SetSearchValue("left")
	m.inputComponents.SetCommandValue("over")

	m.handleKeyMsg(charKey("/"))
	m.handleKeyMsg(charKey("w"))
	if got := m.inputComponents.GetSearchValue(); got != "w" {
		t.Errorf("the search bar holds %q after / and w, want w", got)
	}

	m.handleKeyMsg(charKey("enter"))
	m.handleKeyMsg(charKey(":"))
	m.handleKeyMsg(charKey("s"))
	if got := m.inputComponents.GetCommandValue(); got != "s" {
		t.Errorf("the command bar holds %q after : and s, want s", got)
	}
}

func TestS4_Enter_CompletesOnlyInputThatTheSuggestionContinues(t *testing.T) {
	m := s4Model(t)
	for typed, want := range map[string]string{
		"changel":    "changelog",
		"diff ap":    "diff api",
		"diff  ap":   "diff  ap",
		"events off": "events off",
		"zzz":        "zzz",
	} {
		if got := m.commandToRun(typed); got != want {
			t.Errorf("Enter on %q runs %q, want %q", typed, got, want)
		}
	}
}
