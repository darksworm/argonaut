package main

import "testing"

func TestRollbackMetadata_FailedRowsAreNotFetchedAgain(t *testing.T) {
	m := buildRollbackListModel(3)
	author, failure := "jane", "commit not found"
	m.state.Rollback.Rows[0].Author = &author
	m.state.Rollback.Rows[1].MetaError = &failure
	m.state.Rollback.Rows[2].MetaError = &failure

	if cmd := m.fetchVisibleRollbackMetadata(); cmd != nil {
		t.Error("every visible row has loaded or failed, want no fetch")
	}

	m.state.Rollback.Rows[2].MetaError = nil
	if cmd := m.fetchVisibleRollbackMetadata(); cmd == nil {
		t.Error("row 2 is still loading, want a fetch for it")
	}
}
