package main

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

func stripANSI(s string) string {
	return ansiPattern.ReplaceAllString(s, "")
}

func splitIntoLines(content string) []string {
	return strings.Split(content, "\n")
}

func (m *Model) storeRenderedContent(content string) {
	plainContent := stripANSI(content)
	m.lastRenderedLines = splitIntoLines(plainContent)
}

var selectionStyle = lipgloss.NewStyle().Reverse(true)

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

type selectionBounds struct {
	startRow, startCol, endRow, endCol int
}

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

func highlightSelectedPart(line string, row int, bounds selectionBounds) string {
	plainRunes := []rune(stripANSI(line))
	colStart, colEnd := bounds.columns(row, len(plainRunes))
	if colStart >= colEnd {
		return line
	}

	before := string(plainRunes[:colStart])
	selected := string(plainRunes[colStart:colEnd])
	after := string(plainRunes[colEnd:])
	return before + selectionStyle.Render(selected) + after
}
