package main

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestCommandBar_StaysOpenAndSaysThatTheNamedAppWasNotFound(t *testing.T) {
	for _, command := range []string{"app", "sync", "diff", "resources", "delete", "rollback", "syncpolicy", "terminate"} {
		for _, name := range []string{"nope", "team-c/web"} {
			t.Run(command+" "+name, func(t *testing.T) {
				m, apiLog := namedTerminateListModel(t, "team-a")

				s4Enter(m, command+" "+name)

				expectOpenCommandBar(t, m, "⚠ "+command+" "+name+" (App not found: "+name+")")
				if got := apiLog.Requests(); len(got) != 0 {
					t.Errorf("want no request, got %v", got)
				}
			})
		}
	}
}

func TestCommandBar_StillSaysUnknownCommandForACommandThatDoesNotExist(t *testing.T) {
	for _, command := range []string{"zzz", "zzz nope", "zzz web"} {
		t.Run(command, func(t *testing.T) {
			m, _ := namedTerminateListModel(t)

			s4Enter(m, command)

			expectOpenCommandBar(t, m, "⚠ "+command+" (unknown command, see :help)")
		})
	}
}

func TestCommandBar_CutsALongUnknownAppNameToStayOnOneLine(t *testing.T) {
	m, _ := namedTerminateListModel(t)
	m.state.Terminal.Cols = 80

	s4Enter(m, "resources payments-gateway-production-eu")

	expectOpenCommandBar(t, m, "(App not found: payments-ga...)")
	if got := lipgloss.Height(m.renderEnhancedCommandBar()); got != 3 {
		t.Errorf("want 1 line of text between 2 borders, got %d lines", got)
	}
}

func expectOpenCommandBar(t *testing.T, m *Model, want string) {
	t.Helper()
	if m.state.Mode != model.ModeCommand {
		t.Errorf("want the command bar to stay open, got mode %s", m.state.Mode)
	}
	if bar := stripANSI(m.renderEnhancedCommandBar()); !strings.Contains(bar, want) {
		t.Errorf("want %q in the command bar, got\n%s", want, bar)
	}
}
