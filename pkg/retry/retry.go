package retry

import (
	"context"
	"math"
	"math/rand"
	"os"
	"strconv"
	"time"

	cblog "github.com/charmbracelet/log"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

// RetryConfig configures retry behavior
type RetryConfig struct {
	MaxAttempts  int                                 `json:"maxAttempts"`
	InitialDelay time.Duration                       `json:"initialDelay"`
	MaxDelay     time.Duration                       `json:"maxDelay"`
	Multiplier   float64                             `json:"multiplier"`
	Jitter       bool                                `json:"jitter"`
	ShouldRetry  func(*apperrors.ArgonautError) bool `json:"-"`
}

// envInt reads a positive integer from env, falling back to def.
func envInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// envDuration reads a duration from env (e.g. "50ms"), falling back to def.
func envDuration(name string, def time.Duration) time.Duration {
	if v := os.Getenv(name); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return def
}

// NetworkConfig is optimized for network operations.
// MaxAttempts and InitialDelay are overridable via
// ARGONAUT_RETRY_MAX_ATTEMPTS / ARGONAUT_RETRY_INITIAL_DELAY for tests.
var NetworkConfig = RetryConfig{
	MaxAttempts:  envInt("ARGONAUT_RETRY_MAX_ATTEMPTS", 5),
	InitialDelay: envDuration("ARGONAUT_RETRY_INITIAL_DELAY", 500*time.Millisecond),
	MaxDelay:     10 * time.Second,
	Multiplier:   1.5,
	Jitter:       true,
	ShouldRetry:  NetworkShouldRetry,
}

// APIConfig is optimized for API operations
var APIConfig = RetryConfig{
	MaxAttempts:  3,
	InitialDelay: 1 * time.Second,
	MaxDelay:     15 * time.Second,
	Multiplier:   2.0,
	Jitter:       true,
	ShouldRetry:  APIShouldRetry,
}

// RetryFunc is a function that can be retried
type RetryFunc func(attempt int) error

// RetryWithBackoff executes a function with exponential backoff retry logic
func RetryWithBackoff(ctx context.Context, config RetryConfig, fn RetryFunc) error {
	run := retryRun{config: config, logger: cblog.With("component", "retry")}
	var lastErr error
	for attempt := 1; attempt <= config.MaxAttempts; attempt++ {
		startTime := time.Now()
		err := fn(attempt)
		duration := time.Since(startTime)

		if err == nil {
			run.logSuccess(attempt, duration)
			return nil
		}

		lastErr = err
		if !run.shouldRetry(attempt, err, duration) {
			// Return the original error to preserve its message/details
			return err
		}

		// Don't sleep after the last attempt
		if attempt >= config.MaxAttempts {
			break
		}
		if waitErr := run.waitBeforeRetry(ctx, attempt); waitErr != nil {
			return waitErr
		}
	}

	return exhaustedError(lastErr, config.MaxAttempts)
}

// retryRun holds what the steps of one RetryWithBackoff call share.
type retryRun struct {
	config RetryConfig
	logger *cblog.Logger
}

func (r retryRun) logSuccess(attempt int, duration time.Duration) {
	if attempt > 1 {
		r.logger.Info("Operation succeeded", "attempts", attempt, "took", duration)
	}
}

// shouldRetry logs the failed attempt and asks the config whether to try again.
func (r retryRun) shouldRetry(attempt int, err error, duration time.Duration) bool {
	argErr := asArgonautError(err)

	r.logger.Warn("Attempt failed",
		"attempt", attempt, "maxAttempts", r.config.MaxAttempts, "took", duration, "err", argErr.Error())

	if !r.config.ShouldRetry(argErr) {
		r.logger.Info("Not retrying due to error type", "category", argErr.Category)
		return false
	}
	return true
}

// asArgonautError converts err to a structured error for logging/decision only.
func asArgonautError(err error) *apperrors.ArgonautError {
	if ae, ok := err.(*apperrors.ArgonautError); ok {
		return ae
	}
	// Create a temporary wrapper for categorization, but prefer returning the original error later
	return apperrors.Wrap(err, apperrors.ErrorInternal, "RETRY_OPERATION_FAILED", "Operation failed during retry")
}

// waitBeforeRetry sleeps for the backoff delay of attempt. It returns an error
// when ctx is cancelled before or during the wait.
func (r retryRun) waitBeforeRetry(ctx context.Context, attempt int) error {
	if ctx.Err() != nil {
		r.logger.Info("Context cancelled, stopping retry attempts")
		return apperrors.Wrap(ctx.Err(), apperrors.ErrorTimeout, "RETRY_CANCELLED", "Retry cancelled due to context")
	}

	delay := calculateDelay(attempt, r.config)
	r.logger.Debug("Waiting before next attempt", "delay", delay, "nextAttempt", attempt+1)

	select {
	case <-ctx.Done():
		return apperrors.Wrap(ctx.Err(), apperrors.ErrorTimeout, "RETRY_CANCELLED", "Retry cancelled due to context")
	case <-time.After(delay):
		return nil
	}
}

// exhaustedError builds the error returned when all attempts failed.
func exhaustedError(lastErr error, maxAttempts int) error {
	if argErr, ok := lastErr.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("retryAttempts", maxAttempts)
	}

	return apperrors.Wrap(lastErr, apperrors.ErrorInternal, "RETRY_EXHAUSTED",
		"All retry attempts failed").
		WithContext("maxAttempts", maxAttempts).
		WithUserAction("The operation failed after multiple attempts. Check your connection and try again")
}

// calculateDelay calculates the delay for the next retry attempt
func calculateDelay(attempt int, config RetryConfig) time.Duration {
	// Calculate exponential backoff
	delay := time.Duration(float64(config.InitialDelay) * math.Pow(config.Multiplier, float64(attempt-1)))

	// Apply maximum delay
	if delay > config.MaxDelay {
		delay = config.MaxDelay
	}

	// Apply jitter to prevent thundering herd
	if config.Jitter {
		jitter := time.Duration(rand.Float64() * float64(delay) * 0.1) // 10% jitter
		delay = delay + jitter
	}

	return delay
}

// NetworkShouldRetry determines if network errors should be retried
func NetworkShouldRetry(err *apperrors.ArgonautError) bool {
	if err == nil {
		return false
	}

	// Retry most network and timeout errors
	switch err.Category {
	case apperrors.ErrorNetwork:
		return true
	case apperrors.ErrorTimeout:
		// Don't retry user-initiated timeouts - show immediately
		return err.IsCode("NETWORK_TIMEOUT")
	case apperrors.ErrorAuth, apperrors.ErrorValidation, apperrors.ErrorPermission:
		return false
	case apperrors.ErrorAPI:
		// Only retry certain API errors
		return err.IsCode("CONNECTION_REFUSED") ||
			err.IsCode("TIMEOUT") ||
			err.IsCode("SERVICE_UNAVAILABLE") ||
			err.IsCode("RATE_LIMITED") ||
			err.IsCode("SERVER_ERROR")
	default:
		return err.Recoverable
	}
}

// APIShouldRetry determines if API errors should be retried
func APIShouldRetry(err *apperrors.ArgonautError) bool {
	if err == nil {
		return false
	}

	// Don't retry client errors (4xx) except for specific cases
	switch err.Category {
	case apperrors.ErrorAuth, apperrors.ErrorValidation, apperrors.ErrorPermission:
		return false
	case apperrors.ErrorNetwork:
		return true
	case apperrors.ErrorTimeout:
		// Don't retry user-initiated timeouts (REQUEST_TIMEOUT) - show immediately
		// Only retry network-level timeouts (NETWORK_TIMEOUT)
		return err.IsCode("NETWORK_TIMEOUT")
	case apperrors.ErrorAPI:
		// Retry server errors and rate limits, but not client errors
		return err.IsCode("SERVER_ERROR") ||
			err.IsCode("RATE_LIMITED") ||
			err.IsCode("SERVICE_UNAVAILABLE") ||
			err.IsCode("TIMEOUT")
	default:
		return err.Recoverable
	}
}

// RetryableOperation wraps an operation with retry logic
type RetryableOperation struct {
	Name    string
	Config  RetryConfig
	Logger  *cblog.Logger
	Context context.Context
}

// NewRetryableOperation creates a new retryable operation
func NewRetryableOperation(name string, config RetryConfig) *RetryableOperation {
	return &RetryableOperation{
		Name:    name,
		Config:  config,
		Logger:  cblog.With("component", "retry", "operation", name),
		Context: context.Background(),
	}
}

// WithContext sets the context for the operation
func (ro *RetryableOperation) WithContext(ctx context.Context) *RetryableOperation {
	ro.Context = ctx
	return ro
}

// Execute executes the operation with retry logic
func (ro *RetryableOperation) Execute(fn RetryFunc) error {
	ro.Logger.Debug("Starting retryable operation")

	startTime := time.Now()
	err := RetryWithBackoff(ro.Context, ro.Config, fn)
	duration := time.Since(startTime)

	if err != nil {
		ro.Logger.Error("Operation failed", "took", duration, "err", err)
	} else {
		ro.Logger.Debug("Operation completed", "took", duration)
	}

	return err
}

// Convenience functions for common retry patterns

// RetryNetworkOperation retries a network operation with appropriate config
func RetryNetworkOperation(ctx context.Context, name string, fn RetryFunc) error {
	op := NewRetryableOperation(name, NetworkConfig).WithContext(ctx)
	return op.Execute(fn)
}

// RetryAPIOperation retries an API operation with appropriate config
func RetryAPIOperation(ctx context.Context, name string, fn RetryFunc) error {
	op := NewRetryableOperation(name, APIConfig).WithContext(ctx)
	return op.Execute(fn)
}
