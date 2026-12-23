package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestL7_GInADiffShowsItsLastLineHoweverLongTheDiffIs(t *testing.T) {
	m := tandemModel()
	content := append(slices.Repeat([]string{"line"}, 100_000), "the last line")
	m.state.Mode = model.ModeDiff
	m.state.Diff = &model.DiffState{Title: "web", Content: content}

	m.handleKeyMsg(charKey("G"))

	if view := stripANSI(m.renderDiffView()); !strings.Contains(view, "the last line") {
		t.Errorf("the last line is not on screen after G:\n%s", view)
	}
}

func TestL7_HelpScrollsFromItsLastRowAfterTheTerminalGrew(t *testing.T) {
	pinDiffTool(t, false)
	m := pressHelpKeys(t, helpModel(60, 10), "G")
	m.state.Terminal.Rows = 16

	m = pressHelpKeys(t, m, "k")

	if got, want := m.state.Modals.HelpScrollOffset, m.helpMaxScroll()-1; got != want || want < 1 {
		t.Errorf("k scrolls the help to row %d, want %d", got, want)
	}
}
