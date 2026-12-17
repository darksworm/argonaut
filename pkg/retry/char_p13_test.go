package retry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	cblog "github.com/charmbracelet/log"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

// p13CaptureLogs routes the default logger, which RetryWithBackoff derives its
// logger from, into a buffer as JSON at debug level.
func p13CaptureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	prev := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(buf, cblog.Options{Level: cblog.DebugLevel, Formatter: cblog.JSONFormatter}))
	t.Cleanup(func() { cblog.SetDefault(prev) })
	return buf
}

// p13Logs renders each captured line as "level msg k=v ...", keys sorted,
// with the wall-clock "took" value masked.
func p13Logs(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line != "" {
			out = append(out, p13LogLine(t, line))
		}
	}
	return out
}

func p13LogLine(t *testing.T, line string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("log line is not JSON: %q: %v", line, err)
	}
	parts := []string{fmt.Sprint(m["level"]), fmt.Sprint(m["msg"])}
	delete(m, "level")
	delete(m, "msg")
	if _, ok := m["took"]; ok {
		m["took"] = "<took>"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, m[k]))
	}
	return strings.Join(parts, " ")
}

// p13Describe prints every field of an ArgonautError except the timestamp,
// which it only reports as set or not.
func p13Describe(err error) string {
	ae, ok := err.(*apperrors.ArgonautError)
	if !ok {
		return fmt.Sprintf("plain %T: %v", err, err)
	}
	return fmt.Sprintf("cat=%s sev=%s code=%s msg=%q details=%q cause=%v recoverable=%v action=%q ctx=%v ts=%v",
		ae.Category, ae.Severity, ae.Code, ae.Message, ae.Details, ae.Cause, ae.Recoverable, ae.UserAction,
		ae.Context, !ae.Timestamp.IsZero())
}

// p13Script is the operation under retry: attempt n returns errs[n-1], or nil
// past the end. It records the attempts it saw and what ShouldRetry was given.
type p13Script struct {
	errs     []error
	retry    bool
	attempts []int
	judged   []*apperrors.ArgonautError
	onCall   func(attempt int)
}

func (s *p13Script) fn(attempt int) error {
	s.attempts = append(s.attempts, attempt)
	if s.onCall != nil {
		s.onCall(attempt)
	}
	if attempt-1 < len(s.errs) {
		return s.errs[attempt-1]
	}
	return nil
}

func (s *p13Script) shouldRetry(e *apperrors.ArgonautError) bool {
	s.judged = append(s.judged, e)
	return s.retry
}

func (s *p13Script) config(maxAttempts int) RetryConfig {
	return RetryConfig{
		MaxAttempts:  maxAttempts,
		InitialDelay: time.Millisecond,
		MaxDelay:     4 * time.Millisecond,
		Multiplier:   3,
		ShouldRetry:  s.shouldRetry,
	}
}

// p13Equal reports a mismatch at the caller's line.
func p13Equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("\n got: %v\nwant: %v", got, want)
	}
}

func p13Lines(t *testing.T, got, want []string) {
	t.Helper()
	p13Equal(t, strings.Join(got, "\n"), strings.Join(want, "\n"))
}

func p13Attempts(s *p13Script) string { return fmt.Sprint(s.attempts) }

const p13WrappedText = "[internal:RETRY_OPERATION_FAILED] Operation failed during retry"

func TestChar_P13_RetryFirstAttemptSucceeds(t *testing.T) {
	logs := p13CaptureLogs(t)
	s := &p13Script{retry: true}
	err := RetryWithBackoff(context.Background(), s.config(3), s.fn)
	p13Equal(t, err, nil)
	p13Equal(t, p13Attempts(s), "[1]")
	p13Equal(t, len(s.judged), 0)
	p13Lines(t, p13Logs(t, logs), nil)
}

func TestChar_P13_RetrySucceedsOnThirdAttempt(t *testing.T) {
	logs := p13CaptureLogs(t)
	plain := errors.New("dial failed")
	argErr := apperrors.New(apperrors.ErrorNetwork, "NET_DOWN", "network down")
	s := &p13Script{errs: []error{plain, argErr}, retry: true}
	err := RetryWithBackoff(context.Background(), s.config(5), s.fn)
	p13Equal(t, err, nil)
	p13Equal(t, p13Attempts(s), "[1 2 3]")
	p13Equal(t, len(s.judged), 2)
	p13Equal(t, p13Describe(s.judged[0]),
		`cat=internal sev=medium code=RETRY_OPERATION_FAILED msg="Operation failed during retry" details="" cause=dial failed recoverable=false action="" ctx=map[] ts=true`)
	p13Equal(t, s.judged[0].Cause, plain)
	p13Equal(t, s.judged[1], argErr)
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=" + p13WrappedText + " maxAttempts=5 took=<took>",
		"debug Waiting before next attempt component=retry delay=1ms nextAttempt=2",
		"warn Attempt failed attempt=2 component=retry err=[network:NET_DOWN] network down maxAttempts=5 took=<took>",
		"debug Waiting before next attempt component=retry delay=3ms nextAttempt=3",
		"info Operation succeeded attempts=3 component=retry took=<took>",
	})
	p13Equal(t, fmt.Sprint(argErr.Context), "map[]")
}

func TestChar_P13_RetrySucceedsOnSecondAttempt(t *testing.T) {
	logs := p13CaptureLogs(t)
	s := &p13Script{errs: []error{errors.New("once")}, retry: true}
	err := RetryWithBackoff(context.Background(), s.config(2), s.fn)
	p13Equal(t, err, nil)
	p13Equal(t, p13Attempts(s), "[1 2]")
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=" + p13WrappedText + " maxAttempts=2 took=<took>",
		"debug Waiting before next attempt component=retry delay=1ms nextAttempt=2",
		"info Operation succeeded attempts=2 component=retry took=<took>",
	})
}

func TestChar_P13_RetryDelayIsCappedAtMaxDelay(t *testing.T) {
	logs := p13CaptureLogs(t)
	fail := apperrors.New(apperrors.ErrorNetwork, "NET_DOWN", "network down")
	s := &p13Script{errs: []error{fail, fail, fail, fail}, retry: true}
	err := RetryWithBackoff(context.Background(), s.config(5), s.fn)
	p13Equal(t, err, nil)
	var waits []string
	for _, l := range p13Logs(t, logs) {
		if strings.HasPrefix(l, "debug") {
			waits = append(waits, l)
		}
	}
	p13Lines(t, waits, []string{
		"debug Waiting before next attempt component=retry delay=1ms nextAttempt=2",
		"debug Waiting before next attempt component=retry delay=3ms nextAttempt=3",
		"debug Waiting before next attempt component=retry delay=4ms nextAttempt=4",
		"debug Waiting before next attempt component=retry delay=4ms nextAttempt=5",
	})
}

func TestChar_P13_RetryNotRetriedReturnsOriginalPlainError(t *testing.T) {
	logs := p13CaptureLogs(t)
	plain := errors.New("bad request")
	s := &p13Script{errs: []error{plain}, retry: false}
	err := RetryWithBackoff(context.Background(), s.config(3), s.fn)
	p13Equal(t, err, plain)
	p13Equal(t, p13Attempts(s), "[1]")
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=" + p13WrappedText + " maxAttempts=3 took=<took>",
		"info Not retrying due to error type category=internal component=retry",
	})
}

func TestChar_P13_RetryNotRetriedReturnsOriginalArgonautError(t *testing.T) {
	logs := p13CaptureLogs(t)
	argErr := apperrors.New(apperrors.ErrorAuth, "UNAUTHORIZED", "token expired")
	s := &p13Script{errs: []error{argErr}, retry: false}
	err := RetryWithBackoff(context.Background(), s.config(3), s.fn)
	p13Equal(t, err, error(argErr))
	p13Equal(t, fmt.Sprint(argErr.Context), "map[]")
	p13Equal(t, s.judged[0], argErr)
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=[auth:UNAUTHORIZED] token expired maxAttempts=3 took=<took>",
		"info Not retrying due to error type category=auth component=retry",
	})
}

func TestChar_P13_RetryExhaustedArgonautErrorGetsAttemptCount(t *testing.T) {
	logs := p13CaptureLogs(t)
	e1 := apperrors.New(apperrors.ErrorNetwork, "E1", "first")
	e2 := apperrors.New(apperrors.ErrorNetwork, "E2", "second")
	e3 := apperrors.New(apperrors.ErrorNetwork, "E3", "third")
	s := &p13Script{errs: []error{e1, e2, e3}, retry: true}
	err := RetryWithBackoff(context.Background(), s.config(3), s.fn)
	p13Equal(t, err, error(e3))
	p13Equal(t, p13Describe(e3),
		`cat=network sev=medium code=E3 msg="third" details="" cause=<nil> recoverable=false action="" ctx=map[retryAttempts:3] ts=true`)
	p13Equal(t, fmt.Sprint(e1.Context, e2.Context), "map[] map[]")
	p13Equal(t, p13Attempts(s), "[1 2 3]")
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=[network:E1] first maxAttempts=3 took=<took>",
		"debug Waiting before next attempt component=retry delay=1ms nextAttempt=2",
		"warn Attempt failed attempt=2 component=retry err=[network:E2] second maxAttempts=3 took=<took>",
		"debug Waiting before next attempt component=retry delay=3ms nextAttempt=3",
		"warn Attempt failed attempt=3 component=retry err=[network:E3] third maxAttempts=3 took=<took>",
	})
}

func TestChar_P13_RetryExhaustedPlainErrorIsWrapped(t *testing.T) {
	logs := p13CaptureLogs(t)
	p1, p2 := errors.New("refused 1"), errors.New("refused 2")
	s := &p13Script{errs: []error{p1, p2}, retry: true}
	err := RetryWithBackoff(context.Background(), s.config(2), s.fn)
	p13Equal(t, p13Describe(err),
		`cat=internal sev=medium code=RETRY_EXHAUSTED msg="All retry attempts failed" details="" cause=refused 2 recoverable=false action="The operation failed after multiple attempts. Check your connection and try again" ctx=map[maxAttempts:2] ts=true`)
	p13Equal(t, errors.Unwrap(err), p2)
	p13Equal(t, p13Attempts(s), "[1 2]")
	p13Equal(t, len(s.judged), 2)
	p13Equal(t, s.judged[0] != s.judged[1], true)
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=" + p13WrappedText + " maxAttempts=2 took=<took>",
		"debug Waiting before next attempt component=retry delay=1ms nextAttempt=2",
		"warn Attempt failed attempt=2 component=retry err=" + p13WrappedText + " maxAttempts=2 took=<took>",
	})
}

func TestChar_P13_RetryDoesNotWaitAfterLastAttempt(t *testing.T) {
	logs := p13CaptureLogs(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	fail := apperrors.New(apperrors.ErrorNetwork, "NET_DOWN", "network down")
	s := &p13Script{errs: []error{fail}, retry: true}
	cfg := s.config(1)
	cfg.InitialDelay = time.Hour
	cfg.MaxDelay = time.Hour
	err := RetryWithBackoff(ctx, cfg, s.fn)
	p13Equal(t, err, error(fail))
	p13Equal(t, fmt.Sprint(fail.Context), "map[retryAttempts:1]")
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=[network:NET_DOWN] network down maxAttempts=1 took=<took>",
	})
}

func TestChar_P13_RetryContextCancelledDuringAttempt(t *testing.T) {
	logs := p13CaptureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &p13Script{errs: []error{errors.New("x"), errors.New("y")}, retry: true}
	s.onCall = func(int) { cancel() }
	err := RetryWithBackoff(ctx, s.config(3), s.fn)
	p13Equal(t, p13Describe(err),
		`cat=timeout sev=medium code=RETRY_CANCELLED msg="Retry cancelled due to context" details="" cause=context canceled recoverable=false action="" ctx=map[] ts=true`)
	p13Equal(t, errors.Unwrap(err), context.Canceled)
	p13Equal(t, p13Attempts(s), "[1]")
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=" + p13WrappedText + " maxAttempts=3 took=<took>",
		"info Context cancelled, stopping retry attempts component=retry",
	})
}

// p13LateCancelCtx reports no error on its first Err call and is cancelled
// afterwards; its Done channel is closed from the start. It drives the wait
// branch of RetryWithBackoff without timing races.
type p13LateCancelCtx struct {
	context.Context
	done  chan struct{}
	calls int
}

func p13NewLateCancelCtx() *p13LateCancelCtx {
	c := &p13LateCancelCtx{Context: context.Background(), done: make(chan struct{})}
	close(c.done)
	return c
}

func (c *p13LateCancelCtx) Done() <-chan struct{} { return c.done }

func (c *p13LateCancelCtx) Err() error {
	c.calls++
	if c.calls == 1 {
		return nil
	}
	return context.Canceled
}

func TestChar_P13_RetryContextCancelledDuringWait(t *testing.T) {
	logs := p13CaptureLogs(t)
	ctx := p13NewLateCancelCtx()
	s := &p13Script{errs: []error{errors.New("x"), errors.New("y")}, retry: true}
	cfg := s.config(3)
	cfg.InitialDelay = time.Hour
	cfg.MaxDelay = time.Hour
	err := RetryWithBackoff(ctx, cfg, s.fn)
	p13Equal(t, p13Describe(err),
		`cat=timeout sev=medium code=RETRY_CANCELLED msg="Retry cancelled due to context" details="" cause=context canceled recoverable=false action="" ctx=map[] ts=true`)
	p13Equal(t, p13Attempts(s), "[1]")
	p13Equal(t, ctx.calls, 2)
	p13Lines(t, p13Logs(t, logs), []string{
		"warn Attempt failed attempt=1 component=retry err=" + p13WrappedText + " maxAttempts=3 took=<took>",
		"debug Waiting before next attempt component=retry delay=1h0m0s nextAttempt=2",
	})
}

func TestChar_P13_RetryCancelOnLastAttemptReportsExhausted(t *testing.T) {
	logs := p13CaptureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	last := errors.New("y")
	s := &p13Script{errs: []error{errors.New("x"), last}, retry: true}
	s.onCall = func(attempt int) {
		if attempt == 2 {
			cancel()
		}
	}
	err := RetryWithBackoff(ctx, s.config(2), s.fn)
	p13Equal(t, err.(*apperrors.ArgonautError).Code, "RETRY_EXHAUSTED")
	p13Equal(t, errors.Unwrap(err), last)
	p13Equal(t, p13Attempts(s), "[1 2]")
	p13Equal(t, len(p13Logs(t, logs)), 3)
}

// MaxAttempts 0 never calls the operation and still reports exhaustion, with
// a nil cause. Pinned as it is.
func TestChar_P13_RetryZeroAttemptsNeverCallsFn(t *testing.T) {
	logs := p13CaptureLogs(t)
	s := &p13Script{retry: true}
	err := RetryWithBackoff(context.Background(), s.config(0), s.fn)
	p13Equal(t, p13Describe(err),
		`cat=internal sev=medium code=RETRY_EXHAUSTED msg="All retry attempts failed" details="" cause=<nil> recoverable=false action="The operation failed after multiple attempts. Check your connection and try again" ctx=map[maxAttempts:0] ts=true`)
	p13Equal(t, p13Attempts(s), "[]")
	p13Lines(t, p13Logs(t, logs), nil)
}
