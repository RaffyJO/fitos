// SPDX-License-Identifier: AGPL-3.0-or-later

// Package analytics turns persisted rows into time-bucketed summaries.
//
// Design rules, all of which exist because the alternative produces numbers that
// are quietly wrong:
//
//   - Everything here is pure. No database, no clock, no configuration lookup.
//     The caller supplies `today`, the time zone and the week start.
//   - A day is a calendar day in the athlete's zone, never UTC. Instants stay
//     UTC in storage; only the calendar conversion happens upstream, when the
//     local date is derived.
//   - Buckets are always dense. A week with no training is present with zeros,
//     so a gap is visible as a gap instead of being interpolated away.
//   - A bucket that is not fully covered by the requested range or by elapsed
//     time is marked Partial, with the covered day count, so a Tuesday-to-date
//     figure is never compared as if it were a full week.
//   - Missing data is nil, never zero. "No sleep measured" and "slept zero
//     hours" are different facts.
//   - Every metric family is labelled with its origin (Garmin, FitOS, or a
//     calculation over both).
//
// Formulas are documented in docs/analytics.md.
package analytics

import (
	"math"
	"sort"
	"strings"
	"time"
)

// DateLayout is the ISO calendar-date format used throughout the API.
const DateLayout = "2006-01-02"

// MinPaceDistanceM is the shortest run for which a pace is reported. Below this
// the figure is dominated by GPS noise and rounding, so it is withheld rather
// than shown as a confident number (docs/analytics.md §3).
const MinPaceDistanceM = 500.0

// ------------------------------------------------------------------ buckets

// Kind names a bucket length.
type Kind string

const (
	KindWeek  Kind = "week"
	KindMonth Kind = "month"
	// KindRange is an arbitrary inclusive window. It is only produced by Window,
	// which the AI tools use, and never appears in /stats/analytics.
	KindRange Kind = "range"
)

// Bucket is one aggregation window.
type Bucket struct {
	Kind        Kind
	Start       time.Time
	End         time.Time
	Partial     bool
	DaysCovered int
	DaysTotal   int
}

// StartOfDay truncates to midnight UTC. Dates are carried as UTC midnight so
// comparisons and formatting are stable; they are never converted to an instant.
func StartOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// ParseDate reads an ISO calendar date.
func ParseDate(raw string) (time.Time, bool) {
	t, err := time.ParseInLocation(DateLayout, raw, time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return StartOfDay(t), true
}

// StartOfWeek returns the first day of the week containing d.
// weekStartsOn follows time.Weekday (0 = Sunday), matching user_settings.
func StartOfWeek(d time.Time, weekStartsOn int) time.Time {
	d = StartOfDay(d)
	if weekStartsOn < 0 || weekStartsOn > 6 {
		weekStartsOn = 1 // Monday, the documented default
	}
	delta := (int(d.Weekday()) - weekStartsOn + 7) % 7
	return d.AddDate(0, 0, -delta)
}

// StartOfMonth returns the first day of the month containing d.
func StartOfMonth(d time.Time) time.Time {
	d = StartOfDay(d)
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// WeekBuckets covers [from, to] with whole weeks aligned to weekStartsOn.
func WeekBuckets(from, to, today time.Time, weekStartsOn int) []Bucket {
	if to.Before(from) {
		return nil
	}
	first := StartOfWeek(from, weekStartsOn)
	lastStart := StartOfWeek(to, weekStartsOn)

	var out []Bucket
	for start := first; !start.After(lastStart); start = start.AddDate(0, 0, 7) {
		out = append(out, Bucket{
			Kind:      KindWeek,
			Start:     start,
			End:       start.AddDate(0, 0, 6),
			DaysTotal: 7,
		})
	}
	return finalize(out, from, to, today)
}

// MonthBuckets covers [from, to] with whole calendar months.
func MonthBuckets(from, to, today time.Time) []Bucket {
	if to.Before(from) {
		return nil
	}
	first := StartOfMonth(from)
	lastStart := StartOfMonth(to)

	var out []Bucket
	for start := first; !start.After(lastStart); start = start.AddDate(0, 1, 0) {
		end := start.AddDate(0, 1, -1)
		out = append(out, Bucket{
			Kind:      KindMonth,
			Start:     start,
			End:       end,
			DaysTotal: daysIn(end),
		})
	}
	return finalize(out, from, to, today)
}

// finalize marks coverage. A bucket is partial when it extends outside the
// requested range or beyond the day the report was produced.
func finalize(buckets []Bucket, from, to, today time.Time) []Bucket {
	for i := range buckets {
		b := &buckets[i]

		covered := 0
		for d := b.Start; !d.After(b.End); d = d.AddDate(0, 0, 1) {
			if d.Before(from) || d.After(to) || d.After(today) {
				continue
			}
			covered++
		}

		b.DaysCovered = covered
		b.Partial = covered < b.DaysTotal
	}
	return buckets
}

func daysIn(d time.Time) int {
	return time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// Contains reports whether a calendar date falls inside the bucket.
func (b Bucket) Contains(date time.Time) bool {
	date = StartOfDay(date)
	return !date.Before(b.Start) && !date.After(b.End)
}

// LocalDate returns the calendar date of an instant in a zone.
//
// This is the single place FitOS applies its timezone policy for analytics: an
// activity that starts at 23:50 in the athlete's zone belongs to that day, even
// though the stored instant is already the next day in UTC.
func LocalDate(instant time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	return StartOfDay(instant.In(loc))
}

// Days returns each calendar date in the bucket.
func (b Bucket) Days() []time.Time {
	var out []time.Time
	for d := b.Start; !d.After(b.End); d = d.AddDate(0, 0, 1) {
		out = append(out, d)
	}
	return out
}

// ------------------------------------------------------------------ rows

// ActivityRow is one imported Garmin activity, reduced to what the aggregates
// need. Nil means the source did not provide the value.
type ActivityRow struct {
	LocalDate  time.Time
	TypeKey    string
	DistanceM  *float64
	DurationS  *float64
	ElevationM *float64
	AvgHR      *float64
}

// WorkoutRow is one completed strength session from FitOS's own log.
type WorkoutRow struct {
	LocalDate   time.Time
	VolumeKg    float64
	WorkingSets int
}

// SleepRow is one night.
type SleepRow struct {
	Date   time.Time
	TotalS *int64
}

// HRVRow is one night's HRV summary.
type HRVRow struct {
	Date         time.Time
	LastNightAvg *int64
}

// WeightRow is one weigh-in.
type WeightRow struct {
	Date     time.Time
	WeightKg float64
}

// Input is everything the aggregates read.
type Input struct {
	Activities []ActivityRow
	Workouts   []WorkoutRow
	Sleep      []SleepRow
	HRV        []HRVRow
	Weight     []WeightRow
}

// ------------------------------------------------------------------ output

// Period is one aggregated window, as returned by the API.
type Period struct {
	Kind  Kind   `json:"kind"`
	Start string `json:"start"`
	End   string `json:"end"`

	// Partial is true when the window is not fully covered by the requested
	// range or by elapsed time. Read with DaysCovered/DaysTotal.
	Partial     bool `json:"partial"`
	DaysCovered int  `json:"days_covered"`
	DaysTotal   int  `json:"days_total"`

	// Running figures come from Garmin activities whose type is classified as
	// running (docs/analytics.md §2).
	RunningDistanceM  float64  `json:"running_distance_m"`
	RunningDurationS  float64  `json:"running_duration_s"`
	RunningSessions   int      `json:"running_sessions"`
	RunningElevationM float64  `json:"running_elevation_m"`
	RunningPaceSPerKm *float64 `json:"running_pace_s_per_km"`
	RunningAvgHR      *float64 `json:"running_avg_hr"`
	RunningHRCoverage int      `json:"running_hr_sessions"`

	// Strength figures come from FitOS's own session log.
	StrengthVolumeKg float64 `json:"strength_volume_kg"`
	StrengthSets     int     `json:"strength_sets"`
	StrengthSessions int     `json:"strength_sessions"`

	// ActiveDays counts distinct dates with a completed strength session or any
	// imported activity.
	ActiveDays int `json:"active_days"`

	// Recovery and body composition. Nil means "not measured in this window".
	SleepHoursAvg *float64 `json:"sleep_hours_avg"`
	SleepNights   int      `json:"sleep_nights"`
	HRVAvg        *float64 `json:"hrv_avg"`
	HRVNights     int      `json:"hrv_nights"`
	WeightKgAvg   *float64 `json:"weight_kg_avg"`
	WeightEntries int      `json:"weight_entries"`
}

// Snapshot is the dashboard payload.
type Snapshot struct {
	Timezone     string            `json:"timezone"`
	Today        string            `json:"today"`
	WeekStartsOn int               `json:"week_starts_on"`
	CurrentWeek  Period            `json:"current_week"`
	CurrentMonth Period            `json:"current_month"`
	Weeks        []Period          `json:"weeks"`
	Months       []Period          `json:"months"`
	Sources      map[string]string `json:"sources"`
}

// Source labels. Every metric family is labelled so a reader can tell a Garmin
// measurement from a FitOS calculation.
const (
	SourceGarmin     = "garmin"
	SourceLocal      = "local"
	SourceCalculated = "calculated"
	SourceMixed      = "mixed"
)

// Sources describes where each metric family comes from.
func Sources() map[string]string {
	return map[string]string{
		"running_distance":  SourceGarmin,
		"running_duration":  SourceGarmin,
		"running_elevation": SourceGarmin,
		"running_avg_hr":    SourceGarmin,
		"running_pace":      SourceCalculated,
		"strength_volume":   SourceCalculated,
		"strength_sets":     SourceLocal,
		"sleep":             SourceGarmin,
		"hrv":               SourceGarmin,
		"weight":            SourceMixed,
		"active_days":       SourceCalculated,
	}
}

// Options bound the report.
type Options struct {
	Timezone     string
	WeekStartsOn int
	Today        time.Time
	// Weeks and Months are how many buckets to emit, ending with the bucket that
	// contains Today.
	Weeks  int
	Months int
}

// Build assembles the snapshot. It never returns an error: absent data produces
// an empty but structurally complete report.
func Build(in Input, opts Options) Snapshot {
	today := StartOfDay(opts.Today)
	if opts.Weeks <= 0 {
		opts.Weeks = 12
	}
	if opts.Months <= 0 {
		opts.Months = 6
	}

	currentWeekStart := StartOfWeek(today, opts.WeekStartsOn)
	currentMonthStart := StartOfMonth(today)

	weekFrom := currentWeekStart.AddDate(0, 0, -7*(opts.Weeks-1))
	monthFrom := currentMonthStart.AddDate(0, -(opts.Months - 1), 0)

	weeks := WeekBuckets(weekFrom, today, today, opts.WeekStartsOn)
	months := MonthBuckets(monthFrom, today, today)

	snapshot := Snapshot{
		Timezone:     opts.Timezone,
		Today:        today.Format(DateLayout),
		WeekStartsOn: opts.WeekStartsOn,
		Sources:      Sources(),
		Weeks:        summarizeAll(in, weeks),
		Months:       summarizeAll(in, months),
	}

	// Both series are dense and end with the bucket containing Today, so the
	// current period is their last element. The fallback keeps the shape valid
	// even if a caller asks for zero buckets.
	snapshot.CurrentWeek = lastOr(snapshot.Weeks, Bucket{
		Kind: KindWeek, Start: currentWeekStart, End: currentWeekStart.AddDate(0, 0, 6),
		DaysTotal: 7,
	})
	snapshot.CurrentMonth = lastOr(snapshot.Months, Bucket{
		Kind: KindMonth, Start: currentMonthStart, End: currentMonthStart.AddDate(0, 1, -1),
		DaysTotal: daysIn(currentMonthStart.AddDate(0, 1, -1)),
	})

	return snapshot
}

// Window summarizes an arbitrary inclusive date range using exactly the same
// rules as a dashboard bucket, so an answer about "the last 30 days" is produced
// by the same arithmetic a chart uses.
func Window(in Input, start, end time.Time) Period {
	from, to := StartOfDay(start), StartOfDay(end)
	if to.Before(from) {
		from, to = to, from
	}
	days := int(to.Sub(from).Hours()/24) + 1

	bucket := Bucket{
		Kind:        KindRange,
		Start:       from,
		End:         to,
		DaysCovered: days,
		DaysTotal:   days,
	}
	return summarize(in, bucket)
}

// lastOr returns the final period, or summarizes a synthetic bucket when the
// series is empty.
func lastOr(periods []Period, fallback Bucket) Period {
	if n := len(periods); n > 0 {
		return periods[n-1]
	}
	return Period{
		Kind: fallback.Kind, Start: fallback.Start.Format(DateLayout),
		End: fallback.End.Format(DateLayout), Partial: true,
	}
}

func summarizeAll(in Input, buckets []Bucket) []Period {
	out := make([]Period, 0, len(buckets))
	for _, bucket := range buckets {
		out = append(out, summarize(in, bucket))
	}
	return out
}

// summarize folds every row that belongs to the bucket.
func summarize(in Input, bucket Bucket) Period {
	p := Period{
		Kind:        bucket.Kind,
		Start:       bucket.Start.Format(DateLayout),
		End:         bucket.End.Format(DateLayout),
		Partial:     bucket.Partial,
		DaysCovered: bucket.DaysCovered,
		DaysTotal:   bucket.DaysTotal,
	}

	active := map[string]struct{}{}

	// Running. HR is weighted by duration so a 20-minute interval session does
	// not count as much as a two-hour long run.
	var hrWeighted, hrWeight float64
	for _, a := range in.Activities {
		if !bucket.Contains(a.LocalDate) {
			continue
		}
		active[a.LocalDate.Format(DateLayout)] = struct{}{}

		if !IsRunning(a.TypeKey) {
			continue
		}
		p.RunningSessions++
		if a.DistanceM != nil {
			p.RunningDistanceM += *a.DistanceM
		}
		if a.DurationS != nil {
			p.RunningDurationS += *a.DurationS
		}
		if a.ElevationM != nil {
			p.RunningElevationM += *a.ElevationM
		}
		if a.AvgHR != nil && a.DurationS != nil && *a.DurationS > 0 {
			hrWeighted += *a.AvgHR * *a.DurationS
			hrWeight += *a.DurationS
			p.RunningHRCoverage++
		}
	}

	for _, w := range in.Workouts {
		if !bucket.Contains(w.LocalDate) {
			continue
		}
		active[w.LocalDate.Format(DateLayout)] = struct{}{}
		p.StrengthSessions++
		p.StrengthVolumeKg += w.VolumeKg
		p.StrengthSets += w.WorkingSets
	}

	p.ActiveDays = len(active)

	if pace, ok := PaceSecondsPerKm(p.RunningDistanceM, p.RunningDurationS); ok {
		p.RunningPaceSPerKm = &pace
	}
	if hrWeight > 0 {
		mean := round2(hrWeighted / hrWeight)
		p.RunningAvgHR = &mean
	}

	var sleepTotal float64
	for _, s := range in.Sleep {
		if !bucket.Contains(s.Date) || s.TotalS == nil || *s.TotalS <= 0 {
			continue
		}
		sleepTotal += float64(*s.TotalS)
		p.SleepNights++
	}
	if p.SleepNights > 0 {
		hours := round2(sleepTotal / float64(p.SleepNights) / 3600)
		p.SleepHoursAvg = &hours
	}

	var hrvTotal float64
	for _, h := range in.HRV {
		if !bucket.Contains(h.Date) || h.LastNightAvg == nil {
			continue
		}
		hrvTotal += float64(*h.LastNightAvg)
		p.HRVNights++
	}
	if p.HRVNights > 0 {
		mean := round2(hrvTotal / float64(p.HRVNights))
		p.HRVAvg = &mean
	}

	// Weight is read as one value per entry; the query layer already collapses
	// multiple entries on the same date to their mean (docs/analytics.md §3).
	var weightTotal float64
	for _, w := range in.Weight {
		if !bucket.Contains(w.Date) {
			continue
		}
		weightTotal += w.WeightKg
		p.WeightEntries++
	}
	if p.WeightEntries > 0 {
		mean := round2(weightTotal / float64(p.WeightEntries))
		p.WeightKgAvg = &mean
	}

	p.RunningDistanceM = round2(p.RunningDistanceM)
	p.RunningDurationS = round2(p.RunningDurationS)
	p.RunningElevationM = round2(p.RunningElevationM)
	p.StrengthVolumeKg = round2(p.StrengthVolumeKg)

	return p
}

// ------------------------------------------------------------------ formulas

// PaceSecondsPerKm is duration ÷ distance, in seconds per kilometre.
//
// Returns false when either input is missing or non-positive, or when the run is
// shorter than MinPaceDistanceM — a pace over 300 m is noise presented as
// precision.
func PaceSecondsPerKm(distanceM, durationS float64) (float64, bool) {
	if distanceM < MinPaceDistanceM || durationS <= 0 {
		return 0, false
	}
	return round2(durationS / (distanceM / 1000)), true
}

// WeightedMean returns the weighted arithmetic mean when the weights sum to a
// positive value.
func WeightedMean(values, weights []float64) (float64, bool) {
	if len(values) != len(weights) || len(values) == 0 {
		return 0, false
	}
	var sum, weight float64
	for i := range values {
		if weights[i] <= 0 {
			continue
		}
		sum += values[i] * weights[i]
		weight += weights[i]
	}
	if weight <= 0 {
		return 0, false
	}
	return round2(sum / weight), true
}

// PercentChange returns the change from first to last as a percentage of the
// first value. It returns false when the baseline is zero, because a change from
// nothing has no meaningful percentage.
func PercentChange(first, last float64) (float64, bool) {
	if first == 0 {
		return 0, false
	}
	return round2((last - first) / first * 100), true
}

// ClassifyType maps a Garmin activityType.typeKey to a coarse family.
//
// The specification declares typeKey as a free string and does not enumerate its
// values (docs/garmin-integration.md §4), so this list is FitOS's own and is
// documented as such. Unknown keys are "other" rather than guessed.
func ClassifyType(typeKey string) string {
	key := strings.ToLower(strings.TrimSpace(typeKey))
	if key == "" {
		return "other"
	}

	switch {
	case runningTypes[key]:
		return "running"
	case strings.Contains(key, "ride"), strings.Contains(key, "biking"), strings.Contains(key, "cycling"):
		return "cycling"
	case strings.Contains(key, "swim"):
		return "swimming"
	case strings.Contains(key, "walk"), strings.Contains(key, "hik"):
		return "walking"
	case strings.Contains(key, "strength"):
		return "strength"
	default:
		return "other"
	}
}

// runningTypes is FitOS's own classification list; see ClassifyType.
var runningTypes = map[string]bool{
	"running":           true,
	"trail_running":     true,
	"treadmill_running": true,
	"track_running":     true,
	"indoor_running":    true,
	"street_running":    true,
	"virtual_run":       true,
	"obstacle_run":      true,
	"ultra_run":         true,
}

// IsRunning reports whether a Garmin type key is a running activity.
func IsRunning(typeKey string) bool {
	return ClassifyType(typeKey) == "running"
}

// ------------------------------------------------------------------ series

// Point is one value on a dated series.
type Point struct {
	Date  string   `json:"date"`
	Value *float64 `json:"value"`
}

// Series returns the non-nil values of a period series in order. Weeks with no
// measurement are omitted rather than plotted as zero.
func Series(periods []Period, pick func(Period) *float64) []Point {
	out := make([]Point, 0, len(periods))
	for _, p := range periods {
		if v := pick(p); v != nil {
			out = append(out, Point{Date: p.Start, Value: v})
		}
	}
	return out
}

// SortActivities is a stable ordering helper for tests and fixtures.
func SortActivities(rows []ActivityRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].LocalDate.Equal(rows[j].LocalDate) {
			return rows[i].TypeKey < rows[j].TypeKey
		}
		return rows[i].LocalDate.Before(rows[j].LocalDate)
	})
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}
