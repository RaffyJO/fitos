// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Version is stamped at build time.
var Version = "dev"

// Handlers holds the dependencies every handler needs. This is the whole of the
// dependency injection: explicit fields, wired once in NewRouter.
type Handlers struct {
	cfg    *config.Config
	log    *slog.Logger
	st     *store.Store
	auth   *service.Auth
	garmin *service.GarminService
	ai     *service.AIService
}

// NewHandlers builds the handler set.
func NewHandlers(cfg *config.Config, log *slog.Logger, st *store.Store, auth *service.Auth, garminService *service.GarminService, aiService *service.AIService) *Handlers {
	return &Handlers{cfg: cfg, log: log, st: st, auth: auth, garmin: garminService, ai: aiService}
}

// ---------------------------------------------------------------- cookies

func (h *Handlers) setSessionCookies(c *gin.Context, res service.Result) {
	maxAge := int(time.Until(res.ExpiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(h.cfg.CookieName, res.Token, maxAge, "/", "", h.cfg.SecureCookies, true)

	// The CSRF cookie is intentionally readable by JavaScript: the SPA has to
	// echo it in the X-CSRF-Token header.
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(h.cfg.CSRFCookieName, res.CSRF, maxAge, "/", "", h.cfg.SecureCookies, false)
}

func (h *Handlers) clearSessionCookies(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(h.cfg.CookieName, "", -1, "/", "", h.cfg.SecureCookies, true)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(h.cfg.CSRFCookieName, "", -1, "/", "", h.cfg.SecureCookies, false)
}

func (h *Handlers) requestMeta(c *gin.Context) service.RequestMeta {
	return service.RequestMeta{
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
	}
}

// ---------------------------------------------------------------- system

func (h *Handlers) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok", "version": Version})
}

func (h *Handlers) ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	if err := h.st.Ping(ctx); err != nil {
		h.log.Error("readiness check failed", "request_id", RequestID(c), "error", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "database": "unreachable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready", "database": "ok", "version": Version})
}

// publicConfig is everything the SPA needs before anyone signs in.
func (h *Handlers) publicConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"registration_mode": h.cfg.RegistrationMode,
		"garmin_enabled":    h.cfg.GarminEnabled,
		"ai_enabled":        h.cfg.AIEnabled,
		"version":           Version,
	})
}

// ---------------------------------------------------------------- current user

func (h *Handlers) currentUser(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}
	h.writeMe(c, u)
}

func (h *Handlers) writeMe(c *gin.Context, u store.User) {
	settings, err := h.st.Settings(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, meResponse{
		User:     toUserDTO(u),
		Settings: toSettingsDTO(settings),
	})
}
