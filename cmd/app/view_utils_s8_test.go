package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

const s8Separators = 3

func TestS8_ColumnsShowIconsOnlyBelow45Cells(t *testing.T) {
	for _, c := range []struct{ available, name, sync, health, syncPolicy int }{
		{44, 35, 2, 2, 2},
		{45, 5, 12, 15, 10},
		{46, 6, 12, 15, 10},
	} {
		name, sync, health, syncPolicy := calculateColumnWidths(c.available)
		if name != c.name || sync != c.sync || health != c.health || syncPolicy != c.syncPolicy {
			t.Errorf("calculateColumnWidths(%d) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
				c.available, name, sync, health, syncPolicy, c.name, c.sync, c.health, c.syncPolicy)
		}
	}
}

func TestS8_ColumnsAndSeparatorsFillTheAvailableWidth(t *testing.T) {
	for available := 10; available <= 200; available++ {
		name, sync, health, syncPolicy := calculateColumnWidths(available)
		if used := name + sync + health + syncPolicy + s8Separators; used != available {
			t.Errorf("columns and separators use %d of %d cells", used, available)
		}
	}
}

func TestS8_NameColumnKeepsOneCellWhenNoSpaceIsLeft(t *testing.T) {
	for available := 0; available <= 10; available++ {
		if name, _, _, _ := calculateColumnWidths(available); name != 1 {
			t.Errorf("name column at %d cells = %d, want 1", available, name)
		}
	}
}

func s8RequireWholeStatusTexts(t *testing.T, m *Model, app model.App) {
	t.Helper()
	row := stripANSI(m.renderAppRow(app, false))
	for _, text := range []string{app.Sync, app.Health, syncPolicyColumnText(app.AutoSyncEnabled, true)} {
		if !strings.Contains(row+" ", " "+text+" ") {
			t.Errorf("row %q does not show %q", row, text)
		}
	}
}

func TestS8_NarrowestWideListShowsStatusTextsWhole(t *testing.T) {
	const narrowestWideTerminal = 51
	m := buildTestModelWithApps(narrowestWideTerminal, 24)
	s8RequireWholeStatusTexts(t, m, model.App{Name: "api", Sync: "OutOfSync", Health: "Progressing", AutoSyncEnabled: true})
	s8RequireWholeStatusTexts(t, m, model.App{Name: "api", Sync: "OutOfSync", Health: "Progressing"})
}

func TestS8_ClipAddsNoSecondResetToAStyleThatEndsAtTheClip(t *testing.T) {
	for _, reset := range []string{"\x1b[m", "\x1b[0m"} {
		styled := "\x1b[31mred" + reset
		if got := clipAnsiToWidth(styled+" and more", 3); got != styled {
			t.Errorf("clipAnsiToWidth = %q, want %q", got, styled)
		}
	}
}

func TestS8_ClipAddsNoSecondCloseToAHyperlinkThatHasEnded(t *testing.T) {
	for _, terminator := range []string{"\x1b\\", "\x07"} {
		link := "\x1b]8;;https://example.com" + terminator + "link\x1b]8;;" + terminator
		if got, want := clipAnsiToWidth(link+" and more", 8), link+" and"; got != want {
			t.Errorf("clipAnsiToWidth = %q, want %q", got, want)
		}
	}
}
