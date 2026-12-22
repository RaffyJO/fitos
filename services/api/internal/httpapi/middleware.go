// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/token"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// WithRequestID assigns an id to every request, honouring an upstream one when
// it looks sane.
func WithRequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := strings.TrimSpace(c.GetHeader("X-Request-Id"))
		if id == "" || len(id) > 64 {
			generated, err := token.RandomHex(12)
			if err != nil {
				generated = "unknown"
			}
			id = generated
		}
		c.Set(keyRequestID, id)
		c.Header("X-Request-Id", id)
		c.Next()
	}
}

// AccessLog writes one structured line per request.
func AccessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		attrs := []any{
			slog.String("request_id", RequestID(c)),
			slog.String("method", c.Request.Method),
			slog.String("route", c.FullPath()),
			slog.Int("status", c.Writer.Status()),
			slog.Int("bytes", c.Writer.Size()),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		}
		if u, ok := CurrentUser(c); ok {
			attrs = append(attrs, slog.String("user_id", u.ID))
		}
		if len(c.Errors) > 0 {
			attrs = append(attrs, slog.String("errors", c.Errors.String()))
		}

		switch {
		case c.Writer.Status() >= 500:
			log.Error("request", attrs...)
		case c.Writer.Status() >= 400:
			log.Warn("request", attrs...)
		default:
			log.Info("request", attrs...)
		}
	}
}

// Recovery converts a panic into a problem document instead of a stack trace
// on the wire.
func Recovery(log *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		log.Error("panic recovered",
			slog.String("request_id", RequestID(c)),
			slog.Any("panic", recovered),
			slog.String("route", c.FullPath()),
		)
		abortProblem(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	})
}

// SecurityHeaders applies headers that are safe for a JSON API.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		c.Header("X-Frame-Options", "DENY")
		c.Next()
	}
}

func isUnsafeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// OriginCheck rejects state-changing requests that a browser marks as coming
// from another origin. Non-browser clients send neither Origin nor Referer and
// are allowed to proceed to the token checks.
func OriginCheck(publicURL string) gin.HandlerFunc {
	expected := originOf(publicURL)
	return func(c *gin.Context) {
		if !isUnsafeMethod(c.Request.Method) {
			c.Next()
			return
		}

		if origin := c.GetHeader("Origin"); origin != "" {
			if origin == "null" || !strings.EqualFold(origin, expected) {
				abortProblem(c, http.StatusForbidden, "origin_rejected", "request origin is not allowed")
				return
			}
			c.Next()
			return
		}

		if referer := c.GetHeader("Referer"); referer != "" {
			if !strings.HasPrefix(strings.ToLower(referer), strings.ToLower(expected)+"/") &&
				!strings.EqualFold(referer, expected) {
				abortProblem(c, http.StatusForbidden, "origin_rejected", "request referrer is not allowed")
				return
			}
		}
		c.Next()
	}
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Scheme + "://" + u.Host
}

// Authenticate resolves the session cookie into a user. It never rejects a
// request; RequireAuth does that where a route needs an account.
func Authenticate(st *store.Store, cookieName string) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := c.Cookie(cookieName)
		if err != nil || raw == "" {
			c.Next()
			return
		}

		session, err := st.SessionByTokenHash(c.Request.Context(), token.Hash(raw))
		if err != nil {
			// Unknown, revoked or expired: treat as anonymous and let
			// RequireAuth produce the 401.
			c.Next()
			return
		}

		c.Set(keySession, session)
		c.Set(keyUser, session.User)
		c.Set(keyAuthMethod, authMethodSession)

		// Refresh activity at most every five minutes to avoid a write per request.
		if time.Since(session.LastSeenAt) > 5*time.Minute {
			if err := st.TouchSession(c.Request.Context(), session.ID); err != nil {
				_ = c.Error(err)
			}
		}
		c.Next()
	}
}

// APIAuth accepts `Authorization: Bearer fitos_…` as an alternative to the
// session cookie, and takes precedence over it when both are present: a request
// is either a browser session or a token, never a blend (docs/agent-api.md).
func APIAuth(st *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		if header == "" {
			c.Next()
			return
		}

		scheme, value, found := strings.Cut(header, " ")
		if !found || !strings.EqualFold(scheme, "bearer") {
			abortUnauthorized(c, "invalid_authorization", "use Authorization: Bearer <token>")
			return
		}

		presented := strings.TrimSpace(value)
		if !strings.HasPrefix(presented, "fitos_") {
			abortUnauthorized(c, "invalid_token", "that API token is not valid")
			return
		}

		record, user, err := st.APITokenByHash(c.Request.Context(), token.Hash(presented))
		if err != nil {
			// Unknown, revoked, expired or a disabled account: one answer for all.
			abortUnauthorized(c, "invalid_token", "that API token is not valid")
			return
		}

		c.Set(keyUser, user)
		c.Set(keyAuthMethod, authMethodToken)
		c.Set(keyScopes, record.Scopes)

		// Refresh usage at most once a minute, so a busy agent does not turn its
		// reads into writes.
		if record.LastUsedAt == nil || time.Since(*record.LastUsedAt) > time.Minute {
			if err := st.TouchAPIToken(c.Request.Context(), record.ID); err != nil {
				_ = c.Error(err)
			}
		}
		c.Next()
	}
}

// RequireScope enforces the token's scopes. A browser session is not scoped: the
// athlete is the account owner.
func RequireScope() gin.HandlerFunc {
	return func(c *gin.Context) {
		if AuthMethod(c) != authMethodToken {
			c.Next()
			return
		}

		needed := service.ScopeRead
		if isUnsafeMethod(c.Request.Method) {
			needed = service.ScopeWrite
		}
		for _, scope := range Scopes(c) {
			if scope == needed {
				c.Next()
				return
			}
		}
		abortProblem(c, http.StatusForbidden, "insufficient_scope",
			"this API token is read-only; create a token with the write scope to change data")
	}
}

// RequireSessionOnly keeps credential management in the app. A token must never
// be able to mint or revoke tokens, or one leaked token becomes permanent access.
func RequireSessionOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if AuthMethod(c) == authMethodToken {
			abortProblem(c, http.StatusForbidden, "session_required",
				"API tokens cannot manage API tokens; use the app")
			return
		}
		c.Next()
	}
}

// RequireAuth rejects anonymous requests with 401.
func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := CurrentUser(c); !ok {
			abortUnauthorized(c, "authentication_required", "sign in to continue")
			return
		}
		c.Next()
	}
}

// RequireOwner restricts a route to the instance owner.
func RequireOwner() gin.HandlerFunc {
	return func(c *gin.Context) {
		u, ok := CurrentUser(c)
		if !ok {
			abortUnauthorized(c, "authentication_required", "sign in to continue")
			return
		}
		if !u.IsOwner() {
			// 404 rather than 403: the route's existence is not a secret, but
			// being explicit invites enumeration of admin surfaces.
			abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
			return
		}
		c.Next()
	}
}

// CSRF enforces the double-submit token on cookie-authenticated writes.
func CSRF(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isUnsafeMethod(c.Request.Method) {
			c.Next()
			return
		}
		// A bearer token is not a cookie and cannot be sent by a browser on its
		// own, so the double-submit check does not apply to it.
		if IsTokenAuth(c) {
			c.Next()
			return
		}
		raw, err := c.Cookie(cfg.CookieName)
		if err != nil || raw == "" {
			// Unauthenticated write (login, register): OriginCheck covers it.
			c.Next()
			return
		}
		presented := c.GetHeader("X-CSRF-Token")
		if !token.VerifyCSRF(cfg.SessionSecret, raw, presented) {
			abortProblem(c, http.StatusForbidden, "csrf_failed", "missing or invalid CSRF token")
			return
		}
		c.Next()
	}
}

// RateLimiter is a fixed-window limiter keyed by scope and client address. It
// is deliberately in-memory: one instance, no shared state, no extra service.
type RateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	limit   int
	window  time.Duration
	now     func() time.Time
}

type rateEntry struct {
	count int
	reset time.Time
}

// NewRateLimiter builds a limiter allowing limit requests per window.
func NewRateLimiter(limit int) *RateLimiter {
	return &RateLimiter{
		entries: make(map[string]*rateEntry),
		limit:   limit,
		window:  time.Minute,
		now:     time.Now,
	}
}

// Allow records an attempt and reports whether it is permitted.
func (r *RateLimiter) Allow(key string) (bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	if len(r.entries) > 4096 {
		for k, v := range r.entries {
			if now.After(v.reset) {
				delete(r.entries, k)
			}
		}
	}

	e, ok := r.entries[key]
	if !ok || now.After(e.reset) {
		r.entries[key] = &rateEntry{count: 1, reset: now.Add(r.window)}
		return true, 0
	}
	if e.count >= r.limit {
		return false, e.reset.Sub(now)
	}
	e.count++
	return true, 0
}

// RateLimit applies the limiter to a named scope.
func RateLimit(l *RateLimiter, scope string) gin.HandlerFunc {
	return func(c *gin.Context) {
		allowed, retryAfter := l.Allow(scope + ":" + c.ClientIP())
		if !allowed {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			c.Header("Retry-After", strconv.Itoa(secs))
			abortProblem(c, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again shortly")
			return
		}
		c.Next()
	}
}
