package errors

import "testing"

func TestNew_IsMediumAndNotRecoverableUntilTheCallerSaysSo(t *testing.T) {
	err := New(ErrorAPI, "CODE", "message")
	if err.Severity != SeverityMedium || err.Recoverable {
		t.Errorf("New gives severity %q and recoverable %v, want %q and false", err.Severity, err.Recoverable, SeverityMedium)
	}
	changed := New(ErrorAPI, "CODE", "message").WithSeverity(SeverityHigh).AsRecoverable()
	if changed.Severity != SeverityHigh || !changed.Recoverable {
		t.Errorf("the caller set high and recoverable, got severity %q and recoverable %v", changed.Severity, changed.Recoverable)
	}
}
