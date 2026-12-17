package main

import (
	"strings"
	"testing"
)

// stripANSI is now defined in view_selection.go

// Test helper functions that were removed from main code
func abbreviateStatus(status string) string {
	abbr := map[string]string{
		"Synced":      "Sync",
		"OutOfSync":   "Out",
		"Healthy":     "OK",
		"Degraded":    "Bad",
		"Unknown":     "?",
		"Progressing": "Prog",
		"Suspended":   "||",
		"Missing":     "--",
	}
	if short, exists := abbr[status]; exists {
		return short
	}
	if len(status) > 4 {
		return status[:4]
	}
	return status
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

func TestAbbreviateStatus(t *testing.T) {
	cases := map[string]string{
		"Synced":      "Sync",
		"OutOfSync":   "Out",
		"Healthy":     "OK",
		"Degraded":    "Bad",
		"Progressing": "Prog",
		"Unknown":     "?",
		"OKX":         "OKX",  // <= 4 stays as is
		"Longer":      "Long", // truncated
	}
	for in, want := range cases {
		if got := abbreviateStatus(in); got != want {
			t.Fatalf("abbreviateStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCalculateColumnWidths(t *testing.T) {
	// Narrow
	n, s, st, h, a := calculateColumnWidths(30)
	if n != 18 || s != 2 || st != 2 || h != 2 || a != 2 { // 30 - 4(sep) - 2 - 2 - 2 - 2 = 18
		t.Fatalf("narrow widths = (%d,%d,%d,%d,%d), want (18,2,2,2,2)", n, s, st, h, a)
	}

	// Wide
	n, s, st, h, a = calculateColumnWidths(80)
	if n != 27 || s != 12 || st != 12 || h != 15 || a != 10 { // 80 - 4(sep) - 12 - 12 - 15 - 10 = 27
		t.Fatalf("wide widths = (%d,%d,%d,%d,%d), want (27,12,12,15,10)", n, s, st, h, a)
	}
}

func TestClipAnsiToWidth_StripsAtRuneBoundary(t *testing.T) {
	styled := headerStyle.Render("HELLO") // has ANSI codes
	clipped := clipAnsiToWidth(styled, 3)
	plain := stripANSI(clipped)
	if plain != "HEL" {
		t.Fatalf("clipAnsiToWidth to 3 => %q, want %q", plain, "HEL")
	}
}

func TestWrapAnsiToWidth_Basic(t *testing.T) {
	lines := wrapAnsiToWidth("abcdef", 3)
	if len(lines) != 2 || lines[0] != "abc" || lines[1] != "def" {
		t.Fatalf("wrapAnsiToWidth = %#v, want [\"abc\", \"def\"]", lines)
	}
}

func TestTruncateString_Basic(t *testing.T) {
	if got := truncateString("abcdef", 4); got != "a..." {
		t.Fatalf("truncateString short = %q, want %q", got, "a...")
	}
	if got := truncateString("abc", 4); got != "abc" {
		t.Fatalf("truncateString no-op = %q, want %q", got, "abc")
	}
}

func TestClipAnsiToWidth_ClosesAHyperlinkItCutsThrough(t *testing.T) {
	link := "\x1b]8;;https://example.com\x1b\\clickable text\x1b]8;;\x1b\\"

	got := clipAnsiToWidth("see "+link, 8)

	if !strings.HasSuffix(got, "\x1b]8;;\x1b\\") {
		t.Errorf("expected the cut link closed, got %q", got)
	}
}

func TestStripANSI_RemovesHyperlinks(t *testing.T) {
	for _, in := range []string{
		"install \x1b]8;;https://example.com\x07delta\x1b]8;;\x07 now",
		"install \x1b]8;;https://example.com\x1b\\delta\x1b]8;;\x1b\\ now",
		"install \x1b]8;id=1;https://example.com\x07\x1b[1mdelta\x1b[m\x1b]8;;\x07 now",
	} {
		if got := stripANSI(in); got != "install delta now" {
			t.Errorf("stripANSI(%q) = %q, want %q", in, got, "install delta now")
		}
	}
}
