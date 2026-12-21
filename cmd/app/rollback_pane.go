package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

type clearFooterNoticeMsg struct{ notice string }

func (m *Model) showFooterNotice(text string) tea.Cmd {
	m.state.UI.FooterNotice = text
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return clearFooterNoticeMsg{notice: text}
	})
}

type rollbackMetaDueMsg struct {
	switchEpoch int
	loadSeq     int
}

type rollbackDiffNoChangesMsg struct {
	switchEpoch int
	revision    string
}

func (m *Model) handleRollbackDiffNoChanges(msg rollbackDiffNoChangesMsg) {
	rb := m.state.Rollback
	if rb == nil || msg.switchEpoch != m.switchEpoch {
		return
	}
	rb.Notice = "No differences vs " + msg.revision
}

func (m *Model) scheduleRollbackMetaFetch(loadSeq int) tea.Cmd {
	epoch := m.switchEpoch
	return tea.Tick(paneFetchDebounce, func(time.Time) tea.Msg {
		return rollbackMetaDueMsg{switchEpoch: epoch, loadSeq: loadSeq}
	})
}

func (m *Model) retargetRollbackPane() tea.Cmd {
	rb := m.state.Rollback
	if rb == nil {
		return nil
	}
	rb.LoadSeq++
	rb.DetailOffset = 0
	rb.Notice = ""
	return m.scheduleRollbackMetaFetch(rb.LoadSeq)
}

func (m *Model) handleRollbackMetaDue(msg rollbackMetaDueMsg) tea.Cmd {
	rb := m.state.Rollback
	if rb == nil || msg.switchEpoch != m.switchEpoch || msg.loadSeq != rb.LoadSeq {
		return nil
	}
	return m.fetchVisibleRollbackMetadata()
}

func rollbackVisibleWindow(selectedIdx, total, capacity int) (start, end int) {
	capacity = max(1, capacity)
	start = min(max(0, selectedIdx-capacity/2), max(0, total-capacity))
	return start, min(start+capacity, total)
}

func (m *Model) rollbackRowForMetadataReply(switchEpoch int, appName, revision string, rowIndex int) *model.RollbackRow {
	rb := m.state.Rollback
	if rb == nil || switchEpoch != m.switchEpoch || rb.AppName != appName {
		return nil
	}
	if rowIndex < 0 || rowIndex >= len(rb.Rows) || rb.Rows[rowIndex].Revision != revision {
		return nil
	}
	return &rb.Rows[rowIndex]
}

func (m *Model) fetchVisibleRollbackMetadata() tea.Cmd {
	rb := m.state.Rollback
	if rb == nil {
		return nil
	}
	start, end := rollbackVisibleWindow(rb.SelectedIdx, len(rb.Rows), m.rollbackPageSize())
	var cmds []tea.Cmd
	for i := start; i < end; i++ {
		row := rb.Rows[i]
		if row.Author == nil && row.MetaError == nil {
			cmds = append(cmds, m.loadRevisionMetadata(rb.AppName, i, row.Revision, rb.AppNamespace))
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}
