# Garmin Connect Personal API — verified integration record

| | |
|---|---|
| **Status** | Verified 2026-10-27 against the official sources listed below. |
| **Rule** | Nothing in this document is inferred. Where Garmin does not document something, it says so and the implementation avoids depending on it. |
| **Sources** | [Swagger specification](https://developer.garmin.com/gc-developer-program/personal/swagger-docs/) (OpenAPI 3.0.1, embedded in the page bundle, extracted and parsed) · [Personal API FAQ](https://developer.garmin.com/gc-developer-program/personal/personal-faq/) |
| **Spec size** | 26 paths, 0 `securitySchemes` declared, 2 servers |

---

## 1. What the specification actually contains

```
servers: https://personal.connectapi.garmin.com   (and a .cn host)
tags:    Activity, Health, Women's Health, User Profile
paths:   26
```

**No `components.securitySchemes` and no global `security` block.** The spec therefore does **not** describe how to authenticate. Authentication is documented only in the FAQ (§2). This is the single most important limitation: an OpenAPI-driven client generator would produce an unauthenticated client.

## 2. Authentication (FAQ, not the spec)

| Fact | Value |
|---|---|
| Key creation | `connect.garmin.com/app/settings/personalApiToken`, shown **once** |
| Key lifetime | 30 / 90 / 180 / 365 days, chosen at creation |
| Token endpoint | `POST https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token` |
| Token request header | `Authorization: ApiKey <personal-api-key>` |
| Token lifetime | 24 hours, or until the key expires, whichever is first |
| Refresh tokens | **Not supported.** Obtain a new token with the same call. |
| Intended use | "individual Garmin users … their own data", "not intended for commercial applications serving multiple end users" |

**Undocumented in the OpenAPI document, but documented elsewhere:** the token
response body. The FAQ says only "the API will return an access token"; the
endpoint is absent from the OpenAPI document. Garmin's **reference client**
(`github.com/garmin/connect-personal-api-python`, linked from the FAQ) is the
authoritative description:

```python
response = self._session.post(
    url,
    headers={"Accept": "*/*", "Authorization": f"ApiKey {key}"},
    timeout=self.timeout,
)
access_token = response.text.strip()
token = BearerToken(access_token=access_token, expires_at=_jwt_expiration(access_token))
```

So, verified:

| Fact | Value |
|---|---|
| Request `Accept` | `*/*`. **`application/json` makes the gateway answer `406 Not Acceptable`**, because the response has no JSON representation. |
| Response body | The **bearer token itself**, as text — a JWT, not a JSON envelope. |
| Expiry | The JWT `exp` claim. The FAQ's 24 hours is the fallback when it is absent. |
| Refresh window | Garmin's client re-exchanges one hour before expiry. FitOS matches. |

*Implementation consequence:* FitOS sends `Accept: */*` on this call only (data
calls keep `Accept: application/json`, as the reference client does), reads the
body as text, takes the expiry from the JWT `exp`, and keeps a JSON-envelope
branch as a defensive fallback. A body that is neither a JWT-shaped token nor a
JSON envelope with a token field is rejected — an HTML error page must never be
stored as a credential.

## 3. Endpoints in scope

Every path below is copied from the extracted specification. Parameter names, defaults and types are the spec's.

| Resource | Method and path | Parameters (spec) | 200 response |
|---|---|---|---|
| Activities | `GET /activitylist-service/activities/search/activities` | `start` (int32, default 0), `limit` (int32, default 99), `startDate` (date), `endDate` (date), `activityType`, `sortBy`, `sortOrder` (default `desc`), `excludeChildren` (default true) | `array<SummarizedActivityDTO>` |
| Activity detail | `GET /activity-service/activity/{activityId}` | `activityId` (int64, path, required) | `ActivitySummaryDTO` |
| Daily summary | `GET /usersummary-service/usersummary/daily` | `calendarDate` (date, query) | `UserDailySummaryDto` |
| Sleep, one day | `GET /sleep-service/sleep/dailySleep` | `date` (date, query) | `DailySleepDTO` |
| Sleep, range | `GET /sleep-service/sleep/dailySleepSummariesByDate` | `startDate`, `endDate` (date) | `array<DailySleepDTO>` |
| HRV, range | `GET /hrv-service/hrv/daily/{fromDate}/{toDate}` | `fromDate`, `toDate` (date, path) | `HrvDailySummaryDTO` |
| Weight, range | `GET /weight-service/weight/range/{startDate}/{endDate}` | `startDate`, `endDate` (date, path), `includeAll` (bool, default false) | `WeightRangeDTO` |

**Undocumented limit, measured 2026-10-29** against the live API with a real
Personal API key (see §4 for method):

| Probe | Result |
|---|---|
| Sleep range, 31 days | `200` |
| Sleep range, 32 days | `200` |
| Sleep range, 35, 40, 44, 45 and 90 days | `400`, body `{}` — no explanation |
| HRV range, 90 days | `200` |
| Weight range, 90 days | `200` |
| Sleep single day, `?date=YYYY-MM-DD` | `200` |
| Sleep single day, `?calendarDate=` or `?sleepDate=` | `400`, body `{}` |

Consequences in the implementation:

- `SleepRange` splits any window into chunks of **31 days** (`maxSleepRangeDays`),
  because the specification states no limit and a backfill passes 90.
- If a chunk is still refused with a `400`, the documented single-day resource is
  used per date instead of dropping the window.
- `SleepForDate` sends `date`, the only parameter value that works.

Available but **not used** (documented for completeness): body-battery daily reports, SpO2 acclimation, daily heart rate, hydration/steps/stress range statistics, heart-rate zones, user profile settings, FIT download, menstrual cycle, nutrition, fitness age, weight goal.

**Why body battery is not called:** `UserDailySummaryDto` already carries `bodyBatteryChargedValue`, `bodyBatteryDrainedValue`, `bodyBatteryHighestValue`, `bodyBatteryLowestValue` and `bodyBatteryMostRecentValue` for the day. A second call would add no information.

## 4. Response schemas used

Field names are exactly as they appear in `components.schemas`.

### 4.1 `SummarizedActivityDTO` (activity list item — the primary source)

Identity and time: `activityId` (int64), `activityName`, `startTimeLocal` (**string, no format**), `startTimeGMT` (**string, no format**), `beginTimestamp` (int64), `activityType.typeKey`, `eventType.typeKey`.

Metrics: `distance`, `duration`, `elapsedDuration`, `movingDuration`, `elevationGain`, `elevationLoss`, `averageSpeed`, `maxSpeed`, `calories`, `bmrCalories`, `averageHR`, `maxHR`, `steps`, `avgPower`, `maxPower`, `normPower`, `aerobicTrainingEffect`, `anaerobicTrainingEffect`, `trainingStressScore`, `intensityFactor`, `vO2MaxValue`, `avgVerticalOscillation`, `avgGroundContactTime`, `avgStrideLength`, `averageRunningCadenceInStepsPerMinute`, `maxRunningCadenceInStepsPerMinute`, `averageBikingCadenceInRevPerMinute`, `minTemperature`, `maxTemperature`, `hasPolyline`, `bodyBatteryImpact` (via `summarizedExerciseSets` only for strength).

> `startTimeLocal` and `startTimeGMT` are declared as plain strings with **no** `format: date-time`, so their textual shape is not guaranteed by the spec. FitOS tries RFC 3339 first, then Garmin's `"2024-05-01 07:12:33"` local form, and keeps `beginTimestamp` (epoch millis) as the authoritative instant.

### 4.2 `ActivitySummaryDTO` (detail)

`activityId`, `activityName`, `description`, `activityTypeDTO.typeKey`, `eventTypeDTO.typeKey`, `locationName`, `metadataDTO.lapCount`, `metadataDTO.manufacturer`, `splitSummaries[]` → `SplitSummaryDTO`.

`SplitSummaryDTO`: `startTimeGMT`, `distance`, `duration`, `movingDuration`, `elapsedDuration`, `elevationGain`, `calories`, `averageHR`, `maxHR`, `averageRunCadence`, `averagePower`, `normalizedPower`, `totalWork`.

**No per-second streams.** There is no endpoint in the 26 that returns time-series samples; the only route to raw streams is the FIT file (§7).

### 4.3 `UserDailySummaryDto` (daily health)

`calendarDate`, `totalSteps`, `dailyStepGoal`, `totalDistanceMeters`, `totalKilocalories`, `activeKilocalories`, `bmrKilocalories`, `restingHeartRate`, `minHeartRate`, `maxHeartRate`, `lastSevenDaysAvgRestingHeartRate`, `averageStressLevel`, `maxStressLevel`, `restStressDuration`, `activityStressDuration`, `lowStressDuration`, `mediumStressDuration`, `highStressDuration`, `bodyBatteryChargedValue`, `bodyBatteryDrainedValue`, `bodyBatteryHighestValue`, `bodyBatteryLowestValue`, `bodyBatteryMostRecentValue`, `bodyBatteryAtWakeTime`, `averageSpo2`, `lowestSpo2`, `latestSpo2`, `avgWakingRespirationValue`, `highestRespirationValue`, `lowestRespirationValue`, `moderateIntensityMinutes`, `vigorousIntensityMinutes`, `floorsAscended`, `hydrationValueInML`, `hydrationGoalInML`, `stressQualifier`.

> **95 properties, most nullable in practice.** A day with no watch wear returns the date with almost everything `null`. FitOS stores `null`, never `0`, so "not measured" and "measured zero" stay distinguishable.

> **Live payloads are looser than the schema.** Two deviations have been observed
> against the real endpoint, both of which discarded a whole resource when the
> types were taken literally:
>
> | Observed | Date | Consequence |
> |---|---|---|
> | a value declared `integer` arrived as a decimal | 2026-10-27 | the day was lost: `response did not match the documented schema` |
> | `sleepStartTimestampGMT`, declared `string`, arrived as **epoch millis** | 2026-10-29 | the entire sleep resource was lost |
>
> FitOS therefore decodes **every scalar leniently**:
>
> | Type | Accepts |
> |---|---|
> | `garmin.Number` | number, quoted number, `null`; unparseable → "not measured" |
> | `garmin.Text` | string, or a number/boolean kept verbatim (a date like `20261029` stays readable) |
> | `garmin.Timestamp` | ISO-ish string **or** epoch seconds/millis; values outside 2000–2100 are rejected |
>
> The declared type is treated as a hint, which is what it turned out to be. Only
> a *structural* mismatch (an object where an array was declared) still fails,
> because that genuinely means the endpoint changed — and the error now names the
> offending field.
>
> **Independence matters as much as leniency.** The first live run lost sleep,
> HRV and weight because the daily-summary loop aborted on its first bad day.
> The four health resources now run independently: a failure in one costs only
> that resource, and a bad day is recorded (`days_failed`) while the rest of the
> window still lands.

### 4.4 `DailySleepDTO`

`calendarDate`, `sleepTimeSeconds`, `napTimeSeconds`, `sleepStartTimestampGMT`, `sleepStartTimestampLocal`, `sleepEndTimestampGMT`, `deepSleepSeconds`, `lightSleepSeconds`, `remSleepSeconds`, `awakeSleepSeconds`, `awakeCount`, `avgHeartRate`, `averageSpO2Value`, `lowestSpO2Value`, `averageRespirationValue`, `avgSleepStress`, `sleepScoreFeedback`, `sleepScoreInsight`, `sleepScores` (**`object` — untyped**).

> **Limitation:** the sleep *score* has no typed schema (`sleepScores` is `object`, no properties declared). FitOS does not read it. The stage durations, which are typed, are stored.
>
> **Limitation:** there is no hypnogram endpoint. Stage *totals* are available; the minute-by-minute timeline is not.

### 4.5 `HrvDailySummaryDTO`

`{ hrvSummaries: HrvSummaryDTO[], userProfilePk }`.

`HrvSummaryDTO`: `calendarDate`, `weeklyAvg`, `lastNightAvg`, `lastNight5MinHigh`, `status`, `feedbackPhrase`, `baseline.lowUpper`, `baseline.balancedLow`, `baseline.balancedUpper`, `baseline.markerValue`.

### 4.6 `WeightRangeDTO`

`dailyWeightSummaries[]` → `DailyWeightSummary`: `summaryDate`, `numOfWeightEntries`, `minWeight`, `maxWeight`, `latestWeight` (**type not declared — object**), `allWeightMetrics[]` → `DateWeightDTO`.

> **Limitation:** `latestWeight` is untyped in the spec. FitOS reads the typed `allWeightMetrics` entries when present and falls back to `minWeight`/`maxWeight` only if they are identical; it never guesses a unit. Weight values are grams on this scale, which is **not** stated in the specification — see §8.

## 5. Ranges, paging and rate limits

| Question | What Garmin documents |
|---|---|
| Maximum page size for the activity list | **Not documented.** Only `default=99`. FitOS requests 50 and pages until a short page. |
| Maximum `startDate`→`endDate` span | **Not documented for any endpoint.** |
| Rate limits / quota | **Not documented anywhere in the FAQ or spec.** |
| Historical depth | **Not documented.** The FAQ does not state how far back data is available. |

**Consequences, made explicit rather than assumed:**

- FitOS pages activities in windows of **28 days** and caps a single sync at **20 pages**, so an unbounded backlog cannot spin forever.
- Backfill is a **separate, explicit, bounded job** (default 90 days, hard maximum 365), run only on request.
- Because no rate limit is published, the client enforces its own: one in-flight request per connection, 250 ms minimum spacing, exponential backoff on `429`/`5xx`, and a circuit breaker after repeated failures. `Retry-After` is honoured when present.
- Every historical figure FitOS shows from Garmin is labelled with its source date; nothing is extrapolated.

## 6. Authentication and error behaviour

| Status | Meaning | Client behaviour |
|---|---|---|
| `400` on the **token** endpoint | The key is not acceptable (Garmin uses 400 here, not 401) | Treated as an authentication failure: the connection is parked and the athlete is told to replace the key |
| `401` | Token invalid/expired, or key revoked | Re-exchange the key **once**. If still `401`, mark the connection `needs_rekey`, stop the run, keep all stored data. |
| `403` | Key lacks access to this resource | Permanent for that resource; recorded per-resource, run continues with others. |
| `429` | Rate limited | Retry with `Retry-After` or exponential backoff; run continues. |
| `5xx` / network | Temporary | Retry with backoff; after N attempts, record `temporary_failure` and resume from the last checkpoint. |
| `4xx` other | Permanent | Record and skip that resource; do not retry the same request. |
| `200` with an unparseable shape | Upstream change or a FitOS bug | Recorded as `unsupported_response`; the rest of the run continues. **Not** retried — an identical request fails identically. |

**Retry policy in the queue:** a run that ended `partial` because of a
*temporary* failure returns an error to the worker, so the job is retried with
backoff (30 s, 2 min, 10 min). A run that ended `partial` because of a shape
mismatch or a permanent refusal returns success — retrying would just repeat it,
and the next scheduled sync will pick it up anyway.

The distinction matters for the UI: `needs_rekey` requires the athlete, `temporary_failure` does not.

## 7. FIT files — deliberately out of scope

`GET /download-service/files/activity/{activityId}` exists and returns a file, but the spec does **not** declare its media type or schema (`200 -> ?`). FIT parsing would add a binary format, a parser dependency, and a licensing question, for data FitOS does not yet display.

**Decision: no FIT support in this phase.** Documented, not forgotten.

## 8. Known measurement caveats

- **Weight units.** The spec does not state units for `WeightRangeDTO`. Garmin's web payloads use grams; FitOS divides by 1000 and **clamps to a plausible human range (20–400 kg)**. A value outside that range is rejected and logged rather than stored, so a unit change upstream cannot silently write nonsense.
- **`startTimeLocal` is a string without a format.** It is parsed leniently and is never used to compute an instant; `startTimeGMT`/`beginTimestamp` are.
- **Local activity date.** Garmin supplies no explicit local date. FitOS derives it from `startTimeLocal` when parseable, otherwise from `startTimeGMT` in the connection's configured time zone, and records which was used.
- **Strength activities carry no sets.** `SummarizedActivityDTO` has `summarizedExerciseSets` only for some sports and the spec gives no rep/load detail. FitOS never fabricates sets from an activity.

## 9. Compliance position

The FAQ states the Personal API is for an individual's own data and is not intended for commercial multi-user service. FitOS therefore:

- ships with `GARMIN_ENABLED=false`;
- requires `GARMIN_ALLOW_MULTI_USER=true` before a non-owner account may connect;
- stores the key encrypted and never returns it to a browser;
- keeps raw payload retention **disabled** by default (`GARMIN_RAW_RETENTION_DAYS=0`), pending the terms review in [decisions.md](./decisions.md) D4;
- records every sync in an audit table.

**Still open:** the Garmin Terms and Conditions are only visible inside an authenticated Garmin account. `docs/garmin-terms-review.md` remains a release blocker ([licensing.md](./licensing.md) L-04).
