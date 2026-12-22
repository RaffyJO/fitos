// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// maxBodyBytes caps every request body. Nothing FitOS accepts is larger.
const maxBodyBytes = 1 << 20 // 1 MiB

// userDTO is the only shape in which an account is ever serialised.
// PasswordHash is absent by construction, not by omission at a call site.
type userDTO struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

func toUserDTO(u store.User) userDTO {
	return userDTO{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        u.Role,
		Status:      u.Status,
		CreatedAt:   u.CreatedAt.UTC(),
	}
}

type settingsDTO struct {
	UnitSystem         string  `json:"unit_system"`
	Timezone           string  `json:"timezone"`
	WeekStartsOn       int16   `json:"week_starts_on"`
	Locale             string  `json:"locale"`
	DefaultRestSeconds int32   `json:"default_rest_seconds"`
	EffortScale        string  `json:"effort_scale"`
	SexForLoadModel    *string `json:"sex_for_load_model"`
	Version            int32   `json:"version"`
}

func toSettingsDTO(s store.Settings) settingsDTO {
	return settingsDTO{
		UnitSystem:         s.UnitSystem,
		Timezone:           s.Timezone,
		WeekStartsOn:       s.WeekStartsOn,
		Locale:             s.Locale,
		DefaultRestSeconds: s.DefaultRestSeconds,
		EffortScale:        s.EffortScale,
		SexForLoadModel:    s.SexForLoadModel,
		Version:            s.Version,
	}
}

type meResponse struct {
	User     userDTO     `json:"user"`
	Settings settingsDTO `json:"settings"`
}

type inviteDTO struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
}

func toInviteDTO(i store.Invite) inviteDTO {
	return inviteDTO{ID: i.ID, Label: i.Label, CreatedAt: i.CreatedAt.UTC(), ExpiresAt: i.ExpiresAt.UTC(), UsedAt: i.UsedAt}
}

// bindJSON decodes a request body strictly: unknown fields are rejected and the
// body is size-limited, so a typo does not silently become a default.
func bindJSON(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			abortProblem(c, http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large")
		case errors.Is(err, io.EOF):
			abortProblem(c, http.StatusBadRequest, "empty_body", "a JSON body is required")
		default:
			abortProblem(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON for this endpoint")
		}
		return false
	}
	if dec.More() {
		abortProblem(c, http.StatusBadRequest, "invalid_json", "request body must contain exactly one JSON object")
		return false
	}
	return true
}

// fail maps a service or store error onto an RFC 9457 response.
func (h *Handlers) fail(c *gin.Context, err error) {
	var validation *service.ValidationError
	if errors.As(err, &validation) {
		issues := make([]FieldIssue, 0, len(validation.Fields))
		for field, msg := range validation.Fields {
			issues = append(issues, FieldIssue{Field: field, Message: msg})
		}
		abortProblemWith(c, http.StatusUnprocessableEntity, "validation_failed", "some fields need attention", issues)
		return
	}

	switch {
	case errors.Is(err, service.ErrInvalidCredentials):
		abortUnauthorized(c, "invalid_credentials", "email or password is incorrect")
	case errors.Is(err, service.ErrRegistrationClosed):
		abortProblem(c, http.StatusForbidden, "registration_closed", "this instance is not accepting new accounts")
	case errors.Is(err, service.ErrInviteRequired):
		abortProblem(c, http.StatusForbidden, "invite_required", "an invite code is required to register")
	case errors.Is(err, service.ErrInviteInvalid):
		abortProblem(c, http.StatusForbidden, "invite_invalid", "that invite code is not valid")
	case errors.Is(err, service.ErrEmailTaken):
		abortProblem(c, http.StatusConflict, "email_taken", "an account with that email already exists")
	case errors.Is(err, store.ErrNotFound):
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
	case errors.Is(err, store.ErrInvalidExercise):
		abortProblem(c, http.StatusUnprocessableEntity, "invalid_exercise",
			"one or more exercises do not exist or are not yours")
	case errors.Is(err, service.ErrGarminDisabled):
		abortProblem(c, http.StatusForbidden, "garmin_disabled",
			"the Garmin integration is not enabled on this instance")
	case errors.Is(err, service.ErrGarminMultiUser):
		abortProblem(c, http.StatusForbidden, "garmin_not_allowed",
			"only the instance owner may connect a Garmin account on this instance")
	case errors.Is(err, service.ErrGarminKeyRejected):
		abortProblem(c, http.StatusUnprocessableEntity, "garmin_key_rejected",
			"Garmin rejected that API key")
	case errors.Is(err, service.ErrGarminUnavailable):
		abortProblem(c, http.StatusServiceUnavailable, "garmin_unavailable",
			"Garmin could not be reached; try again shortly")
	case errors.Is(err, service.ErrAIDisabled):
		abortProblem(c, http.StatusForbidden, "ai_disabled",
			"the AI features are not enabled on this instance")
	case errors.Is(err, service.ErrAINotConfigured):
		abortProblem(c, http.StatusConflict, "ai_not_configured",
			"connect an AI provider in Settings first")
	case errors.Is(err, service.ErrAIKeyRejected):
		abortProblem(c, http.StatusUnprocessableEntity, "ai_key_rejected",
			"the AI provider rejected that API key")
	case errors.Is(err, service.ErrAIUnsupported):
		abortProblem(c, http.StatusConflict, "ai_model_unsupported",
			"the configured model cannot call tools, which the coach requires; choose another model")
	case errors.Is(err, service.ErrAIBudgetExceeded):
		abortProblem(c, http.StatusTooManyRequests, "ai_budget_exhausted",
			"today's AI token budget is spent; it resets at midnight UTC")
	case errors.Is(err, service.ErrAIRateLimited):
		abortProblem(c, http.StatusServiceUnavailable, "ai_rate_limited",
			"the AI provider is rate limiting; try again shortly")
	case errors.Is(err, service.ErrAITimeout):
		abortProblem(c, http.StatusGatewayTimeout, "ai_timeout",
			"the AI provider did not answer in time; the conversation was kept")
	case errors.Is(err, service.ErrAIUnavailable):
		abortProblem(c, http.StatusServiceUnavailable, "ai_unavailable",
			"the AI provider is unavailable; the conversation was kept")
	case errors.Is(err, service.ErrProposalDecided):
		abortProblem(c, http.StatusConflict, "proposal_decided",
			"that plan proposal was already approved or discarded")
	case errors.Is(err, store.ErrWorkoutTransition):
		abortProblem(c, http.StatusConflict, "invalid_transition",
			"that workout is not in a state where this change is allowed")
	case errors.Is(err, store.ErrActiveWorkoutExists):
		abortProblem(c, http.StatusConflict, "workout_in_progress",
			"a workout is already in progress; resume or discard it first")
	case errors.Is(err, store.ErrVersionConflict):
		abortProblem(c, http.StatusConflict, "version_conflict", "this record changed since you loaded it; reload and try again")
	default:
		h.log.Error("unhandled handler error",
			"request_id", RequestID(c),
			"error", err,
		)
		abortProblem(c, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}
}
