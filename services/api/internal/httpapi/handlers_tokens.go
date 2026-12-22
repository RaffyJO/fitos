// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/service"
)

// Personal access tokens for external agents. These handlers are session-only by
// design: a token must not be able to mint another token.

func (h *Handlers) listAPITokens(c *gin.Context) {
	u := mustUser(c)

	tokens, err := h.auth.ListAPITokens(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"tokens": tokens, "count": len(tokens)})
}

func (h *Handlers) createAPIToken(c *gin.Context) {
	u := mustUser(c)

	var in service.APITokenInput
	if !bindJSON(c, &in) {
		return
	}

	created, err := h.auth.CreateAPIToken(c.Request.Context(), u.ID, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	// The only response that ever contains the clear token.
	c.JSON(http.StatusCreated, created)
}

func (h *Handlers) revokeAPIToken(c *gin.Context) {
	u := mustUser(c)

	if err := h.auth.RevokeAPIToken(c.Request.Context(), u.ID, c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
