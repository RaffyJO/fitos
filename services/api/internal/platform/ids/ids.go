// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ids produces identifiers. UUIDv4 is used for row identifiers; opaque
// tokens come from crypto/token instead.
package ids

import "github.com/google/uuid"

// New returns a random UUIDv4 as a string.
func New() string { return uuid.NewString() }

// Valid reports whether s parses as a UUID.
func Valid(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}
