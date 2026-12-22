// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

import (
	"errors"
	"fmt"
	"time"
)

// Kind classifies a failure so the caller can decide whether a retry, a
// re-authentication, or a human is required (docs/garmin-integration.md §6).
type Kind string

const (
	// KindAuth means the key or token is rejected: the athlete must act.
	KindAuth Kind = "auth"
	// KindRateLimited means Garmin asked us to slow down.
	KindRateLimited Kind = "rate_limited"
	// KindTemporary means a transport or server failure worth retrying.
	KindTemporary Kind = "temporary"
	// KindPermanent means this request will never succeed as-is.
	KindPermanent Kind = "permanent"
	// KindNotConfigured means the connection is missing or disabled.
	KindNotConfigured Kind = "not_configured"
	// KindUnsupported means the response did not match any documented shape.
	KindUnsupported Kind = "unsupported"
)

// Error is the only error type this package returns.
type Error struct {
	Kind       Kind
	Status     int
	RetryAfter time.Duration
	Op         string
	Message    string
	Err        error
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("garmin: %s: %s", e.Op, e.Message)
	if e.Status != 0 {
		msg += fmt.Sprintf(" (status %d)", e.Status)
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// IsKind reports whether err is a *Error of the given kind.
func IsKind(err error, kind Kind) bool {
	var target *Error
	if errors.As(err, &target) {
		return target.Kind == kind
	}
	return false
}

// IsAuth reports whether the failure requires a new API key.
func IsAuth(err error) bool { return IsKind(err, KindAuth) }

// IsRetryable reports whether another attempt could succeed.
func IsRetryable(err error) bool {
	return IsKind(err, KindTemporary) || IsKind(err, KindRateLimited)
}

func authErr(op, msg string, status int) *Error {
	return &Error{Kind: KindAuth, Op: op, Message: msg, Status: status}
}

func permanentErr(op, msg string, status int) *Error {
	return &Error{Kind: KindPermanent, Op: op, Message: msg, Status: status}
}

func temporaryErr(op, msg string, status int, err error) *Error {
	return &Error{Kind: KindTemporary, Op: op, Message: msg, Status: status, Err: err}
}

func rateLimitErr(op string, retryAfter time.Duration) *Error {
	return &Error{Kind: KindRateLimited, Op: op, Message: "rate limited by Garmin", Status: 429, RetryAfter: retryAfter}
}
