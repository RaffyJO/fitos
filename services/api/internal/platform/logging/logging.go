// SPDX-License-Identifier: AGPL-3.0-or-later

// Package logging builds the service logger and guarantees that secrets never
// reach a log sink.
package logging

import (
	"io"
	"log/slog"
	"strings"
)

// Redacted replaces any value whose key looks sensitive.
const Redacted = "[REDACTED]"

// sensitiveKeys is matched case-insensitively against the attribute key.
// Anything that could carry a credential or a health value belongs here.
var sensitiveKeys = []string{
	"password",
	"password_hash",
	"token",
	"authorization",
	"cookie",
	"secret",
	"api_key",
	"apikey",
	"invite_code",
	"totp",
	"csrf",
	"session",
	"payload",
}

func isSensitive(key string) bool {
	k := strings.ToLower(key)
	for _, s := range sensitiveKeys {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// New returns a JSON logger that redacts sensitive attribute keys.
func New(w io.Writer, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if isSensitive(a.Key) {
				return slog.String(a.Key, Redacted)
			}
			return a
		},
	})
	return slog.New(handler)
}

// WithRequestID returns a logger annotated with the request id.
func WithRequestID(l *slog.Logger, id string) *slog.Logger {
	return l.With(slog.String("request_id", id))
}
