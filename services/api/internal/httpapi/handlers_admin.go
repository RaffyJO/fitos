// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/crypto/token"
	"github.com/fitos-app/fitos/services/api/internal/platform/ids"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

type createInviteRequest struct {
	Label          string `json:"label"`
	ExpiresInDays  int    `json:"expires_in_days"`
}

func (h *Handlers) listInvites(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}
	invites, err := h.st.ListInvites(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	out := make([]inviteDTO, 0, len(invites))
	for _, i := range invites {
		out = append(out, toInviteDTO(i))
	}
	c.JSON(http.StatusOK, gin.H{"invites": out})
}

func (h *Handlers) createInvite(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}

	var req createInviteRequest
	if c.Request.ContentLength != 0 {
		if !bindJSON(c, &req) {
			return
		}
	}

	if req.ExpiresInDays == 0 {
		req.ExpiresInDays = 7
	}
	if req.ExpiresInDays < 1 || req.ExpiresInDays > 90 {
		h.fail(c, &service.ValidationError{Fields: map[string]string{
			"expires_in_days": "must be between 1 and 90",
		}})
		return
	}
	if len(req.Label) > 80 {
		h.fail(c, &service.ValidationError{Fields: map[string]string{
			"label": "must be at most 80 characters",
		}})
		return
	}

	// 128 bits of entropy; shown once, stored as SHA-256.
	code, err := token.RandomHex(16)
	if err != nil {
		h.fail(c, err)
		return
	}

	invite, err := h.st.CreateInvite(c.Request.Context(), store.CreateInviteParams{
		ID:        ids.New(),
		CodeHash:  token.Hash(code),
		Label:     req.Label,
		CreatedBy: u.ID,
		ExpiresAt: time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour),
	})
	if err != nil {
		h.fail(c, err)
		return
	}

	if err := h.st.Audit(c.Request.Context(), store.AuditEvent{
		UserID:   &u.ID,
		Action:   "admin.invite_created",
		Entity:   "invite",
		EntityID: invite.ID,
		IPHash:   token.MaskIP(h.cfg.SessionSecret, c.ClientIP()),
	}); err != nil {
		h.log.Error("audit write failed", "action", "admin.invite_created", "error", err)
	}

	c.JSON(http.StatusCreated, gin.H{"invite": toInviteDTO(invite), "code": code})
}

func (h *Handlers) deleteInvite(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}

	if err := h.st.DeleteInvite(c.Request.Context(), u.ID, id); err != nil {
		h.fail(c, err)
		return
	}

	if err := h.st.Audit(c.Request.Context(), store.AuditEvent{
		UserID:   &u.ID,
		Action:   "admin.invite_deleted",
		Entity:   "invite",
		EntityID: id,
		IPHash:   token.MaskIP(h.cfg.SessionSecret, c.ClientIP()),
	}); err != nil {
		h.log.Error("audit write failed", "action", "admin.invite_deleted", "error", err)
	}

	c.Status(http.StatusNoContent)
}
