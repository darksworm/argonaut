package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestTerminateModal_AsksAboutTheAppUnderTheCursor(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "demo-app"}}}

	out := stripANSI(m.renderTerminateConfirmModal())

	if !strings.Contains(out, "demo-app") {
		t.Errorf("Expected the modal to name the app, got:\n%s", out)
	}
	if !strings.Contains(out, "Terminate") {
		t.Errorf("Expected a Terminate button, got:\n%s", out)
	}
	if !strings.Contains(out, "Cancel") {
		t.Errorf("Expected a Cancel button, got:\n%s", out)
	}
}

func TestTerminateModal_IsTheActiveOverlayWhileConfirming(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "demo-app"}}}

	overlay := m.activeOverlay()
	if overlay == nil {
		t.Fatal("Expected the terminate modal to be the active overlay, got none")
	}
	if !strings.Contains(stripANSI(overlay.modal), "demo-app") {
		t.Errorf("Expected the confirmation on screen, got:\n%s", stripANSI(overlay.modal))
	}

	m.state.Modals.Terminate.Loading = true
	overlay = m.activeOverlay()
	if overlay == nil || !strings.Contains(stripANSI(overlay.modal), "Terminating operation") {
		t.Errorf("Expected the in-flight modal while loading, got:\n%v", overlay)
	}
}

func TestGolden_TerminateModal_Confirm(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "demo-app"}}}
	compareWithGolden(t, "modal_terminate_confirm", stripANSI(m.renderTerminateConfirmModal()))
}

// stripANSI would erase the highlight that is the entire difference, so this
// compares the styled output instead.
func TestTerminateModal_HighlightsTheSelectedButton(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmTerminate

	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "demo-app"}}}
	terminateSelected := m.renderTerminateConfirmModal()

	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "demo-app"}}, ConfirmSelected: 1}
	cancelSelected := m.renderTerminateConfirmModal()

	if terminateSelected == cancelSelected {
		t.Error("Expected the highlight to move with ConfirmSelected, got identical renders")
	}
	if stripANSI(terminateSelected) != stripANSI(cancelSelected) {
		t.Error("Expected only styling to differ between the two selections")
	}
}

func TestGolden_TerminateModal_Error(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{
		Targets: []model.AppActionTarget{{AppName: "demo-app"}},
		Error:   "Unable to terminate operation. No operation is in progress",
	}
	compareWithGolden(t, "modal_terminate_error", stripANSI(m.renderTerminateConfirmModal()))
}

func TestTerminateModal_ShowsWhyTheAttemptFailed(t *testing.T) {
	m := buildBaseModel(100, 30)
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{
		Targets: []model.AppActionTarget{{AppName: "demo-app"}},
		Error:   "no operation is in progress",
	}

	out := stripANSI(m.renderTerminateConfirmModal())

	if !strings.Contains(out, "no operation is in progress") {
		t.Errorf("Expected the failure reason in the modal, got:\n%s", out)
	}
}

func TestGolden_TerminateModal_CheckedApps(t *testing.T) {
	for golden, cols := range map[string]int{
		"modal_terminate_checked_80_cols": 80,
		"modal_terminate_checked_40_cols": 40,
	} {
		t.Run(golden, func(t *testing.T) {
			m := modelWithFiveCheckedAppsAndThreeRunningSyncs()
			m.state.Terminal.Cols = cols
			m.handleTerminateOperation()
			compareWithGolden(t, golden, stripANSI(m.renderTerminateConfirmModal()))
		})
	}
}

func TestGolden_TerminateModal_PartialFailure(t *testing.T) {
	m, _ := modelWithOneRefusedTermination(t)
	confirmAndApply(t, m, "y")
	compareWithGolden(t, "modal_terminate_partial_failure", stripANSI(m.renderTerminateConfirmModal()))
}

func terminateDialogWithError(cols, rows int, reason string) *Model {
	m := buildBaseModel(cols, rows)
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: terminateTargets(3), CheckedCount: 3, Error: reason}
	return m
}

func threeUnreachableServerReasons() string {
	failures := terminateFailures(3)
	for i := range failures {
		failures[i].Reason = fmt.Sprintf("HTTP request failed: Delete \"https://argocd.platform.eu-west-1.prod.example.com/api/v1/applications/team-payments-production-%d/operation?appNamespace=argocd\": context deadline exceeded (Client.Timeout exceeded while awaiting headers)", i)
	}
	return terminateFailureSummary(model.TerminateCompletedMsg{Targets: terminateTargets(3), Failed: failures})
}

func TestTerminateModal_LongErrorsLeaveTitleAndButtonsOnScreen(t *testing.T) {
	for _, size := range []struct{ cols, rows int }{{120, 30}, {100, 30}, {80, 24}, {40, 24}, {40, 16}} {
		t.Run(fmt.Sprintf("%dx%d", size.cols, size.rows), func(t *testing.T) {
			m := terminateDialogWithError(size.cols, size.rows, threeUnreachableServerReasons())

			screen := stripANSI(fmt.Sprint(m.View().Content))

			for _, want := range []string{"Terminate the running", "Cancel", "Error: Failed to"} {
				if !strings.Contains(screen, want) {
					t.Errorf("%q is not on the screen:\n%s", want, screen)
				}
			}
			if height := lipgloss.Height(m.renderTerminateConfirmModal()); height > size.rows {
				t.Errorf("the dialog has %d rows, the terminal %d", height, size.rows)
			}
		})
	}
}

func TestTerminateModal_CutsAnErrorOnlyWhenItDoesNotFit(t *testing.T) {
	const rows = 16
	sawWhole, sawCut := false, false
	for words := 1; words <= 80; words++ {
		m := terminateDialogWithError(40, rows, strings.Repeat("word ", words)+"end")

		modal := stripANSI(m.renderTerminateConfirmModal())

		cut, whole := strings.Contains(modal, "…"), strings.Contains(modal, "end")
		sawWhole, sawCut = sawWhole || whole, sawCut || cut
		if cut == whole {
			t.Fatalf("%d words: cut=%t and end shown=%t:\n%s", words, cut, whole, modal)
		}
		if height := lipgloss.Height(modal); height > rows || (cut && height != rows) {
			t.Fatalf("%d words: the dialog has %d of %d rows, cut=%t:\n%s", words, height, rows, cut, modal)
		}
	}
	if !sawWhole || !sawCut {
		t.Errorf("shown whole=%t and cut=%t, want both", sawWhole, sawCut)
	}
}

func TestTerminateModal_CutsAnErrorWithoutSpacesToTheFreeRows(t *testing.T) {
	const rows = 16
	m := terminateDialogWithError(40, rows, strings.Repeat("x", 600))

	modal := m.renderTerminateConfirmModal()

	if height := lipgloss.Height(modal); height != rows || !strings.Contains(modal, "x…") {
		t.Errorf("the dialog has %d rows, want %d with a cut error:\n%s", height, rows, stripANSI(modal))
	}
}

func TestTerminateModal_KeepsTheButtonsWhenNoRowIsFreeForTheError(t *testing.T) {
	withoutError := terminateDialogWithError(40, 24, "").renderTerminateConfirmModal()

	for _, freeRows := range []int{0, 1} {
		m := terminateDialogWithError(40, lipgloss.Height(withoutError)+freeRows, "permission denied")

		if got := m.renderTerminateConfirmModal(); got != withoutError {
			t.Errorf("%d free rows: want the dialog without the error, got:\n%s", freeRows, stripANSI(got))
		}
	}
}

func TestTerminateModal_CutErrorLooksLikeTheStartOfTheWholeOne(t *testing.T) {
	rowsOf := func(terminalRows int) []string {
		return strings.Split(stripANSI(terminateDialogWithError(80, terminalRows, threeUnreachableServerReasons()).renderTerminateConfirmModal()), "\n")
	}
	const rowsFromTheCutToTheEnd = 4
	whole, cut := rowsOf(100), rowsOf(24)

	for i := range len(cut) - rowsFromTheCutToTheEnd {
		if cut[i] != whole[i] {
			t.Errorf("row %d: got %q, want %q", i, cut[i], whole[i])
		}
	}
}
