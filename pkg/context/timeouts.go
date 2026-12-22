package context

import (
	"context"
	"fmt"
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

type TimeoutConfig struct {
	Default  time.Duration
	API      time.Duration
	Stream   time.Duration
	Auth     time.Duration
	Sync     time.Duration
	Resource time.Duration
	UI       time.Duration
}

var DefaultTimeouts = TimeoutConfig{
	Default:  5 * time.Second,
	API:      10 * time.Second,
	Stream:   0,
	Auth:     10 * time.Second,
	Sync:     10 * time.Second,
	Resource: 10 * time.Second,
	UI:       2 * time.Second,
}

type OperationType string

const (
	OpAPI      OperationType = "api"
	OpStream   OperationType = "stream"
	OpAuth     OperationType = "auth"
	OpSync     OperationType = "sync"
	OpResource OperationType = "resource"
	OpUI       OperationType = "ui"
)

// timeoutDurationKey is used to store the original timeout duration in the context
// so error handlers can report the configured value (not the remaining time).
type timeoutDurationKey struct{}

func withTimeoutTagged(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	ctx = context.WithValue(ctx, timeoutDurationKey{}, timeout)
	return ctx, cancel
}

func GetTimeoutDuration(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(timeoutDurationKey{}).(time.Duration)
	return d, ok
}

func WithTimeout(parent context.Context, opType OperationType) (context.Context, context.CancelFunc) {
	timeout := getTimeoutForOperation(opType)
	if timeout == 0 {
		ctx, cancel := context.WithCancel(parent)
		return ctx, cancel
	}
	return withTimeoutTagged(parent, timeout)
}

func WithCancel(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(parent)
}

func getTimeoutForOperation(opType OperationType) time.Duration {
	switch opType {
	case OpAPI:
		return DefaultTimeouts.API
	case OpStream:
		return DefaultTimeouts.Stream
	case OpAuth:
		return DefaultTimeouts.Auth
	case OpSync:
		return DefaultTimeouts.Sync
	case OpResource:
		return DefaultTimeouts.Resource
	case OpUI:
		return DefaultTimeouts.UI
	default:
		return DefaultTimeouts.Default
	}
}

func HandleTimeout(ctx context.Context, opType OperationType) *apperrors.ArgonautError {
	if ctx.Err() == context.DeadlineExceeded {
		return apperrors.TimeoutError(
			"OPERATION_TIMEOUT",
			fmt.Sprintf("Operation timed out after %v", getTimeoutForOperation(opType)),
		).WithDetails(fmt.Sprintf("Operation type: %s", opType))
	}

	if ctx.Err() == context.Canceled {
		return apperrors.New(
			apperrors.ErrorInternal,
			"OPERATION_CANCELED",
			"Operation was canceled",
		).WithDetails(fmt.Sprintf("Operation type: %s", opType))
	}

	return nil
}

type RetryableContext struct {
	Context    context.Context
	Cancel     context.CancelFunc
	Attempt    int
	MaxRetries int
	OpType     OperationType
}

func WithAPITimeout(parent context.Context) (context.Context, context.CancelFunc) {
	return WithTimeout(parent, OpAPI)
}

func WithSyncTimeout(parent context.Context) (context.Context, context.CancelFunc) {
	return WithTimeout(parent, OpSync)
}

func WithResourceTimeout(parent context.Context) (context.Context, context.CancelFunc) {
	return WithTimeout(parent, OpResource)
}

func WithMinAPITimeout(parent context.Context, minTimeout time.Duration) (context.Context, context.CancelFunc) {
	timeout := DefaultTimeouts.API
	if minTimeout > timeout {
		timeout = minTimeout
	}
	return withTimeoutTagged(parent, timeout)
}

func SetRequestTimeout(timeout time.Duration) {
	DefaultTimeouts.API = timeout
	DefaultTimeouts.Auth = timeout
	DefaultTimeouts.Sync = timeout
	DefaultTimeouts.Resource = timeout
	DefaultTimeouts.Default = timeout
}
