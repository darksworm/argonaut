package main

import (
	"charm.land/lipgloss/v2"
	"strings"
)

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
	if strings.Contains(out, "\x1b[") && !strings.HasSuffix(out, "\x1b[0m") && !strings.HasSuffix(out, "\x1b[m") {
		out += "\x1b[m"
	}
	if i := strings.LastIndex(out, "\x1b]8;"); i >= 0 && !isHyperlinkClose(out[i:]) {
		out += "\x1b]8;;\x1b\\"
	}
	return out
}

func wrapAnsiToWidth(s string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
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

func calculateColumnWidths(availableWidth int) (nameWidth, syncWidth, healthWidth, syncPolicyWidth int) {
	const sep = 3

	if availableWidth < 45 {
		syncWidth = 2
		healthWidth = 2
		syncPolicyWidth = 2
		nameWidth = max(1, availableWidth-syncWidth-healthWidth-syncPolicyWidth-sep)
	} else {
		syncWidth = 12
		healthWidth = 15
		syncPolicyWidth = 10
		nameWidth = max(10, availableWidth-syncWidth-healthWidth-syncPolicyWidth-sep)
	}

	totalUsed := nameWidth + syncWidth + healthWidth + syncPolicyWidth + sep
	if totalUsed < availableWidth {
		nameWidth += (availableWidth - totalUsed)
	} else if totalUsed > availableWidth {
		overflow := totalUsed - availableWidth
		nameWidth = max(1, nameWidth-overflow)
	}

	return nameWidth, syncWidth, healthWidth, syncPolicyWidth
}

func isHyperlinkClose(s string) bool {
	return strings.HasPrefix(s, "\x1b]8;;\x1b\\") || strings.HasPrefix(s, "\x1b]8;;\x07")
}
