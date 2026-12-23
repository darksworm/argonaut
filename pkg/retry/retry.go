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

type RetryConfig struct {
	MaxAttempts  int                                 `json:"maxAttempts"`
	InitialDelay time.Duration                       `json:"initialDelay"`
	MaxDelay     time.Duration                       `json:"maxDelay"`
	Multiplier   float64                             `json:"multiplier"`
	Jitter       bool                                `json:"jitter"`
	ShouldRetry  func(*apperrors.ArgonautError) bool `json:"-"`
}

func envInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func envDuration(name string, def time.Duration) time.Duration {
	if v := os.Getenv(name); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return def
}

var NetworkConfig = RetryConfig{
	MaxAttempts:  envInt("ARGONAUT_RETRY_MAX_ATTEMPTS", 5),
	InitialDelay: envDuration("ARGONAUT_RETRY_INITIAL_DELAY", 500*time.Millisecond),
	MaxDelay:     10 * time.Second,
	Multiplier:   1.5,
	Jitter:       true,
	ShouldRetry:  NetworkShouldRetry,
}

var APIConfig = RetryConfig{
	MaxAttempts:  3,
	InitialDelay: 1 * time.Second,
	MaxDelay:     15 * time.Second,
	Multiplier:   2.0,
	Jitter:       true,
	ShouldRetry:  APIShouldRetry,
}

type RetryFunc func(attempt int) error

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
			return err
		}

		if attempt >= config.MaxAttempts {
			break
		}
		if waitErr := run.waitBeforeRetry(ctx, attempt); waitErr != nil {
			return waitErr
		}
	}

	return exhaustedError(lastErr, config.MaxAttempts)
}

type retryRun struct {
	config RetryConfig
	logger *cblog.Logger
}

func (r retryRun) logSuccess(attempt int, duration time.Duration) {
	if attempt > 1 {
		r.logger.Info("Operation succeeded", "attempts", attempt, "took", duration)
	}
}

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

func asArgonautError(err error) *apperrors.ArgonautError {
	if ae, ok := err.(*apperrors.ArgonautError); ok {
		return ae
	}
	return apperrors.Wrap(err, apperrors.ErrorInternal, "RETRY_OPERATION_FAILED", "Operation failed during retry")
}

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

func exhaustedError(lastErr error, maxAttempts int) error {
	if argErr, ok := lastErr.(*apperrors.ArgonautError); ok {
		return argErr.WithContext("retryAttempts", maxAttempts)
	}

	return apperrors.Wrap(lastErr, apperrors.ErrorInternal, "RETRY_EXHAUSTED",
		"All retry attempts failed").
		WithContext("maxAttempts", maxAttempts).
		WithUserAction("The operation failed after multiple attempts. Check your connection and try again")
}

func calculateDelay(attempt int, config RetryConfig) time.Duration {
	delay := time.Duration(float64(config.InitialDelay) * math.Pow(config.Multiplier, float64(attempt-1)))

	if delay > config.MaxDelay {
		delay = config.MaxDelay
	}

	if config.Jitter {
		jitter := time.Duration(rand.Float64() * float64(delay) * 0.1)
		delay = delay + jitter
	}

	return delay
}

func NetworkShouldRetry(err *apperrors.ArgonautError) bool {
	if err == nil {
		return false
	}

	switch err.Category {
	case apperrors.ErrorNetwork:
		return true
	case apperrors.ErrorTimeout:
		return err.IsCode("NETWORK_TIMEOUT")
	case apperrors.ErrorAuth, apperrors.ErrorValidation, apperrors.ErrorPermission:
		return false
	case apperrors.ErrorAPI:
		return err.IsCode("CONNECTION_REFUSED") ||
			err.IsCode("TIMEOUT") ||
			err.IsCode("SERVICE_UNAVAILABLE") ||
			err.IsCode("RATE_LIMITED") ||
			err.IsCode("SERVER_ERROR")
	default:
		return err.Recoverable
	}
}

func APIShouldRetry(err *apperrors.ArgonautError) bool {
	if err == nil {
		return false
	}

	switch err.Category {
	case apperrors.ErrorAuth, apperrors.ErrorValidation, apperrors.ErrorPermission:
		return false
	case apperrors.ErrorNetwork:
		return true
	case apperrors.ErrorTimeout:
		return err.IsCode("NETWORK_TIMEOUT")
	case apperrors.ErrorAPI:
		return err.IsCode("SERVER_ERROR") ||
			err.IsCode("RATE_LIMITED") ||
			err.IsCode("SERVICE_UNAVAILABLE") ||
			err.IsCode("TIMEOUT")
	default:
		return err.Recoverable
	}
}

type RetryableOperation struct {
	Name    string
	Config  RetryConfig
	Logger  *cblog.Logger
	Context context.Context
}

func NewRetryableOperation(name string, config RetryConfig) *RetryableOperation {
	return &RetryableOperation{
		Name:    name,
		Config:  config,
		Logger:  cblog.With("component", "retry", "operation", name),
		Context: context.Background(),
	}
}

func (ro *RetryableOperation) WithContext(ctx context.Context) *RetryableOperation {
	ro.Context = ctx
	return ro
}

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

func RetryNetworkOperation(ctx context.Context, name string, fn RetryFunc) error {
	op := NewRetryableOperation(name, NetworkConfig).WithContext(ctx)
	return op.Execute(fn)
}

func RetryAPIOperation(ctx context.Context, name string, fn RetryFunc) error {
	op := NewRetryableOperation(name, APIConfig).WithContext(ctx)
	return op.Execute(fn)
}
