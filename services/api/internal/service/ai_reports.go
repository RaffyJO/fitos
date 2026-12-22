// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai"
	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Report period kinds.
const (
	ReportWeek  = "week"
	ReportMonth = "month"
)

// WeightTrend is the start/end of the body-weight series in a period.
type WeightTrend struct {
	StartKg  float64 `json:"start_kg"`
	EndKg    float64 `json:"end_kg"`
	ChangeKg float64 `json:"change_kg"`
	Entries  int     `json:"entries"`
}

// ReportDisplay holds the same numbers in the units a report is written in.
// They exist so the model never has to convert: a conversion is exactly where an
// invented number comes from. Every field is computed here, deterministically.
type ReportDisplay struct {
	RunningDistanceKm      float64  `json:"running_distance_km"`
	RunningDurationMinutes float64  `json:"running_duration_minutes"`
	RunningPaceSPerKm      *float64 `json:"running_pace_s_per_km,omitempty"`
	StrengthVolumeKg       float64  `json:"strength_volume_kg"`
	SleepHoursAvg          *float64 `json:"sleep_hours_avg,omitempty"`
	HRVAvg                 *float64 `json:"hrv_avg,omitempty"`
	WeightKgAvg            *float64 `json:"weight_kg_avg,omitempty"`
}

// ReportMetrics is the deterministic half of a report. The narrative is only
// allowed to talk about numbers that appear in this struct.
type ReportMetrics struct {
	PeriodKind      string                 `json:"period_kind"`
	PeriodStart     string                 `json:"period_start"`
	PeriodEnd       string                 `json:"period_end"`
	Timezone        string                 `json:"timezone"`
	Totals          analytics.Period       `json:"totals"`
	Display         ReportDisplay          `json:"display"`
	Previous        *analytics.Period      `json:"previous,omitempty"`
	Weekly          []analytics.Period     `json:"weekly"`
	Goals           []store.Goal           `json:"goals"`
	PersonalRecords []store.ExerciseRecord `json:"personal_records"`
	BodyWeight      *WeightTrend           `json:"body_weight,omitempty"`
	Missing         []string               `json:"missing_data"`
	Method          map[string]string      `json:"method"`
}

// displayFor builds the human-unit view of a period.
func displayFor(p analytics.Period) ReportDisplay {
	out := ReportDisplay{
		RunningDistanceKm:      round1(p.RunningDistanceM / 1000),
		RunningDurationMinutes: round1(p.RunningDurationS / 60),
		StrengthVolumeKg:       round1(p.StrengthVolumeKg),
	}
	if p.RunningPaceSPerKm != nil {
		pace := round1(*p.RunningPaceSPerKm)
		out.RunningPaceSPerKm = &pace
	}
	if p.SleepHoursAvg != nil {
		hours := round1(*p.SleepHoursAvg)
		out.SleepHoursAvg = &hours
	}
	if p.HRVAvg != nil {
		hrv := round1(*p.HRVAvg)
		out.HRVAvg = &hrv
	}
	if p.WeightKgAvg != nil {
		weight := round1(*p.WeightKgAvg)
		out.WeightKgAvg = &weight
	}
	return out
}

// GenerateReport builds the previous complete week or month.
func (a *AIService) GenerateReport(ctx context.Context, userID, kind string) (store.AIReport, error) {
	if !a.cfg.AIEnabled {
		return store.AIReport{}, ErrAIDisabled
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != ReportWeek && kind != ReportMonth {
		return store.AIReport{}, validation("period", "period must be week or month")
	}

	settingsRow, err := a.store.Settings(ctx, userID)
	if err != nil {
		return store.AIReport{}, err
	}
	location, today := a.localToday(settingsRow)

	// The previous complete period: a report on a half-finished week would
	// compare unlike windows.
	var start, end time.Time
	switch kind {
	case ReportWeek:
		currentWeek := analytics.StartOfWeek(today, int(settingsRow.WeekStartsOn))
		start = currentWeek.AddDate(0, 0, -7)
		end = start.AddDate(0, 0, 6)
	default:
		currentMonth := analytics.StartOfMonth(today)
		start = currentMonth.AddDate(0, -1, 0)
		end = start.AddDate(0, 1, -1)
	}
	previousStart := start.AddDate(0, 0, -int(end.Sub(start).Hours()/24)-1)
	previousEnd := start.AddDate(0, 0, -1)
	if kind == ReportMonth {
		previousStart = start.AddDate(0, -1, 0)
		previousEnd = start.AddDate(0, 0, -1)
	}
	_ = previousStart

	input, err := a.store.AnalyticsInput(ctx, userID, previousEnd, end)
	if err != nil {
		return store.AIReport{}, err
	}

	totals := analytics.Window(input, start, end)
	previous := analytics.Window(input, previousStart, previousEnd)
	previous.Start = previousStart.Format(analytics.DateLayout)
	previous.End = previousEnd.Format(analytics.DateLayout)

	metrics := ReportMetrics{
		PeriodKind:  kind,
		PeriodStart: start.Format(analytics.DateLayout),
		PeriodEnd:   end.Format(analytics.DateLayout),
		Timezone:    location.String(),
		Totals:      totals,
		Display:     displayFor(totals),
		Previous:    &previous,
		Method: map[string]string{
			"running_distance": "sum of Garmin activities classified as running",
			"running_pace":     "FitOS calculation: total duration divided by total distance, null below 500 m",
			"strength_volume":  "FitOS calculation: sum of working/drop/amrap set load x reps, warm-ups excluded",
			"sleep":            "mean of recorded nights; missing nights are excluded, not zero",
			"hrv":              "mean of Garmin last-night averages",
			"body_weight":      "mean per day, then first to last day in the period",
			"estimated_1rm":    "Epley with a 1.4x clamp above 12 reps",
			"display":          "the display block repeats the totals in km, minutes and kg so prose never needs to convert",
		},
	}

	// Weekly shape inside the period, so a month report can talk about trend.
	if kind == ReportMonth {
		for weekStart := analytics.StartOfWeek(start, int(settingsRow.WeekStartsOn)); !weekStart.After(end); weekStart = weekStart.AddDate(0, 0, 7) {
			metrics.Weekly = append(metrics.Weekly, analytics.Window(input, weekStart, weekStart.AddDate(0, 0, 6)))
		}
	}

	if metrics.Goals, err = a.store.ListGoals(ctx, userID); err != nil {
		return store.AIReport{}, err
	}

	records, err := a.store.Records(ctx, userID, 50)
	if err != nil {
		return store.AIReport{}, err
	}
	for _, record := range records {
		if record.AchievedOn >= metrics.PeriodStart && record.AchievedOn <= metrics.PeriodEnd {
			metrics.PersonalRecords = append(metrics.PersonalRecords, record)
		}
	}

	if trend := weightTrend(input); trend != nil {
		metrics.BodyWeight = trend
	}

	metrics.Missing = missingData(totals)

	encoded, err := json.MarshalIndent(metrics, "", "  ")
	if err != nil {
		return store.AIReport{}, fmt.Errorf("service: encode report metrics: %w", err)
	}

	narrative, source, providerName, modelName, genErr := a.narrateReport(ctx, userID, metrics, encoded)
	if genErr != nil {
		a.log.Warn("report narrative fell back to the template", "error", genErr)
	}

	report := store.AIReport{
		PeriodKind:      kind,
		PeriodStart:     start,
		PeriodEnd:       end,
		Status:          "succeeded",
		Metrics:         encoded,
		Narrative:       &narrative,
		NarrativeSource: &source,
		Provider:        providerName,
		Model:           modelName,
	}
	if genErr != nil && source == "template" {
		code := "narrative_fallback"
		report.ErrorCode = &code
	}
	// Saved even if the browser has gone away: the metrics and narrative cost real
	// time, and the report list should show them on the next load.
	return a.store.SaveAIReport(context.WithoutCancel(ctx), userID, report)
}

// narrateReport asks the model for prose, verifies every substantial number, and
// falls back to deterministic text. The template is never withheld: a report with
// verified numbers and plain wording beats no report.
func (a *AIService) narrateReport(ctx context.Context, userID string, metrics ReportMetrics, encoded []byte) (string, string, *string, *string, error) {
	template := templateNarrative(metrics)

	provider, settings, err := a.providerFor(ctx, userID)
	if err != nil {
		return template, "template", nil, nil, err
	}

	used, err := a.store.AITokensUsedToday(ctx, userID)
	if err != nil {
		return template, "template", nil, nil, err
	}
	if a.cfg.AIDailyTokenBudget > 0 && used >= a.cfg.AIDailyTokenBudget {
		return template, "template", nil, nil, ErrAIBudgetExceeded
	}

	system := `You write a short training report for one athlete, from a JSON metrics document and nothing else.

Rules:
- Use only numbers that appear literally in the JSON. Never compute a new number, never estimate.
- If a value is null or a list is empty, say that data is missing. Never treat null as zero.
- Four sections with these exact headings: Training, Endurance, Recovery, Next steps. One to three sentences each.
- No medical advice and no diagnosis.
- Never claim one metric caused another. Say "associated" if you must, and note that a short window proves nothing.
- Do not invent goals: only those in the JSON exist.
- Plain text with newlines. No markdown tables, no code blocks. Under 250 words.`

	prompt := "Metrics JSON:\n" + string(encoded) + "\n\nWrite the report now."

	// Detached from the request: a report is expensive and the athlete reloading

	// the page must not throw the generated text away.

	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.AITurnTimeout)
	defer cancel()

	res, err := provider.Chat(callCtx, ai.ChatRequest{
		System:      system,
		Messages:    []ai.Message{{Role: "user", Content: prompt}},
		MaxTokens:   settings.MaxOutputTokens,
		Temperature: 0.2,
		// A report is a one-shot request, but the provider still wants a stable
		// id, so the account is used.
		Session: "report-" + userID,
	})
	if err != nil {
		a.recordRun(ctx, userID, "", provider, settings, "failed", err, 0, ai.Usage{})
		return template, "template", nil, nil, a.mapProviderError(err)
	}

	providerName := provider.Name()
	modelName := res.Model
	usage := res.Usage
	a.recordRun(ctx, userID, "", provider, settings, "succeeded", nil, 0, usage)

	narrative := strings.TrimSpace(res.Content)
	if narrative == "" {
		return template, "template", &providerName, &modelName, errors.New("service: the model returned an empty narrative")
	}
	if bad := unverifiedNumbers(narrative, encoded); len(bad) > 0 {
		// One retry with an explicit correction, then the template. A report must
		// never ship a number the metrics do not contain.
		retryCtx, cancelRetry := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.AITurnTimeout)
		defer cancelRetry()

		retry, err := provider.Chat(retryCtx, ai.ChatRequest{
			System: system + "\n\nA previous attempt invented numbers. Every number must appear in the JSON verbatim.",
			Messages: []ai.Message{
				{Role: "user", Content: prompt},
				{Role: "assistant", Content: narrative},
				{Role: "user", Content: "These numbers are not in the metrics JSON: " + strings.Join(bad, ", ") + ". Rewrite the report using only numbers from the JSON."},
			},
			MaxTokens:   settings.MaxOutputTokens,
			Temperature: 0,
		})
		if err != nil {
			return template, "template", &providerName, &modelName, a.mapProviderError(err)
		}
		rewritten := strings.TrimSpace(retry.Content)
		if rewritten != "" && len(unverifiedNumbers(rewritten, encoded)) == 0 {
			return rewritten, "model", &providerName, &modelName, nil
		}
		return template, "template", &providerName, &modelName, fmt.Errorf("service: narrative kept numbers that are not in the metrics: %s", strings.Join(bad, ", "))
	}

	return narrative, "model", &providerName, &modelName, nil
}

// Reports lists stored reports.
func (a *AIService) Reports(ctx context.Context, userID string) ([]store.AIReport, error) {
	if !a.cfg.AIEnabled {
		return nil, ErrAIDisabled
	}
	return a.store.ListAIReports(ctx, userID, 30)
}

// Report loads one stored report.
func (a *AIService) Report(ctx context.Context, userID, id string) (store.AIReport, error) {
	if !a.cfg.AIEnabled {
		return store.AIReport{}, ErrAIDisabled
	}
	return a.store.GetAIReport(ctx, userID, id)
}

// ---------------------------------------------------------------- template

// templateNarrative is the deterministic fallback: same numbers, plainer words.
func templateNarrative(m ReportMetrics) string {
	var b strings.Builder
	t := m.Totals

	b.WriteString("Training\n")
	fmt.Fprintf(&b, "%d strength %s with %d working sets moved %.0f kg of volume between %s and %s.\n",
		t.StrengthSessions, plural(t.StrengthSessions, "session"), t.StrengthSets, m.Display.StrengthVolumeKg, m.PeriodStart, m.PeriodEnd)

	b.WriteString("\nEndurance\n")
	if t.RunningSessions == 0 {
		b.WriteString("No running was imported for this period.\n")
	} else {
		fmt.Fprintf(&b, "%d %s covered %.1f km in %.0f minutes.",
			t.RunningSessions, plural(t.RunningSessions, "run"), m.Display.RunningDistanceKm, m.Display.RunningDurationMinutes)
		if t.RunningPaceSPerKm != nil {
			fmt.Fprintf(&b, " Average pace was %s per km.", formatPaceSeconds(*t.RunningPaceSPerKm))
		}
		b.WriteString("\n")
	}

	b.WriteString("\nRecovery\n")
	if t.SleepNights == 0 && t.HRVNights == 0 {
		b.WriteString("No sleep or HRV data was recorded for this period.\n")
	} else {
		if t.SleepHoursAvg != nil {
			fmt.Fprintf(&b, "Sleep averaged %.1f hours across %d recorded %s. ",
				*t.SleepHoursAvg, t.SleepNights, plural(t.SleepNights, "night"))
		} else {
			b.WriteString("No sleep was recorded. ")
		}
		if t.HRVAvg != nil {
			fmt.Fprintf(&b, "HRV averaged %.1f ms across %d %s.",
				*t.HRVAvg, t.HRVNights, plural(t.HRVNights, "night"))
		} else {
			b.WriteString("No HRV was recorded.")
		}
		b.WriteString("\n")
	}

	b.WriteString("\nNext steps\n")
	if len(m.Missing) > 0 {
		fmt.Fprintf(&b, "Data still missing: %s. ", strings.Join(m.Missing, ", "))
	}
	if len(m.Goals) == 0 {
		b.WriteString("No goal is recorded, so this report cannot measure progress against one.")
	} else {
		goals := make([]string, 0, len(m.Goals))
		for _, goal := range m.Goals {
			goals = append(goals, goal.Title)
		}
		fmt.Fprintf(&b, "Recorded goals: %s.", strings.Join(goals, "; "))
	}
	b.WriteString(" These figures are descriptive. They do not show that one metric caused another.\n")
	return b.String()
}

func missingData(t analytics.Period) []string {
	missing := make([]string, 0, 4)
	if t.RunningSessions == 0 {
		missing = append(missing, "no running activities")
	}
	if t.StrengthSessions == 0 {
		missing = append(missing, "no completed strength sessions")
	}
	if t.SleepNights == 0 {
		missing = append(missing, "no sleep records")
	}
	if t.HRVNights == 0 {
		missing = append(missing, "no HRV records")
	}
	if t.WeightEntries == 0 {
		missing = append(missing, "no body-weight entries")
	}
	return missing
}

func weightTrend(in analytics.Input) *WeightTrend {
	if len(in.Weight) == 0 {
		return nil
	}
	var (
		first, last float64
		firstSet    bool
		entries     int
	)
	for _, row := range in.Weight {
		entries++
		if !firstSet {
			first = row.WeightKg
			firstSet = true
		}
		last = row.WeightKg
	}
	if entries == 0 {
		return nil
	}
	return &WeightTrend{
		StartKg:  round1(first),
		EndKg:    round1(last),
		ChangeKg: round1(last - first),
		Entries:  entries,
	}
}

// ---------------------------------------------------------------- verification

// numberPattern matches a number as it appears in prose: 81, 81.4, 1,200.5.
var numberPattern = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// unverifiedNumbers returns prose numbers that the metrics JSON cannot back up.
//
// Only "substantial" numbers are checked: a value with a decimal point or an
// absolute value of at least 100. Small integers are sentence furniture ("3
// sessions", "2 weeks") and checking them would reject every honest report. This
// is a heuristic that catches invented distances, volumes and durations; it is
// not a proof, and docs/ai.md says so.
func unverifiedNumbers(narrative string, metrics []byte) []string {
	allowed := allowedNumbers(metrics)

	var bad []string
	for _, match := range numberPattern.FindAllString(narrative, -1) {
		clean := strings.ReplaceAll(match, ",", "")
		value, err := strconv.ParseFloat(clean, 64)
		if err != nil {
			continue
		}
		if !substantial(value) {
			continue
		}
		if _, ok := allowed[clean]; ok {
			continue
		}
		if _, ok := allowed[strconv.FormatFloat(value, 'f', -1, 64)]; ok {
			continue
		}
		bad = append(bad, match)
	}
	return bad
}

func substantial(value float64) bool {
	return value != math.Trunc(value) || math.Abs(value) >= 100
}

func allowedNumbers(metrics []byte) map[string]struct{} {
	allowed := make(map[string]struct{}, 256)
	for _, match := range numberPattern.FindAll(metrics, -1) {
		clean := strings.ReplaceAll(string(match), ",", "")
		allowed[clean] = struct{}{}
		value, err := strconv.ParseFloat(clean, 64)
		if err != nil {
			continue
		}
		// Accept the same value written with fewer decimals: a model that writes
		// 81.4 for 81.40000000000001 is not inventing anything.
		allowed[strconv.FormatFloat(value, 'f', 0, 64)] = struct{}{}
		allowed[strconv.FormatFloat(value, 'f', 1, 64)] = struct{}{}
		allowed[strconv.FormatFloat(value, 'f', 2, 64)] = struct{}{}
	}
	return allowed
}

func plural(count int, word string) string {
	if count == 1 {
		return word
	}
	return word + "s"
}

func formatPaceSeconds(seconds float64) string {
	total := int(math.Round(seconds))
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}
