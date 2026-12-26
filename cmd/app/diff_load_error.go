package main

import (
	"context"
	stdErrors "errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

func diffLoadFailed(err error, epoch int) tea.Msg {
	return model.ApiErrorMsg{Message: "Failed to load diffs: " + diffFailureReason(err), SwitchEpoch: epoch}
}

func diffFailureReason(err error) string {
	if stdErrors.Is(err, context.DeadlineExceeded) {
		return "Request timed out"
	}
	reason := extractUserFriendlyError(err)
	if answer := plainTextAnswer(err); answer != "" {
		return reason + ": " + answer
	}
	return reason
}

func plainTextAnswer(err error) string {
	var argErr *apperrors.ArgonautError
	if !stdErrors.As(err, &argErr) {
		return ""
	}
	answer := strings.TrimSpace(argErr.Details)
	if hasMarkup(answer) {
		return ""
	}
	return answer
}

func hasMarkup(answer string) bool {
	return answer != "" && strings.ContainsRune("{[<", rune(answer[0]))
}
