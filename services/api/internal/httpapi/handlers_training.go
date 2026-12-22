// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/domain/training"
	"github.com/fitos-app/fitos/services/api/internal/platform/ids"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

const dateLayout = "2006-01-02"

// today returns the caller's local date, resolved from their stored time zone
// rather than the server's (PRD Q6).
func (h *Handlers) today(c *gin.Context, userID string) string {
	settings, err := h.st.Settings(c.Request.Context(), userID)
	if err == nil {
		if loc, locErr := time.LoadLocation(settings.Timezone); locErr == nil {
			return time.Now().In(loc).Format(dateLayout)
		}
	}
	return time.Now().UTC().Format(dateLayout)
}

func validDate(s string) bool {
	_, err := time.Parse(dateLayout, s)
	return err == nil
}

// ---------------------------------------------------------------- routines

func (h *Handlers) listRoutines(c *gin.Context) {
	u := mustUser(c)
	routines, err := h.st.ListRoutines(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"routines": routines})
}

func (h *Handlers) getRoutine(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	routine, err := h.st.GetRoutine(c.Request.Context(), u.ID, id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, routine)
}

func (h *Handlers) createRoutine(c *gin.Context) {
	u := mustUser(c)
	var in store.RoutineInput
	if !bindJSON(c, &in) {
		return
	}
	normalizeRoutine(&in)
	if issues := validateRoutine(in); len(issues) > 0 {
		h.fail(c, &service.ValidationError{Fields: issues})
		return
	}

	routine, err := h.st.CreateRoutine(c.Request.Context(), u.ID, ids.New(), in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, routine)
}

func (h *Handlers) updateRoutine(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}

	var in store.RoutineInput
	if !bindJSON(c, &in) {
		return
	}
	normalizeRoutine(&in)
	if issues := validateRoutine(in); len(issues) > 0 {
		h.fail(c, &service.ValidationError{Fields: issues})
		return
	}

	routine, err := h.st.UpdateRoutine(c.Request.Context(), u.ID, id, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, routine)
}

func (h *Handlers) deleteRoutine(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	if err := h.st.ArchiveRoutine(c.Request.Context(), u.ID, id); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// normalizeRoutine makes array order authoritative: positions are derived from
// index, so a client cannot produce duplicate or sparse positions.
func normalizeRoutine(in *store.RoutineInput) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Goal != nil {
		trimmed := strings.TrimSpace(*in.Goal)
		if trimmed == "" {
			in.Goal = nil
		} else {
			in.Goal = &trimmed
		}
	}
	for di := range in.Days {
		in.Days[di].Position = di
		in.Days[di].Name = strings.TrimSpace(in.Days[di].Name)
		for ei := range in.Days[di].Exercises {
			in.Days[di].Exercises[ei].Position = ei
		}
	}
}

func validateRoutine(in store.RoutineInput) map[string]string {
	issues := map[string]string{}

	if n := len(in.Name); n < 1 || n > 120 {
		issues["name"] = "must be between 1 and 120 characters"
	}
	if len(in.Days) == 0 {
		issues["days"] = "a routine needs at least one day"
	}
	if len(in.Days) > 20 {
		issues["days"] = "a routine can hold at most 20 days"
	}

	for di, day := range in.Days {
		prefix := "days[" + strconv.Itoa(di) + "]."
		if n := len(day.Name); n < 1 || n > 60 {
			issues[prefix+"name"] = "must be between 1 and 60 characters"
		}
		if len(day.Exercises) > 40 {
			issues[prefix+"exercises"] = "a day can hold at most 40 exercises"
		}
		for ei, ex := range day.Exercises {
			ep := prefix + "exercises[" + strconv.Itoa(ei) + "]."
			if !ids.Valid(ex.ExerciseID) {
				issues[ep+"exercise_id"] = "must be a valid exercise id"
			}
			if ex.TargetSets != nil && (*ex.TargetSets < 1 || *ex.TargetSets > 20) {
				issues[ep+"target_sets"] = "must be between 1 and 20"
			}
			if ex.TargetRepsMin != nil && (*ex.TargetRepsMin < 1 || *ex.TargetRepsMin > 200) {
				issues[ep+"target_reps_min"] = "must be between 1 and 200"
			}
			if ex.TargetRepsMax != nil && (*ex.TargetRepsMax < 1 || *ex.TargetRepsMax > 200) {
				issues[ep+"target_reps_max"] = "must be between 1 and 200"
			}
			if ex.TargetRepsMin != nil && ex.TargetRepsMax != nil && *ex.TargetRepsMax < *ex.TargetRepsMin {
				issues[ep+"target_reps_max"] = "must be greater than or equal to the minimum"
			}
			if ex.TargetWeightKg != nil && (*ex.TargetWeightKg < 0 || *ex.TargetWeightKg > 1000) {
				issues[ep+"target_weight_kg"] = "must be between 0 and 1000"
			}
			if ex.TargetRPE != nil && (*ex.TargetRPE < 1 || *ex.TargetRPE > 10) {
				issues[ep+"target_rpe"] = "must be between 1 and 10"
			}
			if ex.RestSeconds != nil && (*ex.RestSeconds < 0 || *ex.RestSeconds > 1800) {
				issues[ep+"rest_seconds"] = "must be between 0 and 1800"
			}
		}
	}
	return issues
}

// ---------------------------------------------------------------- schedule

func (h *Handlers) getSchedule(c *gin.Context) {
	u := mustUser(c)
	schedule, err := h.st.GetSchedule(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, schedule)
}

func (h *Handlers) putSchedule(c *gin.Context) {
	u := mustUser(c)
	var in store.Schedule
	if !bindJSON(c, &in) {
		return
	}
	if in.Mode != "weekly" && in.Mode != "rotation" {
		h.fail(c, &service.ValidationError{Fields: map[string]string{"mode": "must be weekly or rotation"}})
		return
	}
	for i := range in.Week {
		if in.Week[i].Weekday < 0 || in.Week[i].Weekday > 6 {
			h.fail(c, &service.ValidationError{Fields: map[string]string{"week": "weekday must be 0-6"}})
			return
		}
		if !ids.Valid(in.Week[i].RoutineID) {
			h.fail(c, &service.ValidationError{Fields: map[string]string{"week": "routine_id must be a valid id"}})
			return
		}
	}
	for i := range in.Rotation {
		if !ids.Valid(in.Rotation[i].RoutineID) {
			h.fail(c, &service.ValidationError{Fields: map[string]string{"rotation": "routine_id must be a valid id"}})
			return
		}
	}

	if err := h.st.SaveSchedule(c.Request.Context(), u.ID, in); err != nil {
		h.fail(c, err)
		return
	}
	out, err := h.st.GetSchedule(c.Request.Context(), u.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) getCalendar(c *gin.Context) {
	u := mustUser(c)
	today := h.today(c, u.ID)

	from := c.Query("from")
	to := c.Query("to")
	if from == "" {
		from = shiftDate(today, -14)
	}
	if to == "" {
		to = shiftDate(today, 28)
	}
	if !validDate(from) || !validDate(to) || from > to {
		abortProblem(c, http.StatusBadRequest, "invalid_parameter", "from and to must be ISO dates with from <= to")
		return
	}

	days, err := h.st.Calendar(c.Request.Context(), u.ID, from, to, today)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"today": today, "from": from, "to": to, "days": days})
}

type overrideRequest struct {
	Kind        string  `json:"kind"`
	RoutineID   *string `json:"routine_id"`
	DayPosition *int    `json:"day_position"`
	// Label is required for kind "run", e.g. "Easy run · 8 km".
	Label string `json:"label"`
}

func (h *Handlers) putCalendarDay(c *gin.Context) {
	u := mustUser(c)
	date := c.Param("date")
	if !validDate(date) {
		abortProblem(c, http.StatusBadRequest, "invalid_parameter", "date must be an ISO date")
		return
	}

	var req overrideRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.Kind != "workout" && req.Kind != "rest" && req.Kind != "run" {
		h.fail(c, &service.ValidationError{Fields: map[string]string{"kind": "must be workout, rest or run"}})
		return
	}
	if req.Kind == "workout" && (req.RoutineID == nil || !ids.Valid(*req.RoutineID)) {
		h.fail(c, &service.ValidationError{Fields: map[string]string{"routine_id": "required for a workout override"}})
		return
	}

	label := ""
	if req.Kind == "run" {
		label = strings.TrimSpace(req.Label)
		if label == "" {
			h.fail(c, &service.ValidationError{Fields: map[string]string{"label": "a run day needs a label, e.g. Easy run 8 km"}})
			return
		}
		if len([]rune(label)) > 80 {
			h.fail(c, &service.ValidationError{Fields: map[string]string{"label": "keep the label under 80 characters"}})
			return
		}
		// A run day has no routine behind it.
		req.RoutineID = nil
		req.DayPosition = nil
	}

	if err := h.st.SetOverride(c.Request.Context(), u.ID, date, req.Kind, req.RoutineID, req.DayPosition, label); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) deleteCalendarDay(c *gin.Context) {
	u := mustUser(c)
	date := c.Param("date")
	if !validDate(date) {
		abortProblem(c, http.StatusBadRequest, "invalid_parameter", "date must be an ISO date")
		return
	}
	if err := h.st.DeleteOverride(c.Request.Context(), u.ID, date); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------------------------------------------------------------- workouts

type startWorkoutRequest struct {
	Name               string   `json:"name"`
	LocalDate          string   `json:"local_date"`
	RoutineID          *string  `json:"routine_id"`
	RoutineDayPosition *int     `json:"routine_day_position"`
	BodyweightKg       *float64 `json:"bodyweight_kg"`
}

func (h *Handlers) startWorkout(c *gin.Context) {
	u := mustUser(c)
	var req startWorkoutRequest
	if c.Request.ContentLength != 0 {
		if !bindJSON(c, &req) {
			return
		}
	}

	if req.LocalDate == "" {
		req.LocalDate = h.today(c, u.ID)
	}
	if !validDate(req.LocalDate) {
		h.fail(c, &service.ValidationError{Fields: map[string]string{"local_date": "must be an ISO date"}})
		return
	}
	if req.RoutineID != nil && !ids.Valid(*req.RoutineID) {
		h.fail(c, &service.ValidationError{Fields: map[string]string{"routine_id": "must be a valid id"}})
		return
	}

	workout, err := h.st.StartWorkout(c.Request.Context(), u.ID, store.StartWorkoutParams{
		ID:                 ids.New(),
		Name:               strings.TrimSpace(req.Name),
		LocalDate:          req.LocalDate,
		RoutineID:          req.RoutineID,
		RoutineDayPosition: req.RoutineDayPosition,
		BodyweightKg:       req.BodyweightKg,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, workout)
}

func (h *Handlers) listWorkouts(c *gin.Context) {
	u := mustUser(c)

	var from, to *string
	if v := c.Query("from"); v != "" {
		if !validDate(v) {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "from must be an ISO date")
			return
		}
		from = &v
	}
	if v := c.Query("to"); v != "" {
		if !validDate(v) {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "to must be an ISO date")
			return
		}
		to = &v
	}

	limit := 50
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "limit must be a positive integer")
			return
		}
		limit = n
	}

	workouts, err := h.st.ListWorkouts(c.Request.Context(), u.ID, from, to, limit)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"workouts": workouts, "count": len(workouts)})
}

func (h *Handlers) getWorkout(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	workout, err := h.st.GetWorkout(c.Request.Context(), u.ID, id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, workout)
}

func (h *Handlers) saveWorkout(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}

	var in store.WorkoutInput
	if !bindJSON(c, &in) {
		return
	}
	normalizeWorkout(&in)
	if issues := validateWorkout(in); len(issues) > 0 {
		h.fail(c, &service.ValidationError{Fields: issues})
		return
	}

	workout, err := h.st.SaveWorkout(c.Request.Context(), u.ID, id, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, workout)
}

func (h *Handlers) deleteWorkout(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	if err := h.st.DeleteWorkout(c.Request.Context(), u.ID, id); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func normalizeWorkout(in *store.WorkoutInput) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Status == "" {
		in.Status = "in_progress"
	}
	for ei := range in.Exercises {
		in.Exercises[ei].Position = ei
		for si := range in.Exercises[ei].Sets {
			in.Exercises[ei].Sets[si].Position = si
			if in.Exercises[ei].Sets[si].Kind == "" {
				in.Exercises[ei].Sets[si].Kind = training.KindWorking
			}
		}
	}
}

func validateWorkout(in store.WorkoutInput) map[string]string {
	issues := map[string]string{}

	if n := len(in.Name); n < 1 || n > 120 {
		issues["name"] = "must be between 1 and 120 characters"
	}
	if !validDate(in.LocalDate) {
		issues["local_date"] = "must be an ISO date"
	}
	switch in.Status {
	case "planned", "in_progress", "completed", "skipped":
	default:
		issues["status"] = "must be planned, in_progress, completed or skipped"
	}
	if in.Version < 1 {
		issues["version"] = "must be the version you last read"
	}
	if in.SessionRPE != nil && (*in.SessionRPE < 1 || *in.SessionRPE > 10) {
		issues["session_rpe"] = "must be between 1 and 10"
	}
	if in.BodyweightKg != nil && (*in.BodyweightKg < 20 || *in.BodyweightKg > 400) {
		issues["bodyweight_kg"] = "must be between 20 and 400"
	}
	if in.StartedAt != nil && in.EndedAt != nil && in.EndedAt.Before(*in.StartedAt) {
		issues["ended_at"] = "must be after started_at"
	}
	if len(in.Exercises) > 30 {
		issues["exercises"] = "a session can hold at most 30 exercises"
	}

	for ei, ex := range in.Exercises {
		ep := "exercises[" + strconv.Itoa(ei) + "]."
		if !ids.Valid(ex.ExerciseID) {
			issues[ep+"exercise_id"] = "must be a valid exercise id"
		}
		if len(ex.Sets) > 40 {
			issues[ep+"sets"] = "at most 40 sets per exercise"
		}
		for si, set := range ex.Sets {
			sp := ep + "sets[" + strconv.Itoa(si) + "]."
			if !training.ValidKind(set.Kind) {
				issues[sp+"kind"] = "must be warmup, working, drop, amrap or timed"
			}
			if set.WeightKg != nil && (*set.WeightKg < 0 || *set.WeightKg > 1000) {
				issues[sp+"weight_kg"] = "must be between 0 and 1000"
			}
			if set.Reps != nil && (*set.Reps < 0 || *set.Reps > 500) {
				issues[sp+"reps"] = "must be between 0 and 500"
			}
			if set.DurationS != nil && (*set.DurationS < 0 || *set.DurationS > 86400) {
				issues[sp+"duration_s"] = "must be between 0 and 86400"
			}
			if set.RIR != nil && (*set.RIR < 0 || *set.RIR > 10) {
				issues[sp+"rir"] = "must be between 0 and 10"
			}
			if set.RPE != nil && (*set.RPE < 1 || *set.RPE > 10) {
				issues[sp+"rpe"] = "must be between 1 and 10"
			}
			if set.RIR != nil && set.RPE != nil {
				issues[sp+"rir"] = "record either RIR or RPE, not both"
			}
		}
	}
	return issues
}

// ---------------------------------------------------------------- bodyweight

func (h *Handlers) listBodyWeight(c *gin.Context) {
	u := mustUser(c)

	var from, to *string
	if v := c.Query("from"); v != "" {
		if !validDate(v) {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "from must be an ISO date")
			return
		}
		from = &v
	}
	if v := c.Query("to"); v != "" {
		if !validDate(v) {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "to must be an ISO date")
			return
		}
		to = &v
	}

	entries, err := h.st.ListBodyWeight(c.Request.Context(), u.ID, from, to)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries, "count": len(entries)})
}

type bodyWeightRequest struct {
	MeasuredOn string  `json:"measured_on"`
	WeightKg   float64 `json:"weight_kg"`
	Note       *string `json:"note"`
}

func (h *Handlers) saveBodyWeight(c *gin.Context) {
	u := mustUser(c)
	var req bodyWeightRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.MeasuredOn == "" {
		req.MeasuredOn = h.today(c, u.ID)
	}

	issues := map[string]string{}
	if !validDate(req.MeasuredOn) {
		issues["measured_on"] = "must be an ISO date"
	}
	if req.WeightKg < 20 || req.WeightKg > 400 {
		issues["weight_kg"] = "must be between 20 and 400"
	}
	if len(issues) > 0 {
		h.fail(c, &service.ValidationError{Fields: issues})
		return
	}

	entry, err := h.st.SaveBodyWeight(c.Request.Context(), u.ID, req.MeasuredOn, req.WeightKg, req.Note)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, entry)
}

func (h *Handlers) deleteBodyWeight(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	if err := h.st.DeleteBodyWeight(c.Request.Context(), u.ID, id); err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------------------------------------------------------------- statistics

func (h *Handlers) statsOverview(c *gin.Context) {
	u := mustUser(c)
	overview, err := h.st.Overview(c.Request.Context(), u.ID, h.today(c, u.ID))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, overview)
}

func (h *Handlers) statsRecords(c *gin.Context) {
	u := mustUser(c)
	records, err := h.st.Records(c.Request.Context(), u.ID, 50)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"records": records})
}

func (h *Handlers) statsProgression(c *gin.Context) {
	u := mustUser(c)
	exerciseID := c.Query("exercise_id")
	if !ids.Valid(exerciseID) {
		abortProblem(c, http.StatusBadRequest, "invalid_parameter", "exercise_id is required")
		return
	}

	var from, to *string
	if v := c.Query("from"); v != "" {
		if !validDate(v) {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "from must be an ISO date")
			return
		}
		from = &v
	}
	if v := c.Query("to"); v != "" {
		if !validDate(v) {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "to must be an ISO date")
			return
		}
		to = &v
	}

	points, err := h.st.Progression(c.Request.Context(), u.ID, exerciseID, from, to)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"exercise_id": exerciseID, "points": points})
}

// statsAnalytics returns the unified dashboard: running, strength, recovery and
// body weight, bucketed by the athlete's week start and time zone.
func (h *Handlers) statsAnalytics(c *gin.Context) {
	u := mustUser(c)

	weeks, months := 12, 6
	if raw := c.Query("weeks"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 104 {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "weeks must be between 1 and 104")
			return
		}
		weeks = n
	}
	if raw := c.Query("months"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 60 {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "months must be between 1 and 60")
			return
		}
		months = n
	}

	snapshot, err := h.st.Dashboard(c.Request.Context(), u.ID, h.today(c, u.ID), weeks, months)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, snapshot)
}

func (h *Handlers) statsConsistency(c *gin.Context) {
	u := mustUser(c)
	weeks := 12
	if raw := c.Query("weeks"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 104 {
			abortProblem(c, http.StatusBadRequest, "invalid_parameter", "weeks must be between 1 and 104")
			return
		}
		weeks = n
	}

	points, err := h.st.Consistency(c.Request.Context(), u.ID, h.today(c, u.ID), weeks)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"weeks": points})
}

// ---------------------------------------------------------------- exercises

func (h *Handlers) getExercise(c *gin.Context) {
	u := mustUser(c)
	id := c.Param("id")
	if !ids.Valid(id) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	exercise, err := h.st.GetExercise(c.Request.Context(), u.ID, id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, exercise)
}

// ---------------------------------------------------------------- helpers

func mustUser(c *gin.Context) store.User {
	u, _ := CurrentUser(c)
	return u
}

func shiftDate(date string, days int) string {
	t, err := time.Parse(dateLayout, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(dateLayout)
}
