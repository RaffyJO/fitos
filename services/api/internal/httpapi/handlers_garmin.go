// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

type garminKeyRequest struct {
	APIKey string `json:"api_key"`
}

type garminBackfillRequest struct {
	Days int `json:"days"`
}

// garminOverview is everything the settings page needs in one call. It never
// contains a key, a token, or a ciphertext.
func (h *Handlers) garminOverview(c *gin.Context) {
	u := mustUser(c)

	overview := gin.H{
		"enabled":   h.garmin.Enabled(),
		"allowed":   h.garmin.Allow(u) == nil,
		"connection": nil,
		"runs":       []store.SyncRun{},
	}
	if err := h.garmin.Allow(u); err != nil {
		overview["reason"] = err.Error()
	}

	conn, err := h.garmin.Connection(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	if conn != nil {
		overview["connection"] = conn

		runs, err := h.garmin.Runs(c.Request.Context(), u.ID, 10)
		if err != nil {
			h.fail(c, err)
			return
		}
		overview["runs"] = runs
	}

	c.JSON(http.StatusOK, overview)
}

func (h *Handlers) garminConnect(c *gin.Context) {
	u := mustUser(c)

	var req garminKeyRequest
	if !bindJSON(c, &req) {
		return
	}

	conn, err := h.garmin.Connect(c.Request.Context(), u, req.APIKey)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, conn)
}

func (h *Handlers) garminDisconnect(c *gin.Context) {
	u := mustUser(c)
	if err := h.garmin.Disconnect(c.Request.Context(), u.ID); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) garminSync(c *gin.Context) {
	u := mustUser(c)

	jobID, err := h.garmin.EnqueueSync(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"job_id": jobID, "status": "queued"})
}

func (h *Handlers) garminBackfill(c *gin.Context) {
	u := mustUser(c)

	var req garminBackfillRequest
	if c.Request.ContentLength != 0 {
		if !bindJSON(c, &req) {
			return
		}
	}
	if req.Days == 0 {
		req.Days = 90
	}

	jobID, err := h.garmin.EnqueueBackfill(c.Request.Context(), u.ID, req.Days)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"job_id": jobID, "status": "queued", "days": req.Days})
}

func (h *Handlers) garminRuns(c *gin.Context) {
	u := mustUser(c)
	runs, err := h.garmin.Runs(c.Request.Context(), u.ID, 25)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"runs": runs})
}

// ensure the service type is referenced so the file compiles when handlers move.
var _ = service.ErrGarminDisabled
