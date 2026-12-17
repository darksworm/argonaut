package main

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// clipAnsiToWidth trims a styled string to the given display width (ANSI-aware)
func clipAnsiToWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		candidate := b.String() + string(r)
		if lipgloss.Width(candidate) > width {
			break
		}
		b.WriteRune(r)
	}
	out := b.String()
	// If the clipped portion contains an opening SGR with no trailing
	// reset, append one. Otherwise the active fg/bg bleeds onto the
	// next visual line — visible as a selected-row highlight or status
	// color carrying past the clip point.
	if strings.Contains(out, "\x1b[") && !strings.HasSuffix(out, "\x1b[0m") && !strings.HasSuffix(out, "\x1b[m") {
		out += "\x1b[m"
	}
	// Likewise close a hyperlink (OSC 8) the clip cut through, or the rest
	// of the screen becomes part of the link.
	if i := strings.LastIndex(out, "\x1b]8;"); i >= 0 && !isHyperlinkClose(out[i:]) {
		out += "\x1b]8;;\x1b\\"
	}
	return out
}

// wrapAnsiToWidth wraps a string into visual lines that fit the given width (ANSI-aware)
func wrapAnsiToWidth(s string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
	// Fast path if it already fits
	if lipgloss.Width(s) <= width {
		return []string{s}
	}
	var lines []string
	var b strings.Builder
	for _, r := range s {
		ch := string(r)
		next := b.String() + ch
		if lipgloss.Width(next) > width {
			lines = append(lines, b.String())
			b.Reset()
			b.WriteString(ch)
		} else {
			b.WriteString(ch)
		}
	}
	if b.Len() > 0 {
		lines = append(lines, b.String())
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

// calculateColumnWidths returns responsive column widths based on available space.
func calculateColumnWidths(availableWidth int) (nameWidth, syncWidth, syncStatusWidth, healthWidth, syncPolicyWidth int) {
	// Account for separators between the count of columns (count of columns * 1 char each)
	const sep = 4

	if availableWidth < 64 {
		// Very narrow: minimal widths (icons only)
		syncWidth = 2       // Just icon
		syncStatusWidth = 2 // Just icon
		healthWidth = 2     // Just icon
		syncPolicyWidth = 2 // Just icon
		// Ensure minimum viable name width
		nameWidth = max(1, availableWidth-syncWidth-syncStatusWidth-healthWidth-syncPolicyWidth-sep)
	} else {
		syncWidth = 12       // SYNC column
		syncStatusWidth = 12 // STATUS column
		healthWidth = 15     // HEALTH column
		syncPolicyWidth = 10 // SyncPolicy column ("V Enabled" / "Off")
		nameWidth = max(10, availableWidth-syncWidth-syncStatusWidth-healthWidth-syncPolicyWidth-sep)
	}

	// Make sure columns exactly fill the available width including separators
	totalUsed := nameWidth + syncWidth + syncStatusWidth + healthWidth + syncPolicyWidth + sep
	if totalUsed < availableWidth {
		nameWidth += (availableWidth - totalUsed)
	} else if totalUsed > availableWidth {
		overflow := totalUsed - availableWidth
		nameWidth = max(1, nameWidth-overflow)
	}

	return nameWidth, syncWidth, syncStatusWidth, healthWidth, syncPolicyWidth
}

// isHyperlinkClose reports whether s starts with an OSC 8 sequence that has
// no URL, which ends a hyperlink.
func isHyperlinkClose(s string) bool {
	return strings.HasPrefix(s, "\x1b]8;;\x1b\\") || strings.HasPrefix(s, "\x1b]8;;\x07")
}
