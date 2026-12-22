// SPDX-License-Identifier: AGPL-3.0-or-later

// Package testsupport loads synthetic fixtures for tests.
//
// The fixture files contain invented values only: no real Garmin payload, no real
// athlete data. They exist so the arithmetic can be verified against numbers a
// human can check by hand, and so the same inputs drive both the pure-domain
// tests and the database integration tests.
package testsupport

import (
	"encoding/json"
	"fmt"
	"os"
)

// Activity is one synthetic imported activity.
type Activity struct {
	LocalDate  string   `json:"local_date"`
	TypeKey    string   `json:"type_key"`
	DistanceM  *float64 `json:"distance_m"`
	DurationS  *float64 `json:"duration_s"`
	ElevationM *float64 `json:"elevation_gain_m"`
	AvgHR      *float64 `json:"avg_hr"`
}

// Workout is one synthetic completed strength session.
type Workout struct {
	LocalDate   string  `json:"local_date"`
	VolumeKg    float64 `json:"volume_kg"`
	WorkingSets int     `json:"working_sets"`
}

// Sleep is one synthetic night.
type Sleep struct {
	Date   string `json:"date"`
	TotalS *int64 `json:"total_s"`
}

// HRV is one synthetic HRV summary.
type HRV struct {
	Date         string `json:"date"`
	LastNightAvg *int64 `json:"last_night_avg"`
}

// Weight is one synthetic weigh-in.
type Weight struct {
	Date     string  `json:"date"`
	WeightKg float64 `json:"weight_kg"`
}

// Period is the expected value of one bucket. Every field mirrors the API so a
// mismatch names the exact metric.
type Period struct {
	Start string `json:"start"`
	End   string `json:"end"`

	Partial     bool `json:"partial"`
	DaysCovered int  `json:"days_covered"`
	DaysTotal   int  `json:"days_total"`

	RunningDistanceM  float64  `json:"running_distance_m"`
	RunningDurationS  float64  `json:"running_duration_s"`
	RunningSessions   int      `json:"running_sessions"`
	RunningElevationM float64  `json:"running_elevation_m"`
	RunningPaceSPerKm *float64 `json:"running_pace_s_per_km"`
	RunningAvgHR      *float64 `json:"running_avg_hr"`
	RunningHRCoverage int      `json:"running_hr_sessions"`

	StrengthVolumeKg float64 `json:"strength_volume_kg"`
	StrengthSets     int     `json:"strength_sets"`
	StrengthSessions int     `json:"strength_sessions"`

	ActiveDays int `json:"active_days"`

	SleepHoursAvg *float64 `json:"sleep_hours_avg"`
	SleepNights   int      `json:"sleep_nights"`
	HRVAvg        *float64 `json:"hrv_avg"`
	HRVNights     int      `json:"hrv_nights"`
	WeightKgAvg   *float64 `json:"weight_kg_avg"`
	WeightEntries int      `json:"weight_entries"`
}

// Expected holds the assertions the fixture carries.
type Expected struct {
	Week20261019 Period `json:"week_2026_10_19"`
	CurrentWeek  Period `json:"current_week"`
	CurrentMonth Period `json:"current_month"`
}

// History is a whole fixture.
type History struct {
	Timezone     string     `json:"timezone"`
	WeekStartsOn int        `json:"week_starts_on"`
	Today        string     `json:"today"`
	Activities   []Activity `json:"activities"`
	Workouts     []Workout  `json:"workouts"`
	Sleep        []Sleep    `json:"sleep"`
	HRV          []HRV      `json:"hrv"`
	Weight       []Weight   `json:"weight"`
	Expected     Expected   `json:"expected"`
}

// LoadHistory reads and validates a fixture file.
func LoadHistory(path string) (History, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return History{}, fmt.Errorf("testsupport: read %s: %w", path, err)
	}

	var history History
	if err := json.Unmarshal(raw, &history); err != nil {
		return History{}, fmt.Errorf("testsupport: parse %s: %w", path, err)
	}
	if history.Today == "" {
		return History{}, fmt.Errorf("testsupport: %s has no today", path)
	}
	if history.Timezone == "" {
		return History{}, fmt.Errorf("testsupport: %s has no timezone", path)
	}
	return history, nil
}
