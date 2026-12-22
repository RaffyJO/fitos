// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Keys stored on the Gin context. They are constants so middleware and
// handlers cannot drift apart.
const (
	keyRequestID = "request_id"
	keySession   = "session"
	keyUser      = "user"
	// keyAuthMethod records how the request authenticated: a browser session or
	// an API token. token management is session-only, and scopes only apply to
	// tokens.
	keyAuthMethod = "auth_method"
	keyScopes     = "auth_scopes"
)

const (
	authMethodSession = "session"
	authMethodToken   = "token"
)

// AuthMethod returns how the request authenticated ("" when anonymous).
func AuthMethod(c *gin.Context) string {
	return c.GetString(keyAuthMethod)
}

// IsTokenAuth reports whether the request used a personal access token.
func IsTokenAuth(c *gin.Context) bool { return AuthMethod(c) == authMethodToken }

// Scopes returns the token scopes, empty for a browser session.
func Scopes(c *gin.Context) []string {
	v, ok := c.Get(keyScopes)
	if !ok {
		return nil
	}
	scopes, ok := v.([]string)
	if !ok {
		return nil
	}
	return scopes
}

// RequestID returns the request id assigned by middleware.
func RequestID(c *gin.Context) string {
	return c.GetString(keyRequestID)
}

// CurrentSession returns the authenticated session, if any.
func CurrentSession(c *gin.Context) (store.Session, bool) {
	v, ok := c.Get(keySession)
	if !ok {
		return store.Session{}, false
	}
	s, ok := v.(store.Session)
	return s, ok
}

// CurrentUser returns the authenticated account, if any.
func CurrentUser(c *gin.Context) (store.User, bool) {
	v, ok := c.Get(keyUser)
	if !ok {
		return store.User{}, false
	}
	u, ok := v.(store.User)
	return u, ok
}
