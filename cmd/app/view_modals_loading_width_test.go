package main

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestLoadingModals_GrowWithTheMessageSoItNeverWraps(t *testing.T) {
	for spinnerWidth := 1; spinnerWidth <= 6; spinnerWidth++ {
		spin := strings.Repeat("*", spinnerWidth)
		assertLoadingModalFits(t, spin+" Terminating operation...", (*Model).renderTerminateLoadingModal)
		assertLoadingModalFits(t, spin+" Updating sync policy...", (*Model).renderSyncPolicyLoadingModal)
	}
}

func assertLoadingModalFits(t *testing.T, line string, render func(m *Model) string) {
	t.Helper()
	const minWidth, borderAndPadding, outerMargin = 32, 6, 2
	spin, _, _ := strings.Cut(line, " ")
	m := buildBaseModel(100, 30)
	m.state.Modals.Terminate = &model.TerminateState{}
	m.state.Modals.SyncPolicy = &model.SyncPolicyState{}
	m.spinner.Spinner = spinner.Spinner{Frames: []string{spin}}

	out := stripANSI(render(m))

	if !strings.Contains(out, line) {
		t.Errorf("%q is not on one line:\n%s", line, out)
	}
	want := max(minWidth, lipgloss.Width(line)+borderAndPadding) + outerMargin
	if got := lipgloss.Width(out); got != want {
		t.Errorf("%q: the modal is %d cells wide, want %d", line, got, want)
	}
}
