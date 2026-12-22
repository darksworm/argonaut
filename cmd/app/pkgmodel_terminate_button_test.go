package main

import (
	"regexp"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

var pkgModelBoldButton = regexp.MustCompile("\x1b\\[1;[0-9;]*m(Terminate|Cancel)\x1b")

func pkgModelHighlightedTerminateButtons(selected int) []string {
	m := tandemModel()
	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "web"}}, ConfirmSelected: selected}
	var labels []string
	for _, match := range pkgModelBoldButton.FindAllStringSubmatch(m.renderTerminateConfirmModal(), -1) {
		labels = append(labels, match[1])
	}
	return labels
}

func TestPkgModel_TerminateDialogHighlightsTerminateOnZeroAndCancelOnOne(t *testing.T) {
	for selected, want := range []string{"Terminate", "Cancel"} {
		if got := pkgModelHighlightedTerminateButtons(selected); len(got) != 1 || got[0] != want {
			t.Errorf("ConfirmSelected %d highlights %q, want only %q", selected, got, want)
		}
	}
}
