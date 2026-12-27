package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

var errorTextsWithLineBreaks = map[string]string{
	"at the end":         "commit not found\n",
	"in the middle":      "commit not found\nin the repository",
	"empty lines":        "commit not found\n\n\nin the repository\n\n",
	"Windows line break": "commit not found\r\nin the repository\r\n",
}

func requireOneFullScreen(t *testing.T, m *Model) {
	t.Helper()
	out := stripANSI(m.renderRollbackLayout())
	lines := strings.Split(out, "\n")
	if len(lines) != m.state.Terminal.Rows || !strings.Contains(lines[len(lines)-1], "<apps>") {
		t.Errorf("layout is %d lines high, want %d with the status line last:\n%s", len(lines), m.state.Terminal.Rows, out)
	}
	if strings.Contains(out, "\r") {
		t.Errorf("a carriage return reaches the terminal:\n%q", out)
	}
}

func TestRollbackLayout_AMetadataErrorWithLineBreaksKeepsTheHeight(t *testing.T) {
	for name, failure := range errorTextsWithLineBreaks {
		t.Run(name, func(t *testing.T) {
			m := buildRollbackGoldenModel(100, 30)
			m.state.Rollback.Rows[m.state.Rollback.SelectedIdx].MetaError = &failure
			requireOneFullScreen(t, m)
		})
	}
}

func TestRollbackLayout_ARollbackErrorWithLineBreaksKeepsTheHeight(t *testing.T) {
	for name, failure := range errorTextsWithLineBreaks {
		t.Run(name, func(t *testing.T) {
			m := buildRollbackGoldenModel(100, 30)
			m.state.Rollback.Error = failure
			requireOneFullScreen(t, m)
		})
	}
}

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
