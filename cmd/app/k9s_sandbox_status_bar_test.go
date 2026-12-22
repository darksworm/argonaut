//go:build unix

package main

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

const (
	s7SaveCursor    = "\x1b7"
	s7ToRow10       = "\x1b[10;1H"
	s7ClearLine     = "\x1b[2K"
	s7WhiteOnBlue31 = "\x1b[48;5;31;97m"
	s7ResetColors   = "\x1b[0m"
	s7RestoreCursor = "\x1b8"
)

func TestS7_StatusBarFillsTheLastRowAndPutsTheCursorBack(t *testing.T) {
	text := " Argonaut » k9s" + strings.Repeat(" ", 12) + ":q to return "
	if width := lipgloss.Width(text); width != 40 {
		t.Fatalf("the expected text is %d cells wide, want 40", width)
	}
	want := s7SaveCursor + s7ToRow10 + s7ClearLine + s7WhiteOnBlue31 + text + s7ResetColors + s7RestoreCursor
	if got := string(buildStatusBarSequence(10, 40, K9sResourceParams{})); got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}
