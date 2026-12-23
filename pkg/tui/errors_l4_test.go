package tui

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

func l4Error(code string, severity apperrors.ErrorSeverity) *apperrors.ArgonautError {
	err := apperrors.New(apperrors.ErrorAPI, code, "")
	err.Severity = severity
	return err
}

func TestL4_ErrorHistoryKeepsTheTwentyNewestErrors(t *testing.T) {
	state := &model.AppState{}
	for i := range 25 {
		UpdateAppErrorState(state, l4Error(fmt.Sprint(i), apperrors.SeverityHigh))
	}
	history := state.ErrorState.History
	if len(history) != 20 || history[0].Code != "5" || history[19].Code != "24" {
		t.Errorf("history holds %d errors: %v", len(history), history)
	}
	if state.ErrorState.Current.Code != "24" {
		t.Errorf("current error = %s, want 24", state.ErrorState.Current.Code)
	}
}

func TestL4_OnlyLowSeverityErrorsHideThemselves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		state := &model.AppState{}
		for _, severity := range []apperrors.ErrorSeverity{apperrors.SeverityMedium, apperrors.SeverityHigh} {
			UpdateAppErrorState(state, l4Error("KEPT", severity))
			if state.ErrorState.AutoHideAt != nil {
				t.Errorf("a %s error hides itself", severity)
			}
		}
		UpdateAppErrorState(state, l4Error("BRIEF", apperrors.SeverityLow))
		at := state.ErrorState.AutoHideAt
		if at == nil || !at.Equal(time.Now().Add(5*time.Second)) {
			t.Errorf("low-severity error hides at %v, want 5s from now", at)
		}
	})
}
