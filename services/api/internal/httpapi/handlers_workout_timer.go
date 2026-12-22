// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Workout timer and summary handlers. The server owns the clock; these only
// validate the transition and hand back the projected state.

func (h *Handlers) activeWorkout(c *gin.Context) {
	u := mustUser(c)

	workout, err := h.st.ActiveWorkout(c.Request.Context(), u.ID)
	if errors.Is(err, store.ErrNotFound) {
		// No live session is a normal answer, not an error.
		c.JSON(http.StatusOK, gin.H{"workout": nil})
		return
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"workout": workout})
}

func (h *Handlers) pauseWorkout(c *gin.Context) {
	h.transition(c, func(userID, id string) (store.Workout, error) {
		return h.st.PauseWorkout(c.Request.Context(), userID, id)
	})
}

func (h *Handlers) resumeWorkout(c *gin.Context) {
	h.transition(c, func(userID, id string) (store.Workout, error) {
		return h.st.ResumeWorkout(c.Request.Context(), userID, id)
	})
}

func (h *Handlers) finishWorkout(c *gin.Context) {
	h.transition(c, func(userID, id string) (store.Workout, error) {
		return h.st.FinishWorkout(c.Request.Context(), userID, id)
	})
}

func (h *Handlers) discardWorkout(c *gin.Context) {
	h.transition(c, func(userID, id string) (store.Workout, error) {
		return h.st.DiscardWorkout(c.Request.Context(), userID, id)
	})
}

// transition runs one lifecycle change and renders the result.
func (h *Handlers) transition(c *gin.Context, apply func(userID, id string) (store.Workout, error)) {
	u := mustUser(c)

	workout, err := apply(u.ID, c.Param("id"))
	if errors.Is(err, store.ErrWorkoutTransition) {
		// A stale button, a double click or another tab: 409, not 500.
		c.JSON(http.StatusConflict, gin.H{
			"type":   "about:blank",
			"title":  "Conflict",
			"status": http.StatusConflict,
			"detail": "that workout is not in a state where this change is allowed",
			"code":   "invalid_transition",
		})
		return
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, workout)
}

// workoutSummary returns the authoritative numbers for the summary page and the
// share cards: duration, sets, reps, volume, muscle split and records.
func (h *Handlers) workoutSummary(c *gin.Context) {
	u := mustUser(c)

	stats, err := h.st.WorkoutStatsFor(c.Request.Context(), u.ID, c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}

	// Records are already computed per exercise; keep the ones set on this
	// session's date. Same-day sessions share a date, which is documented.
	records, err := h.st.Records(c.Request.Context(), u.ID, 100)
	if err != nil {
		h.fail(c, err)
		return
	}
	achieved := make([]store.ExerciseRecord, 0, 4)
	for _, record := range records {
		if record.AchievedOn == stats.LocalDate {
			achieved = append(achieved, record)
		}
	}

	c.JSON(http.StatusOK, gin.H{"summary": stats, "records": achieved})
}

// monthlyWorkoutStats aggregates one month for the calendar and recap cards.
func (h *Handlers) monthlyWorkoutStats(c *gin.Context) {
	u := mustUser(c)

	month := c.Query("month")
	if month == "" {
		month = h.today(c, u.ID)[:7]
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		abortProblem(c, http.StatusBadRequest, "invalid_parameter", "month must be YYYY-MM")
		return
	}

	stats, err := h.st.MonthlyStats(c.Request.Context(), u.ID, month)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, stats)
}
