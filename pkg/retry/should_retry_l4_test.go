package retry

import (
	"testing"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

type l4Judge func(*apperrors.ArgonautError) bool

type l4Failure struct {
	category apperrors.ErrorCategory
	code     string
}

var l4Judges = map[string]l4Judge{"network": NetworkShouldRetry, "api": APIShouldRetry}

func l4CheckRetries(t *testing.T, judge l4Judge, want map[l4Failure]bool) {
	t.Helper()
	for failure, retry := range want {
		if got := judge(apperrors.New(failure.category, failure.code, "")); got != retry {
			t.Errorf("retry %+v = %v, want %v", failure, got, retry)
		}
	}
}

func TestL4_RequestTimeoutIsShownAtOnceInsteadOfRetried(t *testing.T) {
	for name, judge := range l4Judges {
		t.Run(name, func(t *testing.T) {
			l4CheckRetries(t, judge, map[l4Failure]bool{
				{apperrors.ErrorTimeout, "REQUEST_TIMEOUT"}: false,
				{apperrors.ErrorTimeout, "NETWORK_TIMEOUT"}: true,
			})
		})
	}
}

func TestL4_NetworkErrorsAreRetriedAndClientErrorsAreNot(t *testing.T) {
	for name, judge := range l4Judges {
		t.Run(name, func(t *testing.T) {
			l4CheckRetries(t, judge, map[l4Failure]bool{
				{apperrors.ErrorNetwork, "ANY"}:    true,
				{apperrors.ErrorAuth, "ANY"}:       false,
				{apperrors.ErrorValidation, "ANY"}: false,
				{apperrors.ErrorPermission, "ANY"}: false,
				{apperrors.ErrorAPI, "NOT_FOUND"}:  false,
			})
		})
	}
}

func TestL4_ServerErrorsAndRateLimitsAreRetried(t *testing.T) {
	for name, judge := range l4Judges {
		t.Run(name, func(t *testing.T) {
			l4CheckRetries(t, judge, map[l4Failure]bool{
				{apperrors.ErrorAPI, "SERVER_ERROR"}:        true,
				{apperrors.ErrorAPI, "RATE_LIMITED"}:        true,
				{apperrors.ErrorAPI, "SERVICE_UNAVAILABLE"}: true,
				{apperrors.ErrorAPI, "TIMEOUT"}:             true,
			})
		})
	}
}

func TestL4_OnlyNetworkRetriesARefusedConnectionFromTheAPI(t *testing.T) {
	refused := l4Failure{apperrors.ErrorAPI, "CONNECTION_REFUSED"}
	l4CheckRetries(t, NetworkShouldRetry, map[l4Failure]bool{refused: true})
	l4CheckRetries(t, APIShouldRetry, map[l4Failure]bool{refused: false})
}
