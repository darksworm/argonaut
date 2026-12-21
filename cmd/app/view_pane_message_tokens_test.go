package main

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestStyleMessageLine_OnlyTokensWithDigitsAndLettersGetAnIdentityColor(t *testing.T) {
	tandemKeepTheme(t)
	currentPalette = tandemOwnColourPalette()
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)

	for _, plain := range []string{"synced at 20261222 sharp", "the defaced page", "short a1b2c3 token"} {
		if got := styleMessageLine(plain); got != dim.Render(plain) {
			t.Errorf("%q: got %q, want the whole line dim", plain, got)
		}
	}
	sha := lipgloss.NewStyle().Foreground(currentPalette.ShaColor("a1b2c3d")).Render("a1b2c3d")
	if got := styleMessageLine("sync to a1b2c3d done"); got != dim.Render("sync to ")+sha+dim.Render(" done") {
		t.Errorf("a 7-digit sha needs its identity color between dim text, got %q", got)
	}
}

func TestSyncResultRow_KindColumnHoldsThirteenCells(t *testing.T) {
	for _, tc := range []struct{ kind, column string }{
		{"Service", "Service      "},
		{"ThirteenCells", "ThirteenCells"},
		{"FourteenCells1", "FourteenCell…"},
	} {
		rows := syncResultRow(model.SyncResourceResult{Kind: tc.kind, Name: "web", Status: "Synced"}, 40)
		row := stripANSI(rows[0])
		if !strings.HasPrefix(row, "✔ "+tc.column+"web") || !strings.HasSuffix(row, " Synced") {
			t.Errorf("%s: got %q, want the name right after %q and the status at the end", tc.kind, row, tc.column)
		}
	}
}
