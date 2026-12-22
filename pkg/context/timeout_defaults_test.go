package context

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

func keepDefaultTimeouts(t *testing.T) {
	t.Helper()
	before := DefaultTimeouts
	t.Cleanup(func() { DefaultTimeouts = before })
}

func timeoutFor(t *testing.T, opType OperationType) time.Duration {
	t.Helper()
	ctx, cancel := WithTimeout(context.Background(), opType)
	defer cancel()
	timeout, _ := GetTimeoutDuration(ctx)
	return timeout
}

func TestDefaultTimeouts_RequestsGetTenSecondsForSlowTLSHandshakes(t *testing.T) {
	for _, opType := range []OperationType{OpAPI, OpAuth, OpSync, OpResource} {
		if got := timeoutFor(t, opType); got != 10*time.Second {
			t.Errorf("%s operations time out after %v, want 10s", opType, got)
		}
	}
}

func TestDefaultTimeouts_UIOperationsEndAfterTwoSecondsToStayResponsive(t *testing.T) {
	if got := timeoutFor(t, OpUI); got != 2*time.Second {
		t.Errorf("UI operations time out after %v, want 2s", got)
	}
}

func TestDefaultTimeouts_AnyOtherOperationGetsFiveSeconds(t *testing.T) {
	if got := timeoutFor(t, OperationType("other")); got != 5*time.Second {
		t.Errorf("an unlisted operation times out after %v, want 5s", got)
	}
}

func TestDefaultTimeouts_OnlyTheParentOrTheCallerEndsAStream(t *testing.T) {
	stream, cancel := WithTimeout(context.Background(), OpStream)
	if deadline, ok := stream.Deadline(); ok {
		t.Errorf("the stream has the deadline %v, want none", deadline)
	}
	cancel()
	if stream.Err() != context.Canceled {
		t.Errorf("after the caller's cancel the stream has the error %v, want %v", stream.Err(), context.Canceled)
	}

	parent, cancelParent := context.WithCancel(context.Background())
	child, cancelChild := WithTimeout(parent, OpStream)
	defer cancelChild()
	cancelParent()
	if child.Err() != context.Canceled {
		t.Errorf("after the parent's cancel the stream has the error %v, want %v", child.Err(), context.Canceled)
	}
}

func TestSetRequestTimeout_ReachesEveryRequestButNotTheUIOrStreams(t *testing.T) {
	keepDefaultTimeouts(t)
	SetRequestTimeout(42 * time.Second)
	want := TimeoutConfig{
		Default:  42 * time.Second,
		API:      42 * time.Second,
		Stream:   0,
		Auth:     42 * time.Second,
		Sync:     42 * time.Second,
		Resource: 42 * time.Second,
		UI:       2 * time.Second,
	}
	if DefaultTimeouts != want {
		t.Errorf("DefaultTimeouts = %+v, want %+v", DefaultTimeouts, want)
	}
}

func TestHandleTimeout_TellsAPassedDeadlineFromACancel(t *testing.T) {
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancelExpired()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	if err := HandleTimeout(expired, OpAPI); err == nil || !err.IsCategory(apperrors.ErrorTimeout) || !err.IsCode("OPERATION_TIMEOUT") {
		t.Errorf("a passed deadline gives %v, want a timeout error", err)
	}
	if err := HandleTimeout(canceled, OpAPI); err == nil || !err.IsCode("OPERATION_CANCELED") {
		t.Errorf("a cancel gives %v, want OPERATION_CANCELED", err)
	}
	if err := HandleTimeout(context.Background(), OpAPI); err != nil {
		t.Errorf("a live context gives %v, want nil", err)
	}
}
