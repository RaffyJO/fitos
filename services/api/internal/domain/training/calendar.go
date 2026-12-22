// SPDX-License-Identifier: AGPL-3.0-or-later

package training

import "time"

// Calendar day kinds.
const (
	DayCompleted  = "completed"
	DayInProgress = "in_progress"
	DayPlanned    = "planned"
	DayMissed     = "missed"
	DayRest       = "rest"
	// DayRun is a planned running day. It has no routine behind it: a run is not
	// an exercise, so it carries a label instead.
	DayRun = "run"
)

// PlanRef points at one day of a routine. Position, not a database id, so a new
// routine version does not break the schedule.
type PlanRef struct {
	RoutineID   string `json:"routine_id"`
	DayPosition int    `json:"day_position"`
	RoutineName string `json:"routine_name"`
	DayName     string `json:"day_name"`
}

// Override replaces the plan for one date.
type Override struct {
	Kind string // "workout", "rest" or "run"
	Plan *PlanRef
	// Label describes a run day, e.g. "Easy run · 8 km".
	Label string
}

// WorkoutRef is the calendar's view of a logged session.
type WorkoutRef struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	VolumeKg    float64 `json:"volume_kg"`
	WorkingSets int     `json:"working_sets"`
}

// CalendarInput is everything needed to resolve a range of days.
type CalendarInput struct {
	From, To time.Time
	Today    time.Time

	Mode     string // "weekly" or "rotation"
	Week     map[int]PlanRef
	Rotation []PlanRef

	Overrides map[string]Override

	// CompletedBefore is the number of completed sessions before From; it sets
	// the rotation cursor so a range in the middle of the month still lands on
	// the right rotation entry.
	CompletedBefore int

	Workouts map[string][]WorkoutRef
}

// CalendarDay is one resolved day.
type CalendarDay struct {
	Date     string      `json:"date"`
	Kind     string      `json:"kind"`
	// Label describes a run day; empty for routine and rest days.
	Label    string      `json:"label"`
	Planned  *PlanRef    `json:"planned"`
	Workouts []WorkoutRef `json:"workouts"`
}

// ResolveCalendar answers "what was I supposed to do, and what did I do" for
// each date in the range.
//
// Rules:
//   - an override always wins, and never advances the rotation (a one-off swap
//     should not shift the rest of the cycle);
//   - in rotation mode every planned day advances the cursor, whether or not it
//     was trained, so the calendar is stable when viewed repeatedly;
//   - a planned day in the past with no workout is "missed", which is more
//     useful than pretending it is still upcoming.
func ResolveCalendar(in CalendarInput) []CalendarDay {
	days := make([]CalendarDay, 0, int(in.To.Sub(in.From).Hours()/24)+1)
	cursor := in.CompletedBefore
	today := in.Today.Format(dateLayout)

	for d := in.From; !d.After(in.To); d = d.AddDate(0, 0, 1) {
		key := d.Format(dateLayout)

		var plan *PlanRef
		var label string
		var runPlanned bool
		if override, ok := in.Overrides[key]; ok {
			plan = override.Plan
			label = override.Label
			runPlanned = override.Kind == DayRun
		} else {
			switch in.Mode {
			case "rotation":
				if len(in.Rotation) > 0 {
					candidate := in.Rotation[cursor%len(in.Rotation)]
					plan = &candidate
					cursor++
				}
			default: // weekly
				if candidate, ok := in.Week[int(d.Weekday())]; ok {
					plan = &candidate
				}
			}
		}

		workouts := in.Workouts[key]
		if workouts == nil {
			// Never serialise a null where the client expects a list.
			workouts = []WorkoutRef{}
		}
		day := CalendarDay{
			Date:     key,
			Label:    label,
			Planned:  plan,
			Workouts: workouts,
		}

		switch {
		case hasStatus(workouts, "completed"):
			day.Kind = DayCompleted
		case hasStatus(workouts, "in_progress"):
			day.Kind = DayInProgress
		case plan != nil && key < today:
			day.Kind = DayMissed
		case plan != nil:
			day.Kind = DayPlanned
		case runPlanned:
			day.Kind = DayRun
		default:
			day.Kind = DayRest
		}

		days = append(days, day)
	}
	return days
}

const dateLayout = "2006-01-02"

func hasStatus(workouts []WorkoutRef, status string) bool {
	for _, w := range workouts {
		if w.Status == status {
			return true
		}
	}
	return false
}
