package main

import (
	"context"
	"encoding/json"
	stdErrors "errors"
	"io"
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
	return strings.IndexAny(answer, "{[") == 0 && (json.Valid([]byte(answer)) || isJSONThatIsCutOff(answer))
}

func isJSONThatIsCutOff(answer string) bool {
	err := json.NewDecoder(strings.NewReader(answer)).Decode(new(any))
	return stdErrors.Is(err, io.ErrUnexpectedEOF)
}
