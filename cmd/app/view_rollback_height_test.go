package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestRollbackLayout_FillsTheTerminalHeightWithAndWithoutTheCommandBar(t *testing.T) {
	for _, size := range []struct{ cols, rows int }{{100, 30}, {101, 30}, {140, 40}} {
		for _, bar := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d bar %v", size.cols, size.rows, bar), func(t *testing.T) {
				m := buildRollbackGoldenModel(size.cols, size.rows)
				if bar {
					next, _ := m.handleRollbackModeKeys(testKeyMsg(":"))
					m = next.(*Model)
				}

				out := stripANSI(m.renderRollbackLayout())

				if got := strings.Count(out, "╭") == 3; got != bar {
					t.Fatalf("command bar shown = %v, want %v:\n%s", got, bar, out)
				}
				if got := lipgloss.Height(out); got != size.rows {
					t.Errorf("layout is %d lines high, terminal has %d:\n%s", got, size.rows, out)
				}
			})
		}
	}
}
