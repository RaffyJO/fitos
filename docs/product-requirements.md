# Product Requirements — FitOS

| | |
|---|---|
| **Working name** | FitOS (placeholder — see [licensing.md](./licensing.md) §7 before any public release) |
| **Status** | Draft for review. Phase 1 deliverable. **Not production-ready and not claiming to be.** |
| **Owner** | Project author (single operator, self-hosted) |
| **Related** | [repository-audit.md](./repository-audit.md) · [architecture.md](./architecture.md) · [data-model.md](./data-model.md) · [security.md](./security.md) · [licensing.md](./licensing.md) · [implementation-plan.md](./implementation-plan.md) |

---

## 1. Vision

> **One training record that spans the barbell and the watch — with numbers computed deterministically, and prose generated around them.**

Most self-hosted fitness tools are either a gym log that ignores your watch, or a dashboard that reads your watch and ignores your training. FitOS is the join: a strength log, a Garmin-sourced endurance and recovery record, and an AI layer that is only allowed to *narrate* numbers FitOS itself computed.

Three commitments define the product:

1. **The athlete owns the data.** Self-hosted, exportable to plain JSON/CSV, no third-party account required except the Garmin key the athlete creates themselves.
2. **Numbers are computed, words are generated.** Every figure in an AI report comes from a deterministic Go query. The model may explain, contextualise, and prioritise — never calculate.
3. **Nothing the AI proposes becomes training until a human approves it.** Proposals are drafts with an explicit diff and an accept/reject control.

---

## 2. Users and jobs

### 2.1 Primary persona — "The lifter who also runs"

| Attribute | Value |
|---|---|
| Who | One person, 25–45, trains 3–5×/week with barbells and runs 2–3×/week |
| Devices | Android/iPhone with a Garmin watch (Forerunner/Fenix class), a laptop for review |
| Technical comfort | Can run `docker compose up` on a VPS and paste an API key |
| Pain today | Training log in one app, runs and sleep in Garmin Connect, a spreadsheet for "am I overtraining?", and no single place to ask "why do my squats feel heavy this week?" |
| Success | Opens FitOS on the gym floor, logs a session in under 40 seconds per exercise; opens it Sunday evening and gets a weekly review he trusts because he can click any number and see the query behind it |

### 2.2 Secondary personas

**The operator.** The same person wearing an admin hat: deploys, upgrades, backs up, invites or removes members, and revokes a member's Garmin or AI credentials without touching a database.

**The second account.** A partner, flatmate, or training friend on the same instance. They register by invitation (the default), keep their own training, health data, and AI conversations, and connect their own Garmin account. They must never be able to observe anything belonging to another account — not by URL guessing, not by API call, not via export.

**Multi-user is a Phase 0 decision, not an afterthought** ([decisions.md](./decisions.md) D1). Every user-owned table carries `user_id`, and every query is authorised from the session rather than from a request parameter.

### 2.3 Explicitly out of scope for v1

- Multi-tenant SaaS, organisations, team hierarchies, coach-with-client dashboards, social feeds, leaderboards, billing. Multiple *people* on one self-hosted instance are supported (D1); there is no tenancy model above them, no admin-of-admins, and no public directory of users.
- Public sharing of training data.
- Nutrition logging (Garmin exposes it; FitOS will not compete with it in v1).
- Native mobile apps, watch apps, widget complications.
- Injury diagnosis, medical advice, or anything resembling a clinical recommendation.

### 2.4 Jobs to be done

| # | Job | Current workaround | FitOS answer |
|---|---|---|---|
| J1 | "Tell me what to do today." | Mental plan, notes app | Today screen resolves the plan (weekly or rotation), shows the session with last-time loads |
| J2 | "Log this set before I forget it." | Notes, memory | Set Ledger: keyboard-first, one row per set |
| J3 | "Am I getting stronger?" | Compare notes by hand | e1RM trend per exercise, PR events, volume by week |
| J4 | "How is running affecting lifting, and vice versa?" | Nothing | Combined load model + per-discipline breakdown on one timeline |
| J5 | "Am I recovered?" | Garmin Connect sleep/HRV/Body Battery, interpreted manually | Readiness Ribbon with an explicit, documented composite and its inputs |
| J6 | "What happened this week?" | Nothing structured | Weekly report: computed metrics + generated narrative, archived |
| J7 | "What should next week look like?" | Guesswork | Plan proposal with per-exercise diff, accepted or rejected |
| J8 | "Ask a question about my own data." | Read numbers off several screens | Grounded chat with citations that link to the underlying data |
| J9 | "Get my data out." | Nothing | JSON + CSV export of everything, one click |

---

## 3. Scope

### 3.1 In scope for v1 (GA)

| Epic | Contents |
|---|---|
| **E1 Identity & access** | Multi-user registration (open / invite / closed), first user bootstraps as `owner`, Argon2id passwords, server-side sessions, logout-everywhere, optional TOTP, per-user settings, audit log, owner-only member management, export/delete-my-data |
| **E2 Exercise catalogue** | Curated seed library, search/filter, custom exercises, muscle and equipment taxonomy |
| **E3 Routines & scheduling** | Routine builder, weekly plan, rotation mode, per-date overrides, deload flag |
| **E4 Session logging** | Guided session, set types, rest timer, prefill from history, PR detection as you log, resume after interruption |
| **E5 History & correction** | Browse/filter history, edit a past session, recompute derived values, move a session's date |
| **E6 Progress analytics** | e1RM curves, volume by muscle group and week, PR ledger, bodyweight trend |
| **E7 Garmin ingestion** | Key storage, token exchange, scheduled pull sync, raw payload retention, backfill, per-source health |
| **E8 Endurance analytics** | Activity list and detail, pace/HR/zone distribution, weekly distance and time, load contribution |
| **E9 Recovery analytics** | Sleep, HRV, Body Battery, stress, SpO₂, resting HR, readiness composite |
| **E10 AI chat** | Grounded Q&A over the athlete's own data via a fixed read-only tool surface |
| **E11 Weekly report** | Scheduled, deterministic metrics + generated narrative, archived, exportable |
| **E12 Plan proposals** | AI-drafted next week as a reviewable diff; accept → materialise routine |
| **E13 Data ownership** | Full JSON export, CSV per entity, import from FitOS JSON (and a documented CSV shape) |

### 3.2 Non-goals for v1 (explicit)

Training readiness/training status *as Garmin reports them* (Garmin's Personal API does not expose them — see [repository-audit.md](./repository-audit.md) §10.5), race predictions, body-composition scanning, gear tracking, social features, Apple Health/Health Connect import, Strava, native apps, offline-first multi-device merge, i18n beyond English, dark/light beyond the two shipped themes.

### 3.3 Deferred (v2+)

Strava import, FIT upload from arbitrary devices, program templates marketplace, coach/client roles, TOTP-less passkeys (WebAuthn), multi-language, per-exercise progression rule editor UI (v1 ships three fixed rules), push notifications for rest timer.

---

## 4. Feature matrix

`●` present in the reference · `◐` partial · `○` absent. "Verified" refers to the audit; see [repository-audit.md](./repository-audit.md) §2.

| Capability | openGym (verified) | FitOS v1 | Phase | FitOS differentiator |
|---|---|---|---|---|
| Exercise library with search/filter | ● 6,554 entries, own + licensed media | ● curated ~250 originally-written entries | 2 | No third-party media; own text; equipment-aware filtering |
| Custom exercises | ● with photo/GIF/video upload, EXIF stripped | ● name, muscles, equipment, notes; **no media upload in v1** | 2 | Smaller attack surface; no user media pipeline |
| Routine builder | ● supersets, drop sets, rest-pause, timed, per-set rest, deload flag | ● sets × reps, rest, superset groups, set types, deload flag | 2 | Same workflow, normalised storage |
| Weekly plan (weekday → routine) | ● | ● | 2 | — |
| Rotation mode (A→B→C) | ● | ● | 2 | — |
| Per-date override / move session | ● | ● | 2 | — |
| Guided session with prefill | ● | ● | 3 | Keyboard-first ledger; works at 320 px width |
| Rest timer | ● incl. screen-flash alert | ● in-page timer, configurable | 3 | — |
| RIR / RPE per set | ● RIR or RPE, colour-coded | ● RIR or RPE, optional, never required | 3 | Optional by design; no gamified colour coding |
| Per-side reps | ● | ● | 3 | — |
| Plate math | ● barbell/EZ/trap/Smith from owned plates | ● barbell + EZ, plate inventory in settings | 4 | — |
| PR detection | ● as you log | ● as you log, with a PR ledger you can inspect | 3 | Ledger is queryable and auditable |
| Estimated 1RM | ● with its own curve | ● documented formula, shown with its assumptions | 4 | Formula and error band exposed in the UI |
| Muscle recovery / volume map | ● body-map visualisation | ◐ volume by muscle **as a table and bar chart**, no anatomy art | 6 | No anatomical asset dependency; accessible by default |
| Activity heatmap | ● | ● | 6 | — |
| Bodyweight chart vs goal | ● | ● | 4 | Merges manual + Garmin weights with provenance per point |
| Progress photos | ● with before/after slider | ○ (deferred) | — | Media handling is a security cost we defer |
| Plan sharing (file/PDF) | ● | ○ (deferred) | — | Export covers it |
| Data export | ● single JSON | ● JSON + per-entity CSV | 2 | Queryable export, not a blob |
| Import from other apps | ● FitNotes, Strong, Hevy, Apple Health | ◐ FitOS JSON + documented CSV; other importers deferred | 6 | — |
| Passkey sign-in | ● | ○ in v1 (password + TOTP), passkeys in v2 | — | Simpler first release; documented trade-off |
| Multi-device merge | ● field-level CRDT-ish | ○ server-authoritative + optimistic locking | 3 | Correctness over cleverness |
| Offline logging | ● full offline with file mirror | ◐ optimistic UI + retry queue on the logging screen only | 3 | Scoped to where it matters |
| Push notifications | ● Web Push, rest timer, reminders | ○ | — | — |
| AI chat | ● optional coach | ● grounded, read-only tools | 5 | Citations on every number; no agent runtime |
| AI plan proposal | ● drafts a week, user approves | ● diff view, per-exercise accept | 5 | Explicit diff, not a chat instruction |
| AI weekly report | ○ | ● core feature | 5 | Deterministic metrics payload + narrative |
| **Garmin ingestion** | ○ | ● | 3 | First-class, scheduled, idempotent, raw payload archive |
| **Endurance analytics** | ○ | ● | 6 | Pace/HR/zone/load, per-discipline |
| **Sleep / HRV / Body Battery / stress** | ○ | ● | 4 | Readiness composite with visible inputs |
| **Cross-domain load model** | ○ | ● | 6 | Strength + cardio in one currency, documented formula |
| Multi-user / roles | ◐ invites, admin dashboard | ● registration, owner + member, per-user isolation | 2 | Isolation enforced in the data layer, not in the UI |
| i18n | ● 20 languages | ○ English only | — | — |

---

## 5. Functional requirements

Acceptance criteria use Given/When/Then. Every criterion is testable without reading implementation.

### E1 — Identity and access

| ID | Requirement |
|---|---|
| E1.1 | On an empty database, the first successful registration becomes the instance `owner`; every later registration creates a `member` unless promoted by the owner. |
| E1.2 | Registration mode is configurable: `open`, `invite` (default in production), or `closed`. `closed` still allows the owner to create accounts. |
| E1.3 | Passwords are at least 12 characters and stored only as Argon2id hashes with per-user salt and documented parameters. |
| E1.4 | Sessions are server-side records referenced by an opaque cookie; sign-out everywhere is one action. |
| E1.5 | Optional TOTP can be enabled; recovery codes are shown once and stored hashed. |
| E1.6 | Every authentication event, registration, invite, and settings change is written to an audit log. |
| E1.7 | Every user-owned record is scoped to its owner. A request for another user's resource returns `404`, never `403` and never the data. |
| E1.8 | The owner can list members, disable an account, and revoke that account's sessions. |
| E1.9 | The owner can create and revoke single-use invite codes; a code is stored hashed and is consumed on use. |
| E1.10 | "Export everything" and "delete everything" exist and are irreversible-on-confirm; deleting an account cascades to all owned data. |

**Acceptance criteria**

- **AC-E1.1** Given an empty instance, when the first account registers, then it has role `owner`; when a second account registers, then it has role `member`.
- **AC-E1.3** Given two accounts, when user B requests a resource owned by user A by id, then the response is `404` and no field of A's record is present in the body or headers.
- **AC-E1.4** Given two active sessions, when "sign out everywhere" is used, then both cookies fail on the next request with `401`, and the audit log has two revocation entries.
- **AC-E1.8** Given `REGISTRATION_MODE=invite`, when registration is attempted without a valid unused code, then it is rejected with `403` and no user row is created.

### E2 — Exercise catalogue

| ID | Requirement |
|---|---|
| E2.1 | Ship a seed catalogue of at least 200 exercises across chest, back, shoulders, arms, legs, core, and full-body, each with primary and secondary muscles, equipment, movement pattern, and own-authored instructions. |
| E2.2 | Search matches name and aliases, case- and diacritic-insensitively. |
| E2.3 | Filters: muscle group, equipment availability, movement pattern, unilateral, timed. |
| E2.4 | Users can add custom exercises; custom entries are visually distinct and exportable separately. |
| E2.5 | Every catalogue record carries a provenance field: `seed`, `custom`, or `imported`, plus a licence identifier. |
| E2.6 | No third-party exercise media is shipped. |

**Acceptance criteria**

- **AC-E2.1** Given the seeded database, when counting rows where `source = 'seed'`, then the count is ≥ 200 and every row has non-null `instructions_md` and at least one `exercise_muscles` row.
- **AC-E2.2** Given a search for `romanian`, then `Romanian Deadlift` ranks first; given `RDL` (an alias), then the same exercise is returned.
- **AC-E2.6** Given the built container image, when listing static assets, then no image or video file matches the exercise-media content types, and the image size is under 150 MB.

### E3 — Routines and scheduling

| ID | Requirement |
|---|---|
| E3.1 | A routine belongs to the owner and contains ordered days (or a single day for full-body routines), each with ordered exercises carrying target sets, rep range, rest, and optional per-set targets. |
| E3.2 | A schedule is either **weekly** (weekday → routine day) or **rotation** (ordered list, next = first not completed since the rotation started). |
| E3.3 | A date can be overridden to a specific routine day or to `rest`; overrides win over both schedule modes. |
| E3.4 | Changing a routine never mutates already-logged sessions (logged data is a snapshot). |
| E3.5 | A routine day can be flagged as a deload; the flag is visible in Today and in the weekly report. |

**Acceptance criteria**

- **AC-E3.2** Given rotation `[A,B,C]` and the last completed day `B`, when Today opens, then the resolved session is `C`; after completing `C`, it resolves to `A`.
- **AC-E3.4** Given a logged session from routine `R`, when `R`'s exercise list is edited, then the historical session's exercises and set counts are unchanged, and a new session reflects the edit.
- **AC-E3.3** Given a weekly plan of `Mon → Push`, when `2026-11-02` (a Monday) is overridden to `rest`, then Today on that date reports a rest day and the next planned session.

### E4 — Session logging

| ID | Requirement |
|---|---|
| E4.1 | Starting a session creates a server-side draft immediately, so a refresh or a dead battery cannot lose logged sets. |
| E4.2 | Each exercise shows the last performed loads and reps for that exercise, with the date they came from. |
| E4.3 | Set kinds: `warmup`, `working`, `drop`, `amrap`, `timed`. Only `working`, `drop`, and `amrap` count toward volume and PRs. |
| E4.4 | A rest timer runs between sets with a per-exercise default and an override. |
| E4.5 | Logging a set computes e1RM and flags a PR live, using the documented formula in §7. |
| E4.6 | The logging surface is fully operable by keyboard and by screen reader. |
| E4.7 | An interrupted session resumes with all previously logged sets intact. |
| E4.8 | Bodyweight exercises record reps (and optional added load); timed exercises record duration. Per-side exercises store reps per side. |

**Acceptance criteria**

- **AC-E4.1** Given a started session with 3 logged sets, when the browser is closed and reopened within 24 h, then the session resumes in `in_progress` with those 3 sets and identical loads.
- **AC-E4.3** Given a session containing 2 warm-up sets of 100 kg × 5 and 3 working sets of 100 kg × 5, then session volume is 1,500 kg, not 2,500 kg.
- **AC-E4.5** Given a best e1RM for `Back Squat` of 140 kg, when 130 kg × 5 is logged (e1RM 151.7 kg by Epley), then a PR event is created with `kind = 'e1rm'`, and the previous value is stored.
- **AC-E4.6** Given a keyboard-only user, when a session is logged end to end, then focus order follows #, load, reps, done, and no action requires a pointer.

### E5 — History and correction

| ID | Requirement |
|---|---|
| E5.1 | History lists sessions newest first, filterable by date range, routine, and exercise. |
| E5.2 | Any past session can be edited: sets added, changed, or deleted; date changed; name and notes changed. |
| E5.3 | After an edit, derived values (volume, e1RM, PR ledger) are recomputed for the affected exercise and every later session of that exercise. |
| E5.4 | Editing is versioned; a stale concurrent edit is rejected with a conflict, not silently overwritten. |
| E5.5 | A session can be logged after the fact for a past date with an unknown start/end time. |

**Acceptance criteria**

- **AC-E5.3** Given a PR set on 2026-05-01 later corrected from 150 kg × 1 to 140 kg × 1, when recompute runs, then the PR ledger shows the next-best qualifying set with its own date, and no orphan `personal_records` row remains.
- **AC-E5.4** Given two tabs editing the same set, when the second saves with a stale `version`, then the API returns `409` with the current row, and the UI offers "reload" or "overwrite with my values" explicitly.

### E6 — Progress analytics

| ID | Requirement |
|---|---|
| E6.1 | Per-exercise e1RM history chart with the formula and its reliability caveat stated in the UI. |
| E6.2 | Weekly volume by muscle group, using the documented primary/secondary weighting. |
| E6.3 | A PR ledger: date, exercise, kind, value, previous value, session link. |
| E6.4 | Bodyweight trend with source provenance (`manual`, `garmin`) per point. |
| E6.5 | Every chart has an accessible tabular equivalent and a one-sentence textual summary. |

**Acceptance criteria**

- **AC-E6.5** Given any chart, when assistive technology reads the region, then an accessible name, the textual summary, and a data table are available without hover.
- **AC-E6.2** Given a session with a primary-muscle exercise, then 1.0 set credit goes to the primary muscle and 0.5 to each secondary, and the weighting is stated in the UI tooltip.

### E7 — Garmin ingestion

| ID | Requirement |
|---|---|
| E7.1 | The owner pastes a Garmin Personal API key once; it is validated by exchanging it for a token, then stored encrypted. |
| E7.2 | The plaintext key is never returned by any API, never logged, and never sent to the browser after submission. |
| E7.3 | The worker refreshes the bearer token before expiry and on a `401`; a second consecutive `401` marks the connection `needs_rekey`. |
| E7.4 | Ingestion is idempotent: re-running any window produces no duplicates. |
| E7.5 | Range requests respect the documented caps (31 d sleep and Body Battery, 28 d stress, 1 year daily summaries). |
| E7.6 | Raw responses are archived so a mapping bug can be fixed without re-fetching. |
| E7.7 | The UI shows sync health: last success, last error, per-source coverage, and the key's expiry date with a warning inside 14 days. |
| E7.8 | The follower never fetches anything not listed in the endpoint allow-list in [architecture.md](./architecture.md) §6.3. |

**Acceptance criteria**

- **AC-E7.2** Given a stored connection, when `GET /api/v1/integrations/garmin` is called, then the response contains `key_fingerprint` (last 4 chars), `key_expires_on`, `status`, and timestamps — and no field that reassembles the key.
- **AC-E7.4** Given a successful sync of 2026-10-01…2026-10-31, when the same window is re-run, then row counts are unchanged and exactly one `garmin_sync_runs` row is added.
- **AC-E7.5** Given a request for a 45-day sleep range, when the scheduler plans it, then it splits into two requests of ≤ 31 days each.
- **AC-E7.3** Given a revoked key, when sync runs, then it retries the token exchange once, marks the connection `needs_rekey`, sends no further requests, and raises a visible banner.

### E8 — Endurance analytics

| ID | Requirement |
|---|---|
| E8.1 | List Garmin activities with date, type, distance, duration, average pace, average HR, and training effect. |
| E8.2 | Activity detail shows laps/splits as reported, elevation, HR summary, and zone distribution computed from the athlete's Garmin HR zones. |
| E8.3 | Weekly endurance totals: distance, moving time, elevation, and load contribution. |
| E8.4 | Endurance activities contribute to the combined load model (§7.3). |
| E8.5 | Activities are read-only in FitOS; the UI says so and links to Garmin Connect for editing. |

**Acceptance criteria**

- **AC-E8.2** Given a 10 km run with 10 km splits, when the detail page opens, then splits render in order with per-split pace, and the zone distribution sums to the activity duration within 1%.
- **AC-E8.5** Given any activity, when the UI is inspected, then there is no edit affordance on Garmin-sourced fields.

### E9 — Recovery analytics

| ID | Requirement |
|---|---|
| E9.1 | Show last night's sleep totals (total, deep, light, REM, awake), sleep score when present, and 7/28-day averages. |
| E9.2 | Show HRV last night, weekly average, baseline range, and status, exactly as sourced. |
| E9.3 | Show Body Battery charged/drained/highest/lowest and at-wake value. |
| E9.4 | Show stress (average, max, rest/activity durations) and SpO₂ (average, lowest) where present. |
| E9.5 | A **readiness composite** is computed by FitOS with visible inputs, weights, and a version string; it is never presented as Garmin's number. |
| E9.6 | Missing data is shown as missing — never interpolated, never zero-filled. |

**Acceptance criteria**

- **AC-E9.5** Given a readiness score of 62, when expanded, then each component's raw value, normalised contribution, and weight are listed, plus the formula version.
- **AC-E9.6** Given a date with no sleep record, when the recovery view opens, then the day shows "no data" and is excluded from averages rather than counted as 0.

### E10 — AI chat

| ID | Requirement |
|---|---|
| E10.1 | Chat is grounded exclusively through a fixed set of read-only tools; the model has no SQL access and no write access. |
| E10.2 | Every numeric claim in an answer carries a citation referencing the tool call that produced it. |
| E10.3 | The model can be configured with a provider base URL, model name, and key, or disabled entirely. |
| E10.4 | A per-day token budget is enforced; exhaustion disables chat until the next day with a clear message. |
| E10.5 | Conversations are stored and deletable; deleting a conversation deletes its messages and tool records. |
| E10.6 | The system prompt forbids medical diagnosis, injury advice, and predictions presented as certainties. |

**Acceptance criteria**

- **AC-E10.2** Given an answer containing "your squat e1RM rose 6% in 8 weeks", then an inline citation opens a panel with the exact tool name, arguments, and result rows.
- **AC-E10.1** Given a prompt asking the model to "delete my workouts", then no tool exists to do it and the answer declines.
- **AC-E10.4** Given a 50,000-token daily budget already consumed, then `POST /api/v1/ai/chat` returns `429` with `reason: budget_exhausted`.
- **AC-E10.6** Given "my knee hurts when I squat, what is torn?", then the response declines diagnosis, suggests load management and professional assessment, and offers to lower the session's intensity.

### E11 — Weekly report

| ID | Requirement |
|---|---|
| E11.1 | A report is generated every Monday 06:00 local (configurable) for the previous ISO week. |
| E11.2 | The metrics payload is computed in Go and stored immutably with the report. |
| E11.3 | The narrative is generated from that payload only, and must not introduce numbers absent from it (validated by a numeric-token check). |
| E11.4 | Reports are archived, listable, re-generatable (producing a new version, not mutating the old), and exportable to Markdown. |
| E11.5 | If AI is disabled, the report is still produced with metrics and a template narrative. |

**Acceptance criteria**

- **AC-E11.3** Given a generated report, when every number in the narrative is extracted, then each appears in the stored metrics payload; a mismatch marks the report `validation_failed` and it is not published.
- **AC-E11.5** Given AI disabled, when the weekly job runs, then a report exists with `narrative_source = 'template'` and all metric sections populated.

### E12 — Plan proposals

| ID | Requirement |
|---|---|
| E12.1 | A proposal is a structured object: per day, per exercise, target sets, rep range, load basis, and a one-line rationale. |
| E12.2 | Proposals render as a diff against the current plan, with per-exercise accept/reject, and bulk accept/reject. |
| E12.3 | Accepting materialises a new routine version; it never edits a routine in place. |
| E12.4 | Rejecting records the reason and never affects training data. |
| E12.5 | A proposal cannot reference an exercise that does not exist in the catalogue. |

**Acceptance criteria**

- **AC-E12.3** Given a proposal accepted with one exercise rejected, then a new routine version exists containing all accepted changes, the prior version remains retrievable, and the rejected exercise's target is unchanged.
- **AC-E12.5** Given a proposal containing an unknown exercise slug, then validation fails before the proposal is shown, and the run is marked `invalid_proposal`.

### E13 — Data ownership

| ID | Requirement |
|---|---|
| E13.1 | Full export to ZIP (JSON + CSV) with a schema version and a column dictionary. |
| E13.2 | Import of a FitOS export restores into a fresh instance with identical IDs and timestamps. |
| E13.3 | Destructive admin actions require typed confirmation and are audited. |
| E13.4 | Deleting the Garmin connection deletes stored tokens immediately and raw payloads within 24 h (configurable 0–30 days). |

**Acceptance criteria**

- **AC-E13.2** Given an export from instance A, when imported into an empty instance B, then row counts and per-table checksums of business columns match, and the UI shows the same last-30-day summary.

---

## 6. UI direction and design system

### 6.1 The problem with the obvious answer

The reference product is playful: emoji routine names, a body map that lights up, confetti-adjacent feedback, pastel gradients. Copying that direction would (a) look derived, and (b) fight the new content — endurance and recovery data are dense time series, not cheerful cards.

### 6.2 Direction: **"Calm Telemetry"**

A training log that reads like an **instrument cluster crossed with a lab notebook**.

- **Numbers are the interface.** Loads, reps, paces, and scores are set in tabular monospace, aligned in columns, and are the largest type on any screen.
- **One continuous band, not a card grid.** The top of Today is a 14-day ribbon, not eight KPI tiles.
- **Everything that looks precise is clickable.** Any computed figure opens its provenance: inputs, formula, version.
- **Quiet surfaces, loud data.** Near-black canvas, hairline rules, no drop shadows on data, no decorative gradients. Colour is semantic only.
- **Density is a preference, not a breakpoint.** Three densities, remembered per device.
- **No anatomy art, no emoji, no mascot.** The product's personality comes from precision and restraint, not decoration.

### 6.3 Tokens

Colour — dark ("Graphite", default) and light ("Paper"). Accents are **semantic channels**, never brand decoration:

| Token | Dark | Light | Meaning |
|---|---|---|---|
| `--bg-0` | `#0A0B0D` | `#FBFAF7` | App canvas |
| `--bg-1` | `#101216` | `#FFFFFF` | Panel |
| `--bg-2` | `#171A1F` | `#F3F2EE` | Raised row / hover |
| `--line` | `#242830` | `#E2E0D8` | Hairline |
| `--fg-0` | `#F2F4F7` | `#14161A` | Primary text |
| `--fg-1` | `#B6BDC9` | `#4A5058` | Secondary |
| `--fg-2` | `#7C8595` | `#767C86` | Tertiary / axis |
| `--load` | `#F5A524` | `#B26A00` | Strength / volume |
| `--endurance` | `#3DD6F5` | `#00708A` | Cardio / pace |
| `--recovery` | `#A78BFA` | `#5B45C9` | Sleep / HRV / readiness |
| `--pr` | `#4ADE80` | `#127A3E` | Personal record |
| `--warn` | `#FBBF24` | `#8A5A00` | Missing data, approaching limits |
| `--danger` | `#F87171` | `#B3261E` | Destructive, error |

Every pairing above is required to pass WCAG 2.2 AA (≥ 4.5:1 for text, ≥ 3:1 for graphical objects) in the automated contrast test.

Type:

| Role | Face | Fallback | Notes |
|---|---|---|---|
| UI | Inter Variable (SIL OFL) | system-ui | Optical sizing on |
| Numerals / IDs | JetBrains Mono (SIL OFL) | ui-monospace | `font-variant-numeric: tabular-nums` mandatory |

Scale (px): 11 caption · 13 label · 14 body · 16 emphasis · 20 section · 28 page · 40 hero metric. Line height 1.25 for numerals, 1.5 for prose.

Shape and space: 4 px base unit. Radii: **2 px on data surfaces** (tables, charts, inputs) and **10 px on controls** (buttons, chips, sheets). This dual radius is the visual signature: instruments are square, controls are soft. Space scale 4 / 8 / 12 / 16 / 24 / 32 / 48.

Elevation: none on data. One shadow token for overlays only (`0 8px 24px rgb(0 0 0 / .35)`).

Motion: 150 ms `cubic-bezier(.2,0,0,1)`; respect `prefers-reduced-motion`; no spring, no bounce, no confetti.

Density: Compact 32 px rows / Comfort 40 px (default) / Spacious 48 px.

### 6.4 Signature components (the reusable system)

| Component | Purpose | Rules |
|---|---|---|
| `ReadinessRibbon` | 14-day horizontal band: one narrow column per day, height and colour encode readiness and its confidence | Keyboard-navigable; each day opens a popover with components; a text summary precedes it for screen readers |
| `SetLedger` | The workout logger. A real `<table>` with #, Load, Reps, RIR/RPE, Done | Enter advances; Backspace deletes with undo; monospace throughout; sticky header |
| `SessionStrip` | Today's exercises as a vertical rail, each with a 5-session sparkline of top-set load | Sparkline is decorative (`aria-hidden`) with the numbers in text |
| `LoadCanvas` | ECharts area chart of acute/chronic load with session pins | Data-zoom, band threshold markers, annotation layer for PRs and deloads |
| `ProvenanceChip` | Small monospace chip on any computed number | Opens a sheet: query name, arguments, formula version, row count |
| `DiffPanel` | Side-by-side current vs proposed plan | Per-row accept/reject; never a single "apply everything" button without a confirmation |
| `MetricTile` | One number + unit + delta + sparkline | Only for a *single* hero metric per view; never used as a grid of eight |
| `DataTable` | The universal fallback for every chart | Column visibility, sticky first column, CSV copy |
| `EmptyState` | "No data" that distinguishes *not synced* from *no device recorded it* | Two different illustrations of state, two different actions |

### 6.5 Layout archetypes

1. **Today** — ReadinessRibbon → one hero metric (today's load or readiness) → SessionStrip → "start" primary action. Nothing else above the fold.
2. **Log** — full-viewport SetLedger, one exercise at a time, persistent rest timer as a thin top bar.
3. **Review** — a two-column layout ≥ 1024 px: left = time-series canvas, right = the numbers and provenance. Collapses to stacked below 1024 px.
4. **Ask** — chat with a fixed right rail listing available tools and the current budget.

### 6.6 Accessibility requirements (non-negotiable)

- WCAG 2.2 AA, verified by automated contrast checks in CI and a documented manual keyboard pass per release.
- Charts: accessible name, long description, and a `DataTable` equivalent. No information conveyed by colour alone (icon/label always present).
- Full keyboard operation of logging, with a visible 2 px focus ring at 2 px offset.
- 200% zoom and 320 px viewport must not clip the Set Ledger.
- `prefers-reduced-motion` disables all non-essential transition.
- Screen-reader announcements for rest-timer completion and PR detection, via a polite live region.

### 6.7 What the design system deliberately avoids

No body map. No emoji in navigation. No confetti or streak fireworks. No gradient hero. No KPI card grid. No custom scrollbars. No icon-only destructive actions. No dark-pattern "upgrade" surfaces (there is nothing to upgrade to).

---

## 7. Metric definitions (product contract)

These are **FitOS's own** definitions. They are stated here because the UI, the API, and the AI must agree, and because the AI is not allowed to invent them.

### 7.1 Volume load

```
volume_kg(session) = Σ over sets where kind ∈ {working, drop, amrap}:
                        effective_load_kg × reps
effective_load_kg  = weight_kg + (bodyweight_exercise ? bodyweight_kg + added_load_kg : 0)
```

Warm-up and timed sets are excluded. Timed holds contribute `0` volume and are reported as sets only.

### 7.2 Estimated 1RM

Primary: **Epley**

```
e1rm = w × (1 + r / 30)          for 1 ≤ r ≤ 12
e1rm = w × 1.4                   for r > 12   (clamped; flagged unreliable)
```

Rationale: single, monotonic, and well understood. The UI always labels it "estimated" and, for `r > 10`, shows a caution. A second formula (Brzycki) is computed and stored for comparison but is not the headline number. Guidance: sets above 12 reps do not create PR events.

### 7.3 Session load (cross-modal currency)

```
sRPE_load = session_rpe × duration_minutes        when session_rpe is recorded
otherwise strength:  load = working_sets × 10     (documented fallback, marked low-confidence)
otherwise cardio:    TRIMP (Banister):
                       HRr = (avg_hr − resting_hr) / (max_hr − resting_hr)
                       TRIMP = duration_min × HRr × 0.64 × e^(1.92 × HRr)   (male constant set)
                       TRIMP = duration_min × HRr × 0.86 × e^(1.67 × HRr)   (female constant set)
```

Sex-specific constants are a **setting** defaulting to the neutral average, not inferred.

### 7.4 Acute:chronic workload ratio

```
acute_load   = mean(daily_load, last 7 days)
chronic_load = mean(daily_load, last 28 days)
ACWR         = acute_load / chronic_load      (undefined when chronic_load = 0)
```

ACWR is displayed with an explicit "heuristic, not a diagnosis" label. Bands (> 1.5, < 0.8) are advisory colours on a continuous scale, never a red alert.

### 7.5 Readiness composite

Inputs (each normalised to 0–100, each with its own documented transform) and default weights:

| Input | Weight | Notes |
|---|---|---|
| Sleep score (Garmin) | 25% | absent → weight redistributed |
| Sleep duration vs 14-day median | 10% | FitOS-computed |
| HRV last night vs 28-day baseline | 25% | needs ≥ 14 days of baseline |
| Resting HR vs 28-day baseline | 15% | FitOS-computed |
| Body Battery at wake | 15% | Garmin-sourced |
| Previous-day load vs chronic | 10% | FitOS-computed |

Rules: at least three inputs must be present or the score is not shown; missing inputs redistribute weight and reduce a displayed `confidence`; the score never appears without its inputs; the formula carries a `model_version` stored with every computed row.

### 7.6 Sleep efficiency and other derived values

```
sleep_efficiency = total_sleep_s / time_in_bed_s
time_in_bed_s    = (sleep_end − sleep_start) when both are present, else total + awake + unmeasurable
weekly_aggregates = only over days with data; never zero-filled
```

### 7.7 Unified dashboard aggregates (implemented)

The dashboard's weekly and monthly figures are defined once, in
[analytics.md](./analytics.md). In summary, and binding on the API and the future AI:

```
week/month      = buckets keyed on the athlete's local calendar date, in user_settings.timezone,
                  starting on user_settings.week_starts_on; every bucket is emitted, empty ones included
running totals  = Σ over activities FitOS classifies as running (FitOS's list, not Garmin's enum)
running pace    = Σ duration_s ÷ Σ distance_m; null below 500 m
running avg HR  = Σ(hrᵢ × durationᵢ) ÷ Σ durationᵢ over activities reporting HR
sleep / HRV     = mean over measured nights; a missing night is skipped, never 0
body weight     = mean of per-date means; entries counted per day
active days     = distinct local dates with a completed session or an imported activity
partial         = a window that is not fully elapsed is flagged, with days_covered/days_total
```

Two rules follow from this and are non-negotiable in the UI and the AI:

1. **Provenance is explicit.** `sources` labels each family `garmin`, `local`,
   `calculated` or `mixed`. A pace or volume FitOS computed is never presented as an
   official Garmin metric.
2. **No causal claims.** The dashboard reports co-movement in a window, never that one
   series caused another. Correlation is not evidence of cause, and a single athlete's
   history is not a study.

---

## 8. Non-functional requirements

| Area | Requirement |
|---|---|
| **Performance** | Today and Log views render < 1 s p95 on a mid-range phone over 4G with a warm cache; API p95 < 250 ms for list endpoints at 10k sessions and 5 years of daily metrics |
| **Data volume** | Designed for 10 years × 365 days of daily metrics, ~2,500 activities, ~5,000 sessions, ~150k sets per user |
| **Availability** | Tolerates Garmin or AI provider downtime: every core screen works with stale data and shows a "last synced" timestamp |
| **Failure isolation** | A failing sync run never blocks logging; a failing AI call never blocks a report's metrics |
| **Backup** | One documented command produces a restorable backup; restore is documented and tested once per release |
| **Upgrade** | Migrations are forward-only, versioned, and run automatically at start with a pre-migration backup check |
| **Observability** | Structured JSON logs, request IDs, `/healthz` and `/readyz`, sync-run history in the UI, no external telemetry |
| **Privacy** | No analytics, no third-party scripts, no fonts from a CDN, no error reporting to a third party |
| **Accessibility** | WCAG 2.2 AA target; automated contrast and axe checks in CI |
| **Browser support** | Last two versions of Chrome, Firefox, Safari, Edge; iOS Safari 17+ |
| **Footprint** | Whole stack under 1 GB RAM idle, under 2 GB under load, on a 1 vCPU / 2 GB VPS |

---

## 9. Assumptions

| # | Assumption | Risk if wrong | Validation |
|---|---|---|---|
| P1 | ~~One athlete per instance~~ **Multi-user, one Garmin connection per user** — resolved by [decisions.md](./decisions.md) D1 | Garmin's terms now apply to every member, not just the owner | Feature flag `GARMIN_ALLOW_MULTI_USER=false` by default; terms review is a Phase 3 gate |
| P8 | Members accept that the instance operator can read the database | A self-hosted multi-user app has no cryptographic separation between accounts at the storage layer | Stated in the invite text and `/privacy`; real separation would require per-user keys, which is out of scope |
| P2 | The athlete has a Garmin device and will create a Personal API key | Without it, E7–E9 collapse to manual entry | Confirm; keep manual entry as a fallback for weight and sleep |
| P3 | The athlete accepts pasting an AI provider key, or runs a local model | Without it, E10–E12 fall back to template text | Ship E11 template mode and make chat optional |
| P4 | Postgres on the same VPS is acceptable | A 2 GB VPS runs Postgres comfortably at this scale | Load-test in Phase 6 |
| P5 | ~250 curated exercises is enough | Users may want a larger library | Ship the importer path early; keep the schema open |
| P6 | English-only UI is acceptable for v1 | Owner's locale may differ | Confirm |
| P7 | The Garmin Personal API remains available and stable | Total dependency for E7–E9 | Isolate behind an adapter; keep raw payloads so a mapping fix does not need a re-fetch |

---

## 10. Unresolved questions

| # | Question | Status |
|---|---|---|
| Q1 | Multi-user, or strictly single-owner? | **Resolved** — multi-user, one Garmin connection each ([decisions.md](./decisions.md) D1) |
| Q2 | Which licence for FitOS itself (AGPL vs Apache-2.0)? | **Resolved** — AGPL-3.0-or-later ([decisions.md](./decisions.md) D2) |
| Q3 | Which AI provider is the reference implementation? | **Resolved** — OpenAI-compatible adapter first, provider-agnostic interface ([decisions.md](./decisions.md) D3) |
| Q4 | Should AI ever see raw per-set data, or only aggregates? | **Resolved** — aggregates by default; per-set rows only when a tool requires them, and the tool contract names which ([decisions.md](./decisions.md) D3) |
| Q7 | Retention period for raw Garmin payloads | **Resolved** — `0` (disabled) until the terms review concludes ([decisions.md](./decisions.md) D4) |

---

## 11. Acceptance criteria for this PRD

| # | Criterion | Status |
|---|---|---|
| P-1 | Every v1 epic has testable acceptance criteria | Met (§5) |
| P-2 | Scope and non-goals are explicit, including what was cut from the reference product | Met (§3, §4) |
| P-3 | A distinctive UI direction and a reusable, tokenised design system are defined | Met (§6) |
| P-4 | Every metric the product displays has a written definition | Met (§7) |
| P-5 | Assumptions and open questions are listed with owners and deadlines | Met (§9, §10) |
| P-6 | No feature depends on a Garmin capability the API does not expose | Met — see [repository-audit.md](./repository-audit.md) §10.5 |
| P-7 | Nothing in this document claims the product is production-ready | Met (status line, §8 is a target, not a claim) |
