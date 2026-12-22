# Analytics — formulas, time zone policy and provenance

| | |
|---|---|
| **Status** | Implemented in Phase 5. Every formula below is covered by a test in `services/api/internal/domain/analytics`. |
| **Endpoint** | `GET /api/v1/stats/analytics?weeks=12&months=6` |
| **Code** | [`analytics.go`](../services/api/internal/domain/analytics/analytics.go) (pure), [`analytics.go`](../services/api/internal/store/analytics.go) (SQL), [`DashboardPage.tsx`](../apps/web/src/features/dashboard/DashboardPage.tsx) (UI) |
| **Fixture** | [`synthetic_history.json`](../services/api/internal/domain/analytics/testdata/synthetic_history.json) — synthetic only, never real user data |

This is the single place where a dashboard number is defined. If a figure is not
described here, the UI must not show it.

---

## 1. The one time zone rule

> **Every daily and weekly bucket is keyed on a calendar date in the athlete's own
> IANA zone.**

There is exactly one function that decides which day an instant belongs to:

```go
// analytics.LocalDate converts an instant to the calendar date observed by loc.
func LocalDate(instant time.Time, loc *time.Location) string
```

Rules:

1. Instants are stored in UTC. Nothing is stored in local time.
2. A record's **local date** is derived once, at write time (`local_date`), and stored
   next to the instant. Analytics read the stored date, so re-running a report never
   reinterprets history under a changed zone.
3. Where a source provides its own local date (Garmin's `startTimeLocal`), that value
   wins and `local_date_source` records that it did. Otherwise FitOS derives the date
   from the UTC instant using the athlete's zone and records `calculated`.
4. Week boundaries come from `user_settings.week_starts_on` (0 = Sunday … 6 = Saturday,
   default 1 = Monday). An unrecognised value falls back to Monday rather than failing.
5. Month boundaries are the 1st in the athlete's zone.
6. `user_settings.timezone` defaults to `UTC` at registration and is **not** guessed
   from a request header. An athlete who never sets it gets UTC day boundaries — the
   dashboard still labels its window with real dates, but "today" and the partial-week
   day count will be off for them. Set it in Settings.

Worked examples (both tested):

| Instants (UTC) | Zone | Local date |
|---|---|---|
| `2026-10-26T16:59:00Z` | `Asia/Jakarta` (+7) | `2026-10-26` (23:59) |
| `2026-10-26T17:01:00Z` | `Asia/Jakarta` (+7) | `2026-10-27` (00:01) |
| `2026-10-26T18:15:00Z` | `Asia/Kathmandu` (+5:45) | `2026-10-27` (00:00) |

A run that starts at 23:59 local and ends after midnight contributes its whole
distance to the **start** date. Splitting an activity across two days would invent a
second activity and a second average heart rate.

## 2. Running classification

Garmin's OpenAPI document does **not** enumerate the possible `activityType.typeKey`
values. FitOS therefore owns the list (`analytics.ClassifyType`) and documents it
rather than pretending it is Garmin's:

`running`, `trail_running`, `treadmill_running`, `indoor_running`, `track_running`,
`virtual_run`, `street_running`, `ultra_run`.

Consequence: an activity Garmin calls something else (for example `obstacle_run`) is
imported and stored, but is not counted as running. Widening the list is a one-line
change in one place.

## 3. Formulas

Notation: a *window* is one week or one month bucket. `n` is the number of records in
the window. `null` always means **not measured**, never zero.

### 3.1 Strength

| Metric | Formula | Notes |
|---|---|---|
| Working volume (`strength_volume_kg`) | `Σ (effective_load_kg × reps)` over sets of kind `working`, `drop`, `amrap` | Warm-up sets and timed sets are excluded; a timed set has no load × reps. Bodyweight sets contribute only their added external load. |
| Working sets (`strength_sets`) | count of sets of kind `working`, `drop`, `amrap` | |
| Strength sessions (`strength_sessions`) | count of `workout_sessions` with `status = 'completed'` whose `local_date` falls in the window | A planned but unfinished session never counts. |
| Estimated 1RM | Epley: `load × (1 + reps / 30)`, clamped to `load × 1.4` above 12 reps | Defined in `domain/training`. Above ~12 reps Epley diverges sharply, so the clamp is documented and applied rather than silently trusted. |

Volume and 1RM are computed from the sets on read, not cached on the session row,
which is why editing a past workout immediately corrects every aggregate. The stored
`workout_sessions.volume_kg` is a convenience copy for list rendering and is rewritten
in the same transaction as the sets.

### 3.2 Running

| Metric | Formula | Source |
|---|---|---|
| Distance | `Σ distance_m` of running activities in the window | Garmin (`garmin_activities.distance_m`) |
| Duration | `Σ duration_s` — the source's **timer** duration, not elapsed time | Garmin |
| Sessions | count of running activities | Garmin |
| Elevation | `Σ elevation_gain_m` | Garmin |
| Pace | `Σ duration_s ÷ Σ distance_m`, expressed as seconds per km | **Calculated by FitOS** |
| Average HR | duration-weighted mean of the per-activity `avg_hr`: `Σ(hrᵢ × durationᵢ) ÷ Σ durationᵢ` over activities that report HR | Garmin values, FitOS aggregation |

Pace is `null` when the window's total distance is **below 500 m**: dividing by a
walk to the corner shop produces a number that looks like precision and is not.
`running_hr_sessions` reports how many activities contributed to the HR mean, so a
mean of one run is visibly a mean of one run.

### 3.3 Recovery and body composition

| Metric | Formula | Notes |
|---|---|---|
| Sleep (`sleep_hours_avg`) | `mean(total_s) ÷ 3600` over **measured** nights in the window | A missing night is skipped, never counted as 0 h. `sleep_nights` states `n`. |
| HRV (`hrv_avg`) | `mean(last_night_avg)` over measured nights | Garmin's own nightly value; FitOS does not recompute HRV. |
| Body weight (`weight_kg_avg`) | `mean of per-date means` | Several weigh-ins on one day collapse to one daily value first, so a day with three entries does not outweigh a day with one. `weight_entries` counts **days**, not rows. |

### 3.4 Consistency

| Metric | Formula |
|---|---|
| Active days | count of **distinct** local dates in the window carrying a completed strength session **or** an imported activity |
| Partial window | `partial = true` when the window is not fully elapsed or extends past the requested range; `days_covered` / `days_total` quantify it |

Two sessions on one day are one active day. A partial week (say Tuesday-to-date) is
flagged so "3 active days" is never read as "3 of 7" when only 2 days have happened.

### 3.5 Dense buckets

`weeks` and `months` always contain **every** bucket in the requested range, including
empty ones. A missing week is therefore an empty bucket with zeros and `partial` set,
not a gap in the array — which means the chart's x-axis never silently skips a week.

## 4. Provenance: what is Garmin's and what is ours

Every payload carries a `sources` map. The UI renders it as a badge on each card.

| Family | Label | Meaning |
|---|---|---|
| `running_distance`, `running_duration`, `running_elevation` | `garmin` | The number a Garmin device measured. |
| `running_avg_hr` | `garmin` | Per-activity averages from Garmin; the window mean is FitOS's. |
| `running_pace` | `calculated` | Never shown as a Garmin metric. |
| `strength_volume` | `calculated` | FitOS derives it from logged sets. |
| `strength_sets` | `local` | FitOS's own log. |
| `sleep`, `hrv` | `garmin` | Passed through unchanged apart from the mean. |
| `weight` | `mixed` | Manual entries and Garmin weigh-ins share the table. |
| `active_days` | `calculated` | FitOS's own definition (§3.4). |

A locally estimated value is never labelled as an official Garmin metric, in the UI or
in the API.

## 5. Missing data

* A metric that was not measured is `null`, and the chart draws a gap. Zero is drawn
  as zero (an empty bar), because "I did not run" and "Garmin had no data" are
  different facts.
* A window with no data at all renders the card's empty state, not a flat line at 0.
* Partial windows are labelled with the day count; the UI shows a `Partial` pill.
* If one Garmin resource fails to sync, the health resources that succeeded are still
  stored, so a sleep chart is never blanked by an HRV outage.
* FitOS averages the nights Garmin reports. If the device records a very short sleep
  interval (a nap, or a summary synced mid-night), that night is included, and the
  weekly mean drops accordingly. This is faithful, not clever: filtering "implausible"
  nights would be FitOS inventing a rule the source does not state. The per-week night
  count beside the figure is what makes such an outlier visible.

## 6. Correlation is not causation

The dashboard shows trends, not conclusions. It reports that two series moved in the
same window; it does not claim that sleep caused volume, or that pace improved
*because* of anything. Any future "insight" feature must state effect size, sample
size and the obvious confounders, or it must not ship. No such feature exists yet.

## 7. Caching: deliberately none

Aggregates are **not** cached. Reasons, in order:

1. Invalidation would have to cover workout edits, session deletes, body-weight edits,
   every Garmin upsert, and a time zone change in settings. Missing one produces a
   wrong number with no error.
2. The read is a small number of indexed range scans over one user's rows. Measured on
   the development database with 12 weeks of data it is a few milliseconds.
3. There is no evidence yet that the read is hot enough to need it.

If profiling later shows a real cost, the safe shape is a per-user materialised
summary with an explicit `updated_at` watermark per source table, invalidated by
writes — not a time-based TTL. That work is not done.

## 8. Known limitations

* **Weekly and monthly buckets only.** No daily series is exposed yet, so a "last 14
  nights of sleep" chart is not possible without an API change. Daily granularity is
  the natural next addition.
* **No strength-per-muscle-group or per-routine aggregation.** Volume is per window,
  not per exercise split.
* **Running classification is FitOS's list** (§2), not a Garmin contract.
* **No time-in-zone, training load or TSS aggregation.** TSS is imported and stored per
  activity but is not part of the snapshot, because it is a Garmin (or device) figure
  whose exact formula FitOS does not own.
* **`WeekPoint.sessions` in `/stats/consistency` remains strength-only** for backwards
  compatibility with the Phase 3 payload. The `running_sessions` field is additive.

## 9. Acceptance evidence

| Requirement | Where it is proven |
|---|---|
| Formulas documented | This file, §3 |
| Consistent time zone policy | §1; `TestLocalDateUsesTheAthletesZone`, `TestLocalDateHandlesQuarterHourOffsets` |
| Missing data and partial weeks | §5; `TestBucketsAreDense`, `TestMissingNightIsSkippedNotZeroed`, `TestPartialFlagIsSet` |
| Source vs. calculated distinction | §4; `TestStatsAnalyticsReturnsTheSourcesMap` |
| No causal claims | §6 |
| No unreliable caching | §7 |
| Dates, time zones, missing data, aggregation tested | `analytics_test.go`, `fixtures_test.go` |
| Weekly/monthly totals match the source records | `TestAnalyticsMatchSeededSourceRecords` (fixture seeded into Postgres, read back through the endpoint) |
| Loading, empty and error states per chart | `ChartCard` in `DashboardPage.tsx` |
| Dashboard numbers from persisted data | No hardcoded metrics; every card reads `/stats/analytics` |
| Historical edits and repeated syncs | `TestEditingAHistoricalWorkoutChangesTheAnalytics`, `TestRepeatedGarminSyncDoesNotChangeTheAnalytics` |
