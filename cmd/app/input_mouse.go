package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
	"github.com/darksworm/argonaut/pkg/tui/selection"
)

func (m *Model) handleMouseClickMsg(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseLeft {
		m.selection.SetStart(selection.Position{Row: msg.Y, Col: msg.X})
		return m, func() tea.Msg { return tea.ClearScreen() }
	}
	return m, nil
}

func (m *Model) handleMouseMotionMsg(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if m.selection.Active {
		m.selection.SetEnd(selection.Position{Row: msg.Y, Col: msg.X})

		if msg.Button == tea.MouseNone {
			return m.finalizeSelection()
		}
	}
	return m, nil
}

func (m *Model) handleMouseReleaseMsg(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if m.selection.Active {
		m.selection.SetEnd(selection.Position{Row: msg.Y, Col: msg.X})
		return m.finalizeSelection()
	}
	return m, nil
}

func (m *Model) finalizeSelection() (tea.Model, tea.Cmd) {
	if m.selection.Finalize() {
		text := m.selection.ExtractText(m.lastRenderedLines)

		m.selection.Clear()

		if text != "" {
			return m, tea.Batch(
				clipboard.CopyCmd(text),
				m.showCopiedStatus(),
			)
		}
	}
	m.selection.Clear()
	return m, nil
}

func (m *Model) showCopiedStatus() tea.Cmd {
	m.state.UI.SelectionCopied = true

	return tea.Tick(1500*time.Millisecond, func(t time.Time) tea.Msg {
		return clearCopiedStatusMsg{}
	})
}

type clearCopiedStatusMsg struct{}
