package errors

import (
	"fmt"
	"time"
)

type ErrorCategory string

const (
	ErrorNetwork     ErrorCategory = "network"
	ErrorAuth        ErrorCategory = "auth"
	ErrorValidation  ErrorCategory = "validation"
	ErrorConfig      ErrorCategory = "config"
	ErrorAPI         ErrorCategory = "api"
	ErrorTimeout     ErrorCategory = "timeout"
	ErrorPermission  ErrorCategory = "permission"
	ErrorUnavailable ErrorCategory = "unavailable"
	ErrorInternal    ErrorCategory = "internal"
)

type ErrorSeverity string

const (
	SeverityLow      ErrorSeverity = "low"
	SeverityMedium   ErrorSeverity = "medium"
	SeverityHigh     ErrorSeverity = "high"
	SeverityCritical ErrorSeverity = "critical"
)

type ArgonautError struct {
	Category    ErrorCategory          `json:"category"`
	Severity    ErrorSeverity          `json:"severity"`
	Code        string                 `json:"code"`
	Message     string                 `json:"message"`
	Details     string                 `json:"details,omitempty"`
	Cause       error                  `json:"cause,omitempty"`
	Recoverable bool                   `json:"recoverable"`
	UserAction  string                 `json:"userAction,omitempty"`
	Timestamp   time.Time              `json:"timestamp"`
	Context     map[string]interface{} `json:"context,omitempty"`
}

func (e *ArgonautError) Error() string {
	if e.Details != "" {
		return fmt.Sprintf("[%s:%s] %s: %s", e.Category, e.Code, e.Message, e.Details)
	}
	return fmt.Sprintf("[%s:%s] %s", e.Category, e.Code, e.Message)
}

func (e *ArgonautError) Unwrap() error {
	return e.Cause
}

func (e *ArgonautError) Is(target error) bool {
	if t, ok := target.(*ArgonautError); ok {
		return e.Category == t.Category && e.Code == t.Code
	}
	return false
}

func (e *ArgonautError) WithContext(key string, value interface{}) *ArgonautError {
	if e.Context == nil {
		e.Context = make(map[string]interface{})
	}
	e.Context[key] = value
	return e
}

func (e *ArgonautError) WithCause(cause error) *ArgonautError {
	e.Cause = cause
	return e
}

func (e *ArgonautError) WithUserAction(action string) *ArgonautError {
	e.UserAction = action
	return e
}

func New(category ErrorCategory, code, message string) *ArgonautError {
	return &ArgonautError{
		Category:    category,
		Severity:    SeverityMedium,
		Code:        code,
		Message:     message,
		Recoverable: false,
		Timestamp:   time.Now(),
	}
}

func Wrap(err error, category ErrorCategory, code, message string) *ArgonautError {
	return &ArgonautError{
		Category:    category,
		Severity:    SeverityMedium,
		Code:        code,
		Message:     message,
		Cause:       err,
		Recoverable: false,
		Timestamp:   time.Now(),
	}
}

func ValidationError(code, message string) *ArgonautError {
	return New(ErrorValidation, code, message).
		WithSeverity(SeverityMedium).
		WithUserAction("Please check your input and try again")
}

func ConfigError(code, message string) *ArgonautError {
	return New(ErrorConfig, code, message).
		WithSeverity(SeverityHigh).
		WithUserAction("Please check your ArgoCD configuration")
}

func TimeoutError(code, message string) *ArgonautError {
	return New(ErrorTimeout, code, message).
		WithSeverity(SeverityMedium).
		AsRecoverable().
		WithUserAction("The operation timed out. Please try again")
}

func (e *ArgonautError) WithSeverity(severity ErrorSeverity) *ArgonautError {
	e.Severity = severity
	return e
}

func (e *ArgonautError) WithDetails(details string) *ArgonautError {
	e.Details = details
	return e
}

func (e *ArgonautError) AsRecoverable() *ArgonautError {
	e.Recoverable = true
	return e
}

func (e *ArgonautError) AsNonRecoverable() *ArgonautError {
	e.Recoverable = false
	return e
}

func (e *ArgonautError) IsRecoverable() bool {
	return e.Recoverable
}

func (e *ArgonautError) IsCritical() bool {
	return e.Severity == SeverityCritical
}

func (e *ArgonautError) IsCategory(category ErrorCategory) bool {
	return e.Category == category
}

func (e *ArgonautError) IsCode(code string) bool {
	return e.Code == code
}
