package main

import "testing"

func TestPkgModel_CopiedNoticeClearsItself(t *testing.T) {
	m := tandemModel()
	expire := m.showCopiedStatus()
	if !m.state.UI.SelectionCopied {
		t.Fatal("the notice is off right after the copy, want it on")
	}
	m.Update(expire())
	if m.state.UI.SelectionCopied {
		t.Error("the notice is still on after its time is over, want it off")
	}
}
