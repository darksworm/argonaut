package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestS1_RollbackHistoryLoaded_LeavesOffScreenRowsUnfetched(t *testing.T) {
	m := buildSyncTestModel(100, 30)
	rows := rollbackHistoryRows(25)

	next, cmd := m.Update(model.RollbackHistoryLoadedMsg{AppName: "demo-app", Rows: rows, CurrentRevision: "reva"})

	batch, ok := charRunWithTimeout(t, cmd).(tea.BatchMsg)
	if !ok {
		t.Fatal("the loaded history fetched no batch of rows")
	}
	want := next.(*Model).rollbackPageSize()
	if want >= len(rows) {
		t.Fatalf("setup: all %d rows are on screen", len(rows))
	}
	if len(batch) != want {
		t.Errorf("fetched %d of %d rows, want the %d on screen", len(batch), len(rows), want)
	}
}
