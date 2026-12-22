package model

import "testing"

func rollbackStateAt(selectedIdx int) *RollbackState {
	return &RollbackState{Rows: []RollbackRow{{ID: 9}, {ID: 8}}, SelectedIdx: selectedIdx}
}

func TestRollbackState_OnlyTheNewestRowIsARedeploy(t *testing.T) {
	if !rollbackStateAt(0).IsRedeploy() || rollbackStateAt(1).IsRedeploy() {
		t.Errorf("IsRedeploy is %v on the newest row and %v on the older one, want true and false",
			rollbackStateAt(0).IsRedeploy(), rollbackStateAt(1).IsRedeploy())
	}
}

func TestRollbackState_SelectedRowIsNilOutsideTheRows(t *testing.T) {
	for _, idx := range []int{-1, 2} {
		if row := rollbackStateAt(idx).SelectedRow(); row != nil {
			t.Errorf("SelectedRow at %d = %+v, want nil", idx, row)
		}
	}
	if row := rollbackStateAt(1).SelectedRow(); row == nil || row.ID != 8 {
		t.Errorf("SelectedRow at 1 = %+v, want the row with ID 8", row)
	}
}
