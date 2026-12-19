package main

import (
	"strings"
	"testing"
)

func helpTitleLine(t *testing.T, cols int, title string) string {
	t.Helper()
	pinDiffTool(t, false)
	for _, line := range helpInnerLines(stripANSI(helpModel(cols, 200).renderHelpModal())) {
		if strings.HasPrefix(line, title) {
			return strings.TrimRight(line, " ")
		}
	}
	t.Fatalf("%d cols: no help line starts with %q", cols, title)
	return ""
}

func TestHelpBody_SectionTitlesSitBesideTheirRowsFromSixtyColumns(t *testing.T) {
	if got := helpTitleLine(t, 59, "GENERAL"); got != "GENERAL" {
		t.Errorf("59 cols: title line = %q, want the title alone above its rows", got)
	}
	if got := helpTitleLine(t, 60, "GENERAL"); got == "GENERAL" {
		t.Errorf("60 cols: title line = %q, want the first row beside the title", got)
	}
}

func TestHelpRow_EmbeddedNewlineContinuesWithHangingIndent(t *testing.T) {
	got := hardWrapHelpLines([]string{"diff: delta\n--side-by-side"}, 80)
	want := []string{"diff: delta", "  --side-by-side"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("hardWrapHelpLines = %q, want %q", got, want)
	}
}
