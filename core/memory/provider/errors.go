// Package provider is the single path for every external AI call the memory
// subsystem makes. It classifies errors, enforces one global concurrency budget
// per configured provider, rate-limits, times out, retries transient failures
// with backoff and jitter, and reports usage and health to the caller.
//
// It knows nothing about memos, sources or the memory database: it takes
// sanitized text and returns vectors or completions.
package provider

import (
	stderrors "errors"
	"fmt"
	"time"
)

// ErrorCode is a stable, safe classification of a provider failure. The same
// codes are stored on jobs, shown in the GUI and returned over the API and MCP,
// so they must stay provider independent.
type ErrorCode string

const (
	// CodeRateLimited means the provider asked us to slow down (HTTP 429).
	CodeRateLimited ErrorCode = "RATE_LIMITED"
	// CodeAuthenticationFailed means the credential is missing or rejected.
	CodeAuthenticationFailed ErrorCode = "AUTHENTICATION_FAILED"
	// CodeProviderUnavailable means the provider failed or is unreachable.
	CodeProviderUnavailable ErrorCode = "PROVIDER_UNAVAILABLE"
	// CodeTimeout means the request exceeded the configured timeout.
	CodeTimeout ErrorCode = "TIMEOUT"
	// CodeNetworkError means the connection or TLS handshake failed.
	CodeNetworkError ErrorCode = "NETWORK_ERROR"
	// CodeInvalidRequest means the provider rejected the request shape.
	CodeInvalidRequest ErrorCode = "INVALID_REQUEST"
	// CodeInvalidResponse means the response was not the expected shape.
	CodeInvalidResponse ErrorCode = "INVALID_RESPONSE"
	// CodeModelUnavailable means the model does not exist or is not accessible.
	CodeModelUnavailable ErrorCode = "MODEL_UNAVAILABLE"
	// CodeContextLimit means the input exceeded the model's context window.
	CodeContextLimit ErrorCode = "CONTEXT_LIMIT"
	// CodeQuotaExceeded means the account has no remaining quota or credit.
	CodeQuotaExceeded ErrorCode = "QUOTA_EXCEEDED"
	// CodeCancelled means the caller cancelled the request.
	CodeCancelled ErrorCode = "CANCELLED"
	// CodeUnknown is the fallback when nothing else is provable.
	CodeUnknown ErrorCode = "UNKNOWN"
)

// Error is a classified provider failure. Message is safe to display: it names
// the operation and the status, never the request text or a credential.
type Error struct {
	Code       ErrorCode
	Message    string
	HTTPStatus int
	RetryAfter time.Duration
	// Cause is kept for logs. It is never returned over the API.
	Cause error
}

// Error implements error.
func (e *Error) Error() string {
	if e.Message != "" {
		return string(e.Code) + ": " + e.Message
	}
	return string(e.Code)
}

// Unwrap exposes the underlying error to errors.Is and errors.As.
func (e *Error) Unwrap() error { return e.Cause }

// Retryable reports whether retrying the same request may succeed. Only rate
// limits, timeouts, network failures and provider outages are retryable;
// credentials, models, dimensions and request shape never are.
func (e *Error) Retryable() bool {
	switch e.Code {
	case CodeRateLimited, CodeTimeout, CodeNetworkError, CodeProviderUnavailable:
		return true
	default:
		return false
	}
}

// SafeMessage returns a message that is safe to persist and show.
func (e *Error) SafeMessage() string {
	if e.HTTPStatus > 0 {
		return fmt.Sprintf("%s (HTTP %d)", e.Message, e.HTTPStatus)
	}
	return e.Message
}

// AsError extracts a classified error, or returns nil.
func AsError(err error) *Error {
	var classified *Error
	if stderrors.As(err, &classified) {
		return classified
	}
	return nil
}

// CodeOf returns the classification of err, defaulting to UNKNOWN.
func CodeOf(err error) ErrorCode {
	if classified := AsError(err); classified != nil {
		return classified.Code
	}
	return CodeUnknown
}

// Retryable reports whether err may be retried.
func Retryable(err error) bool {
	if classified := AsError(err); classified != nil {
		return classified.Retryable()
	}
	return false
}

func newError(code ErrorCode, message string, cause error) *Error {
	return &Error{Code: code, Message: message, Cause: cause}
}
