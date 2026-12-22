// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

type patchSettingsRequest struct {
	UnitSystem         *string `json:"unit_system"`
	Timezone           *string `json:"timezone"`
	WeekStartsOn       *int16  `json:"week_starts_on"`
	Locale             *string `json:"locale"`
	DefaultRestSeconds *int32  `json:"default_rest_seconds"`
	EffortScale        *string `json:"effort_scale"`
	SexForLoadModel    *string `json:"sex_for_load_model"`
	// Version is the version the client last read; it makes the write
	// conditional (docs/architecture.md ADR-003).
	Version int32 `json:"version"`
}

func (h *Handlers) getSettings(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}
	settings, err := h.st.Settings(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toSettingsDTO(settings))
}

func (h *Handlers) patchSettings(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}

	var req patchSettingsRequest
	if !bindJSON(c, &req) {
		return
	}

	current, err := h.st.Settings(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}

	merged := current
	issues := map[string]string{}

	if req.UnitSystem != nil {
		switch *req.UnitSystem {
		case "metric", "imperial":
			merged.UnitSystem = *req.UnitSystem
		default:
			issues["unit_system"] = "must be metric or imperial"
		}
	}
	if req.Timezone != nil {
		if _, err := time.LoadLocation(*req.Timezone); err != nil {
			issues["timezone"] = "must be a valid IANA time zone"
		} else {
			merged.Timezone = *req.Timezone
		}
	}
	if req.WeekStartsOn != nil {
		if *req.WeekStartsOn < 0 || *req.WeekStartsOn > 6 {
			issues["week_starts_on"] = "must be between 0 (Sunday) and 6 (Saturday)"
		} else {
			merged.WeekStartsOn = *req.WeekStartsOn
		}
	}
	if req.Locale != nil {
		if n := len(*req.Locale); n < 2 || n > 10 {
			issues["locale"] = "must be a short language tag such as en or pt-BR"
		} else {
			merged.Locale = *req.Locale
		}
	}
	if req.DefaultRestSeconds != nil {
		if *req.DefaultRestSeconds < 0 || *req.DefaultRestSeconds > 1800 {
			issues["default_rest_seconds"] = "must be between 0 and 1800"
		} else {
			merged.DefaultRestSeconds = *req.DefaultRestSeconds
		}
	}
	if req.EffortScale != nil {
		switch *req.EffortScale {
		case "none", "rir", "rpe":
			merged.EffortScale = *req.EffortScale
		default:
			issues["effort_scale"] = "must be none, rir or rpe"
		}
	}
	if req.SexForLoadModel != nil {
		switch *req.SexForLoadModel {
		case "":
			merged.SexForLoadModel = nil
		case "male", "female", "neutral":
			v := *req.SexForLoadModel
			merged.SexForLoadModel = &v
		default:
			issues["sex_for_load_model"] = "must be male, female, neutral or empty"
		}
	}

	if len(issues) > 0 {
		h.fail(c, &service.ValidationError{Fields: issues})
		return
	}

	updated, err := h.st.UpdateSettings(c.Request.Context(), store.UpdateSettingsParams{
		UserID:             u.ID,
		UnitSystem:         merged.UnitSystem,
		Timezone:           merged.Timezone,
		WeekStartsOn:       merged.WeekStartsOn,
		Locale:             merged.Locale,
		DefaultRestSeconds: merged.DefaultRestSeconds,
		EffortScale:        merged.EffortScale,
		SexForLoadModel:    merged.SexForLoadModel,
		ExpectedVersion:    req.Version,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toSettingsDTO(updated))
}
