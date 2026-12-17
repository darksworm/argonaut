package main

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

// ANSI escape sequence pattern
// ansiPattern matches CSI sequences (colours, cursor moves) and OSC
// sequences such as hyperlinks, which end in BEL or ESC \.
var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// stripANSI removes all ANSI escape sequences from a string.
func stripANSI(s string) string {
	return ansiPattern.ReplaceAllString(s, "")
}

// splitIntoLines splits content into lines and returns them.
func splitIntoLines(content string) []string {
	return strings.Split(content, "\n")
}

// storeRenderedContent extracts plain text lines from rendered content
// and stores them for text selection extraction.
func (m *Model) storeRenderedContent(content string) {
	plainContent := stripANSI(content)
	m.lastRenderedLines = splitIntoLines(plainContent)
}

// Selection highlight style
var selectionStyle = lipgloss.NewStyle().Reverse(true)

// applySelectionHighlight overlays selection highlighting on rendered content.
func (m *Model) applySelectionHighlight(content string) string {
	if m.selection == nil || m.selection.IsEmpty() {
		return content
	}

	lines := strings.Split(content, "\n")
	var bounds selectionBounds
	bounds.startRow, bounds.startCol, bounds.endRow, bounds.endCol = m.selection.GetBounds()

	for row := bounds.startRow; row <= bounds.endRow && row < len(lines); row++ {
		lines[row] = highlightSelectedPart(lines[row], row, bounds)
	}

	return strings.Join(lines, "\n")
}

// selectionBounds is a normalized selection: rows and rune columns.
type selectionBounds struct {
	startRow, startCol, endRow, endCol int
}

// columns returns the selected rune columns [colStart, colEnd) of a row
// whose plain text is width runes long, clamped to the line.
func (b selectionBounds) columns(row, width int) (colStart, colEnd int) {
	colStart, colEnd = 0, width
	if row == b.startRow {
		colStart = b.startCol
	}
	if row == b.endRow {
		colEnd = b.endCol
	}
	return min(colStart, width), min(colEnd, width)
}

// highlightSelectedPart returns line with its selected columns highlighted,
// or line unchanged when the row has no selected column.
func highlightSelectedPart(line string, row int, bounds selectionBounds) string {
	plainRunes := []rune(stripANSI(line))
	colStart, colEnd := bounds.columns(row, len(plainRunes))
	if colStart >= colEnd {
		return line
	}

	// For simple highlighting, we replace the line with a version
	// that has the selection portion highlighted.
	// This is a simplified approach that works with plain text.
	// For fully styled content, we'd need more complex ANSI parsing.
	before := string(plainRunes[:colStart])
	selected := string(plainRunes[colStart:colEnd])
	after := string(plainRunes[colEnd:])
	return before + selectionStyle.Render(selected) + after
}
