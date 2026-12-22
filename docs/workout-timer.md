# Workout timer, summary and share cards

| | |
|---|---|
| **Status** | Timer, summary and share cards implemented and verified 2026-10-29. Templates B and C of the spec are **not** built — see §6. |
| **Schema** | [`0009_workout_timer.sql`](../services/api/migrations/0009_workout_timer.sql), [`0010_exercise_muscles.sql`](../services/api/migrations/0010_exercise_muscles.sql) |
| **Backend** | [`store/workout_timer.go`](../services/api/internal/store/workout_timer.go), [`store/workout_stats.go`](../services/api/internal/store/workout_stats.go), [`httpapi/handlers_workout_timer.go`](../services/api/internal/httpapi/handlers_workout_timer.go) |
| **Frontend** | [`WorkoutSessionTimer.tsx`](../apps/web/src/features/workouts/WorkoutSessionTimer.tsx), [`summary/WorkoutSummaryPage.tsx`](../apps/web/src/features/summary/WorkoutSummaryPage.tsx), [`share/`](../apps/web/src/features/share) |

---

## 1. The client never owns the duration

The clock is a projection of database state, and only the database changes it:

```
in progress:  elapsed = accumulated_active_seconds + (now() - active_segment_started_at)
paused:       elapsed = accumulated_active_seconds
completed:    elapsed = duration_seconds
```

Consequences that are actually enforced:

- A refresh, a browser restart, a closed laptop or a background tab cannot lose or
  invent time, because nothing is counted client-side. The interval in
  `useSessionClock` only re-renders; every tick is recomputed from
  `elapsed_seconds + server_now`.
- Pause adds the finished segment to `accumulated_active_seconds` and clears the
  segment start in **one statement**, so two concurrent pauses cannot both add time.
- Finish freezes `duration_seconds` and `ended_at` in the same statement.
- `Workout.ServerNow` is returned with every read, so the client projects forward
  from the server's clock rather than comparing its own to a stored timestamp.

## 2. Lifecycle

```
in_progress ⇄ paused        (pause / resume)
in_progress, paused → completed   (finish)
in_progress, paused → discarded   (discard)
completed → in_progress     (only through an explicit edit, see §5)
```

- **Idempotent where it helps.** Pausing a paused session, resuming a live one, or
  finishing a finished one returns the session unchanged: a double click must not
  error and must not double-count. The frozen duration is returned, not recomputed.
- **Refused where it matters.** Pausing or resuming a completed session is `409
  invalid_transition`. A stale button cannot reopen a finished workout.
- **One live session per account**, enforced by a partial unique index
  (`workout_sessions_one_live`). A second start returns `409 workout_in_progress`,
  and the client offers to continue the existing one instead.
- `discarded` sessions are kept for the audit trail, excluded from the history list,
  from statistics, and from the calendar.

## 3. Endpoints

| Method | Path | Notes |
|---|---|---|
| `GET` | `/api/v1/workouts/active` | `{"workout": null}` when idle |
| `POST` | `/api/v1/workouts/{id}/pause` | stops the clock |
| `POST` | `/api/v1/workouts/{id}/resume` | starts a new segment |
| `POST` | `/api/v1/workouts/{id}/finish` | freezes duration, sets `completed` |
| `POST` | `/api/v1/workouts/{id}/discard` | sets `discarded`, stops counting |
| `GET` | `/api/v1/workouts/{id}/summary` | totals, muscle split, records |
| `GET` | `/api/v1/workouts/stats/monthly?month=YYYY-MM` | calendar + recap numbers |

All are scoped to the authenticated account and accept either a session cookie or a
personal access token. A token with the `read` scope can read the summary but not
pause, finish or discard.

## 4. Summary numbers, and what they exclude

| Number | Rule |
|---|---|
| Duration | Frozen `duration_seconds`; `null` for a session that predates the timer |
| Completed sets | Every set marked done, warm-ups included |
| Working sets | Set kinds `working`, `drop`, `amrap` |
| Reps | Sum of reps over **working sets only**, so it never contradicts volume |
| Volume | `SUM(weight × reps)` over working sets only |
| Muscle groups | Each exercise's `primary_muscles`, split evenly across them, weighted by volume |
| Personal records | Best estimated 1RM per exercise, matched to the session's date |

Bodyweight and timed exercises contribute sets and reps but no volume, because a
bodyweight set has no recorded load. That is a deliberate simplification: the spec
asked for an explicit rule rather than treating every set as a weighted set.

`primary_muscles` and `secondary_muscles` were added in migration `0010` and
backfilled for the 26 seeded exercises. A custom exercise with no mapping falls back
to its movement pattern, so the summary never shows an empty section.

## 5. Editing a finished session

`PUT /api/v1/workouts/{id}` still allows editing a past session, and the "Reopen"
button moves it back to `in_progress`. Both bump `version`; the editor sends that
version back, so a stale tab gets `409 version_conflict` rather than silently
overwriting. **Known gap:** editing the *sets* of a completed session does not
recompute `duration_seconds`, because the duration belongs to the timer, not to the
sets. The duration stays as recorded; only volume, sets and records are recomputed.

## 6. Share cards

Client-side canvas rendering, not a DOM screenshot:

- 3 templates: **workout summary**, **volume milestone**, **monthly recap**.
- 2 themes: dark performance, light minimal.
- 3 export sizes: story 1080×1920, square 1080×1080, landscape 1200×630.
- The preview *is* the export canvas scaled with CSS, so what is seen is what is
  written. `toBlob` produces a PNG at the full export size; the application is never
  captured, so navigation, buttons and editor chrome cannot leak into the image.
- Download works everywhere; `Share` uses the Web Share API when the browser can
  share files and falls back to a download with a notice when it cannot.
- **Privacy:** the name is opt-in (empty by default), the date and the statistics are
  individually toggleable, and nothing else is ever drawn — no email, no notes, no
  credentials.

**Not built from the spec:**

| Missing | Why |
|---|---|
| Template B — workout calendar | Needs a month grid renderer; the data exists (`/stats/monthly` returns the dates) |
| Template C — muscle activation | The spec forbids copying Hevy's artwork and FitOS has no licensed anatomical illustration, so the summary shows a labelled muscle split instead of a body diagram |
| Client-side image *tests* | The card logic is tested (`cards.test.ts` covers clock formatting, ratios, comparisons, wrapping); pixel snapshots in jsdom are not meaningful without a real canvas backend |

## 7. UX

- **Active workout banner** in the shell, on every page except the session editor:
  live timer, workout name, and a resume/continue action. It reappears after a
  reload or a new login because it reads `/workouts/active`.
- **Sticky timer** at the top of the session page on mobile, so it stays visible while
  sets are logged far down the page.
- **Unsaved changes:** a `beforeunload` guard warns while a session is live or paused.
  It is disabled once the session is completed or discarded, and while our own
  navigation after finishing is in flight. Closing the tab never discards a session.
- **Discard** asks for confirmation first.
- **History** rows show the duration and, for completed sessions, a link to the
  summary.

## 8. Acceptance evidence

| Requirement | Where |
|---|---|
| Start, pause, resume, finish through the API | `TestWorkoutLifecyclePauseResumeFinish` |
| Elapsed time advances while live and freezes while paused | same test |
| Repeated finish cannot double-count | same test |
| Invalid transitions are refused | same test (pause/resume a completed session) |
| One active session per account | `TestOnlyOneLiveWorkoutPerAccount` |
| Summary maths: volume, sets, reps, muscles, records | `TestWorkoutSummaryNumbers` |
| Monthly grouping counts sessions and days separately | `TestMonthlyStatsCountDaysAndSessionsSeparately` |
| Every timer route is scoped to its owner | `TestWorkoutTimerIsScopedToItsOwner` |
| Duration formatting, ratios, comparisons, wrapping | `cards.test.ts` |
| Browser: timer ticks, pause freezes, resume continues | verified in the browser against a live session (05:21 frozen, 05:22 after resume) |
| Browser: summary + share card + PNG download | verified: 09:08 duration, 1410 kg, 3 sets, 13 reps, Back Squat 132 kg e1RM, printed "Image downloaded." |
