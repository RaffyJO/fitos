// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func (h *Handlers) listExercises(c *gin.Context) {
	u, ok := CurrentUser(c)
	if !ok {
		abortUnauthorized(c, "authentication_required", "sign in to continue")
		return
	}

	search := strings.TrimSpace(c.Query("q"))
	if len(search) > 80 {
		search = search[:80]
	}

	limit := 100
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "limit must be a positive integer")
			return
		}
		if n > 200 {
			n = 200
		}
		limit = n
	}

	exercises, err := h.st.ListExercises(c.Request.Context(), u.ID, search, limit)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"exercises": exercises,
		"count":     len(exercises),
	})
}
