package main

import (
	"context"
	"encoding/json"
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
	reason := printableText(extractUserFriendlyError(err))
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
	answer := printableText(argErr.Details)
	if hasMarkup(answer) {
		return ""
	}
	return answer
}

func hasMarkup(answer string) bool {
	return strings.HasPrefix(answer, "<") || isJSONObjectOrList(answer)
}

func isJSONObjectOrList(answer string) bool {
	return strings.IndexAny(answer, "{[") == 0 && isJSONUpToItsEnd(answer)
}

func isJSONUpToItsEnd(answer string) bool {
	var mistake *json.SyntaxError
	err := json.Unmarshal([]byte(answer), new(any))
	return !stdErrors.As(err, &mistake) || mistake.Offset == int64(len(answer))
}
