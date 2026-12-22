// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

import (
	"time"

	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
)

// Record types are what the store writes. They are deliberately plain: no JSON
// tags, no wire names, so a change in the API cannot leak into the schema.

// ActivityRecord is a normalised activity.
type ActivityRecord struct {
	ActivityID      int64
	Name            string
	TypeKey         string
	EventTypeKey    string
	StartGMT        *time.Time
	StartLocal      *time.Time
	LocalDate       time.Time
	LocalDateSource string
	DurationS       *float64
	ElapsedS        *float64
	MovingS         *float64
	DistanceM       *float64
	Calories        *float64
	AvgHR           *float64
	MaxHR           *float64
	AvgPower        *float64
	MaxPower        *float64
	NormPower       *float64
	ElevationGainM  *float64
	Steps           *int64
	AerobicTE       *float64
	AnaerobicTE     *float64
	TSS             *float64
	VO2Max          *float64
	Manufacturer    *string
	LapCount        *int32
}

// LapRecord is one split of an activity detail.
type LapRecord struct {
	Index     int
	StartGMT  *time.Time
	DistanceM *float64
	DurationS *float64
	AvgHR     *float64
	MaxHR     *float64
	AvgPower  *float64
}

// DailyRecord is one day of health metrics. Nil means "not measured".
type DailyRecord struct {
	Date               time.Time
	Steps              *int64
	StepGoal           *int64
	DistanceM          *float64
	TotalCalories      *float64
	ActiveCalories     *float64
	BMRCalories        *float64
	RestingHR          *int64
	MinHR              *int64
	MaxHR              *int64
	AvgStress          *int64
	MaxStress          *int64
	StressQualifier    *string
	BodyBatteryCharged *int64
	BodyBatteryDrained *int64
	BodyBatteryHighest *int64
	BodyBatteryLowest  *int64
	BodyBatteryAtWake  *int64
	SpO2Avg            *float64
	SpO2Lowest         *int64
	RespirationAvg     *float64
	ModerateIntensity  *int64
	VigorousIntensity  *int64
	FloorsAscended     *int64
	HydrationML        *float64
}

// SleepRecord is one night.
type SleepRecord struct {
	Date       time.Time
	StartGMT   *time.Time
	EndGMT     *time.Time
	TotalS     *int64
	NapS       *int64
	DeepS      *int64
	LightS     *int64
	RemS       *int64
	AwakeS     *int64
	AwakeCount *int64
	AvgHR      *float64
	AvgSpO2    *float64
	LowestSpO2 *int64
	AvgResp    *float64
	AvgStress  *float64
}

// HRVRecord is one night's HRV summary.
type HRVRecord struct {
	Date                  time.Time
	LastNightAvg          *int64
	WeeklyAvg             *int64
	LastNightHigh         *int64
	BaselineLowUpper      *int64
	BaselineBalancedLow   *int64
	BaselineBalancedUpper *int64
	Status                *string
	Feedback              *string
}

// WeightRecord is one weigh-in from Garmin, already converted to kilograms.
type WeightRecord struct {
	Date      time.Time
	WeightKg  float64
	SourceKey string
}

// SkipReason explains why an item was not stored.
type SkipReason string

const (
	SkipNoDate   SkipReason = "no usable date"
	SkipNoID     SkipReason = "no identifier"
	SkipNoWeight SkipReason = "no usable weight"
	SkipBadValue SkipReason = "value outside the plausible range"
)

// Skip is a rejected item, surfaced in the run statistics instead of silently
// dropped.
type Skip struct {
	Reason SkipReason
	Detail string
}

// ---------------------------------------------------------------- activities

// NormalizeActivity converts one list item.
//
// The local date is derived in this order, and the source is recorded so the
// provenance is visible later:
//  1. `startTimeLocal` as written, when it is a wall-clock value;
//  2. `startTimeLocal` as an instant (when Garmin sent it as an epoch number),
//     resolved in the athlete's zone;
//  3. `startTimeGMT` resolved in the athlete's zone;
//  4. `beginTimestamp` (epoch millis) resolved in the athlete's zone.
func NormalizeActivity(a SummarizedActivity, loc *time.Location) (ActivityRecord, []Skip) {
	if a.ActivityID == 0 {
		return ActivityRecord{}, []Skip{{Reason: SkipNoID, Detail: "activityId was missing"}}
	}
	if loc == nil {
		loc = time.UTC
	}

	rec := ActivityRecord{
		ActivityID:     a.ActivityID,
		Name:           a.ActivityName.String(),
		TypeKey:        a.ActivityType.TypeKey.String(),
		EventTypeKey:   a.EventType.TypeKey.String(),
		DurationS:      a.Duration.Float(),
		ElapsedS:       a.ElapsedDuration.Float(),
		MovingS:        a.MovingDuration.Float(),
		DistanceM:      a.Distance.Float(),
		Calories:       a.Calories.Float(),
		AvgHR:          a.AverageHR.Float(),
		MaxHR:          a.MaxHR.Float(),
		AvgPower:       a.AvgPower.Float(),
		MaxPower:       a.MaxPower.Float(),
		NormPower:      a.NormPower.Float(),
		ElevationGainM: a.ElevationGain.Float(),
		Steps:          a.Steps.Int64(),
		AerobicTE:      a.AerobicTE.Float(),
		AnaerobicTE:    a.AnaerobicTE.Float(),
		TSS:            a.TSS.Float(),
		VO2Max:         a.VO2Max.Float(),
	}

	rec.StartGMT = a.StartTimeGMT.Instant()

	var skips []Skip

	switch {
	case a.StartTimeLocal.WallClock() != nil:
		local := *a.StartTimeLocal.WallClock()
		rec.StartLocal = &local
		rec.LocalDate = startOfDay(local)
		rec.LocalDateSource = "start_time_local"

	case a.StartTimeLocal.Instant() != nil:
		local := *a.StartTimeLocal.Instant()
		rec.StartLocal = &local
		rec.LocalDate = startOfDay(local.In(loc))
		rec.LocalDateSource = "start_time_local"

	case rec.StartGMT != nil:
		rec.LocalDate = startOfDay(rec.StartGMT.In(loc))
		rec.LocalDateSource = "start_time_gmt"

	default:
		if date, ok := beginTimestampDate(a.BeginTimestamp, loc); ok {
			rec.LocalDate = date
			rec.LocalDateSource = "begin_timestamp"
		} else {
			skips = append(skips, Skip{
				Reason: SkipNoDate,
				Detail: "activity had no parseable start time",
			})
		}
	}

	return rec, skips
}

// beginTimestampDate reads the last-resort source, kept separate so the switch
// above stays readable.
func beginTimestampDate(begin Number, loc *time.Location) (time.Time, bool) {
	ms := begin.Int64()
	if ms == nil || *ms <= 0 {
		return time.Time{}, false
	}
	instant := time.UnixMilli(*ms).UTC()
	return startOfDay(instant.In(loc)), true
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// NormalizeLaps converts the detail response's splits.
func NormalizeLaps(detail ActivityDetail) []LapRecord {
	laps := make([]LapRecord, 0, len(detail.SplitSummaries))
	for i, split := range detail.SplitSummaries {
		laps = append(laps, LapRecord{
			Index:     i,
			StartGMT:  split.StartTimeGMT.Instant(),
			DistanceM: split.Distance.Float(),
			DurationS: split.Duration.Float(),
			AvgHR:     split.AverageHR.Float(),
			MaxHR:     split.MaxHR.Float(),
			AvgPower:  split.AveragePower.Float(),
		})
	}
	return laps
}

// ---------------------------------------------------------------- health

// NormalizeDaily converts one day of health metrics.
func NormalizeDaily(s DailySummary) (DailyRecord, []Skip) {
	date, ok := parseCalendarDate(s.CalendarDate.String())
	if !ok {
		return DailyRecord{}, []Skip{{Reason: SkipNoDate, Detail: "daily summary had no calendarDate"}}
	}

	return DailyRecord{
		Date:               date,
		Steps:              s.TotalSteps.Int64(),
		StepGoal:           s.StepGoal.Int64(),
		DistanceM:          s.DistanceM.Float(),
		TotalCalories:      s.TotalCalories.Float(),
		ActiveCalories:     s.ActiveCalories.Float(),
		BMRCalories:        s.BMRCalories.Float(),
		RestingHR:          s.RestingHR.Int64(),
		MinHR:              s.MinHR.Int64(),
		MaxHR:              s.MaxHR.Int64(),
		AvgStress:          s.AvgStress.Int64(),
		MaxStress:          s.MaxStress.Int64(),
		StressQualifier:    s.StressQualifier.Ptr(),
		BodyBatteryCharged: s.BodyBatteryCharged.Int64(),
		BodyBatteryDrained: s.BodyBatteryDrained.Int64(),
		BodyBatteryHighest: s.BodyBatteryHighest.Int64(),
		BodyBatteryLowest:  s.BodyBatteryLowest.Int64(),
		BodyBatteryAtWake:  s.BodyBatteryAtWake.Int64(),
		SpO2Avg:            s.AverageSpo2.Float(),
		SpO2Lowest:         s.LowestSpo2.Int64(),
		RespirationAvg:     s.Respiration.Float(),
		ModerateIntensity:  s.ModerateIntensity.Int64(),
		VigorousIntensity:  s.VigorousIntensity.Int64(),
		FloorsAscended:     s.FloorsAscended.Int64(),
		HydrationML:        s.HydrationML.Float(),
	}, nil
}

// NormalizeSleep converts one night.
func NormalizeSleep(s SleepDay) (SleepRecord, []Skip) {
	date, ok := parseCalendarDate(s.CalendarDate.String())
	if !ok {
		return SleepRecord{}, []Skip{{Reason: SkipNoDate, Detail: "sleep record had no calendarDate"}}
	}

	return SleepRecord{
		Date:       date,
		StartGMT:   s.SleepStartGMT.Instant(),
		EndGMT:     s.SleepEndGMT.Instant(),
		TotalS:     s.SleepTimeSeconds.Int64(),
		NapS:       s.NapTimeSeconds.Int64(),
		DeepS:      s.DeepSleepSeconds.Int64(),
		LightS:     s.LightSleepSeconds.Int64(),
		RemS:       s.RemSleepSeconds.Int64(),
		AwakeS:     s.AwakeSleepSeconds.Int64(),
		AwakeCount: s.AwakeCount.Int64(),
		AvgHR:      s.AvgHeartRate.Float(),
		AvgSpO2:    s.AvgSpo2.Float(),
		LowestSpO2: s.LowestSpo2.Int64(),
		AvgResp:    s.AvgRespiration.Float(),
		AvgStress:  s.AvgSleepStress.Float(),
	}, nil
}

// NormalizeHRV converts one HRV summary.
func NormalizeHRV(h HRVDay) (HRVRecord, []Skip) {
	date, ok := parseCalendarDate(h.CalendarDate.String())
	if !ok {
		return HRVRecord{}, []Skip{{Reason: SkipNoDate, Detail: "HRV summary had no calendarDate"}}
	}

	return HRVRecord{
		Date:                  date,
		LastNightAvg:          h.LastNightAvg.Int64(),
		WeeklyAvg:             h.WeeklyAvg.Int64(),
		LastNightHigh:         h.LastNight5Min.Int64(),
		BaselineLowUpper:      h.Baseline.LowUpper.Int64(),
		BaselineBalancedLow:   h.Baseline.BalancedLow.Int64(),
		BaselineBalancedUpper: h.Baseline.BalancedUpper.Int64(),
		Status:                h.Status.Ptr(),
		Feedback:              h.FeedbackPhrase.Ptr(),
	}, nil
}

// NormalizeWeight converts the weight range response.
//
// The specification does not state units for this payload; Garmin's own web
// client sends grams, so values are divided by 1000 and rejected unless they
// land in a plausible human range. A silent unit change upstream therefore
// produces a skip, never a wrong row.
func NormalizeWeight(w WeightResponse) ([]WeightRecord, []Skip) {
	var out []WeightRecord
	var skips []Skip

	for _, day := range w.DailyWeightSummaries {
		date, ok := parseCalendarDate(day.SummaryDate.String())
		if !ok {
			skips = append(skips, Skip{Reason: SkipNoDate, Detail: "weight summary had no summaryDate"})
			continue
		}

		grams := 0.0
		found := false

		for _, metric := range day.AllMetrics {
			if v := metric.WeightG.Float(); v != nil && *v > 0 {
				grams, found = *v, true
				break
			}
			if v := metric.Weight.Float(); v != nil && *v > 0 {
				grams, found = *v, true
				break
			}
		}

		if !found {
			// minWeight/maxWeight are the same value on a single-entry day;
			// only then is it unambiguous.
			min, max := day.MinWeight.Float(), day.MaxWeight.Float()
			if min != nil && max != nil && *min == *max && *min > 0 {
				grams, found = *min, true
			}
		}

		if !found {
			skips = append(skips, Skip{Reason: SkipNoWeight, Detail: "no weight value on " + day.SummaryDate.String()})
			continue
		}

		kg := grams / 1000
		if kg < 20 || kg > 400 {
			skips = append(skips, Skip{Reason: SkipBadValue, Detail: "weight outside 20–400 kg after conversion"})
			continue
		}

		out = append(out, WeightRecord{
			Date:      date,
			WeightKg:  roundKg(kg),
			SourceKey: "garmin:" + day.SummaryDate.String(),
		})
	}
	return out, skips
}

func roundKg(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// parseCalendarDate parses the `calendarDate` / `summaryDate` fields, which the
// spec types as strings rather than `format: date`.
//
// The `20060102` layout is included because a date observed as a bare number
// (which Text preserves verbatim) has exactly one sensible reading.
func parseCalendarDate(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", "20060102", time.RFC3339, "2006-01-02T15:04:05.000"} {
		if t, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return analytics.StartOfDay(t), true
		}
	}
	return time.Time{}, false
}
