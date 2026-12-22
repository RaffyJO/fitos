# Data Model — FitOS

| | |
|---|---|
| **Status** | Draft for review. Design artifact — **not** a migration. No code exists yet. |
| **Database** | PostgreSQL 17 |
| **Conventions** | SI units everywhere (kg, m, s, °C). `timestamptz` for instants, `date` for calendar days. Money never stored. UUID v4 primary keys. All timestamps `created_at`/`updated_at` default `now()`. |
| **Related** | [architecture.md](./architecture.md) · [product-requirements.md](./product-requirements.md) · [security.md](./security.md) |

---

## 1. Principles

1. **Server-authoritative.** Every mutable row has `version integer not null default 1`; updates are `where id = $1 and version = $2` and a zero-row update is a `409`. (ADR-003.)
2. **Never zero-fill.** A missing Garmin metric is `NULL`, never `0`. Analysts and the UI must distinguish "no data" from "zero".
3. **Snapshot, don't reference.** A logged session stores the loads and targets it was performed with. Editing a routine must never rewrite history. (PRD AC-E3.4.)
4. **Provenance on everything external.** Every Garmin-sourced row carries `source_updated_at` and a pointer to the archived payload that produced it.
5. **Append-only facts, derived tables recomputable.** `workout_sets`, `garmin_activities`, `daily_metrics` are facts. `personal_records`, `daily_load`, `readiness_daily` are derived and can be rebuilt from facts by a single command.
6. **Multi-user, scoped everywhere.** Every table that holds athlete data carries `user_id`, and every query is authorised from the session ([decisions.md](./decisions.md) D1). A query without an owner predicate is a defect, not an optimisation. Cross-user access returns `404`.

---

## 2. Entity map

```mermaid
erDiagram
  users ||--o{ user_sessions : has
  users ||--o{ garmin_connections : has
  users ||--o{ body_measurements : has
  users ||--o{ daily_metrics : has
  users ||--o{ sleep_sessions : has
  users ||--o{ garmin_activities : has
  users ||--o{ readiness_daily : has

  exercises ||--o{ exercise_muscles : targets
  muscles  ||--o{ exercise_muscles : in
  exercises ||--o{ exercise_equipment : uses
  equipment ||--o{ exercise_equipment : in

  routines ||--o{ routine_versions : versions
  routine_versions ||--o{ routine_days : contains
  routine_days ||--o{ routine_exercises : contains
  routine_exercises ||--o{ routine_exercise_sets : "per-set targets"

  routine_days ||--o{ workout_sessions : "performed as"
  workout_sessions ||--o{ workout_exercises : contains
  workout_exercises ||--o{ workout_sets : contains
  exercises ||--o{ workout_exercises : "is"

  garmin_connections ||--o{ garmin_sync_runs : logs
  garmin_connections ||--o{ garmin_raw_payloads : archives
  garmin_activities ||--o{ garmin_activity_laps : splits

  users ||--o{ ai_conversations : owns
  ai_conversations ||--o{ ai_messages : contains
  users ||--o{ ai_reports : receives
  users ||--o{ ai_plan_proposals : receives
  ai_plan_proposals ||--o{ ai_plan_proposal_days : contains
  ai_plan_proposal_days ||--o{ ai_plan_proposal_exercises : contains
```

---

## 3. Identity, access, operations

```sql
create table users (
  id              uuid primary key default gen_random_uuid(),
  email           citext not null unique,         -- required: the unique login identity in a multi-user instance
  display_name    text not null,
  password_hash   text not null,                  -- argon2id encoded string incl. params
  role            text not null default 'member' check (role in ('owner','member')),
  status          text not null default 'active' check (status in ('active','disabled')),
  totp_secret_enc bytea,                          -- envelope-encrypted; null = TOTP off
  totp_confirmed_at timestamptz,
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now(),
  version         integer not null default 1
);
-- exactly one instance owner (the first registered account)
create unique index users_one_owner on users ((true)) where role = 'owner';
-- case-insensitive lookup is provided by citext; disabled accounts cannot authenticate
create index users_active on users (id) where status = 'active';

create table user_settings (
  user_id             uuid primary key references users(id) on delete cascade,
  unit_system         text not null default 'metric' check (unit_system in ('metric','imperial')),
  timezone            text not null default 'UTC',          -- IANA
  week_starts_on      smallint not null default 1 check (week_starts_on between 0 and 6),
  locale              text not null default 'en',
  default_rest_seconds integer not null default 120 check (default_rest_seconds between 0 and 1800),
  effort_scale        text not null default 'none' check (effort_scale in ('none','rir','rpe')),
  sex_for_load_model  text check (sex_for_load_model in ('male','female','neutral')),
  updated_at          timestamptz not null default now(),
  version             integer not null default 1
);

-- Invite-first registration (decisions.md D1, ADR-013)
create table invites (
  id         uuid primary key default gen_random_uuid(),
  code_hash  bytea not null unique,               -- sha256 of a 128-bit code; the code itself is shown once
  label      text,                                -- "for Sam", free text
  created_by uuid not null references users(id) on delete cascade,
  expires_at timestamptz not null,
  used_at    timestamptz,
  used_by    uuid references users(id) on delete set null,
  created_at timestamptz not null default now()
);
create index invites_open on invites (expires_at) where used_at is null;

create table user_sessions (
  id          uuid primary key default gen_random_uuid(),
  user_id     uuid not null references users(id) on delete cascade,
  token_hash  bytea not null unique,              -- sha256 of the opaque cookie value
  user_agent  text,
  ip_hash     bytea,                              -- salted hash, never the raw address
  created_at  timestamptz not null default now(),
  last_seen_at timestamptz not null default now(),
  expires_at  timestamptz not null,
  revoked_at  timestamptz
);
create index user_sessions_active on user_sessions (user_id, expires_at desc) where revoked_at is null;

create table totp_recovery_codes (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references users(id) on delete cascade,
  code_hash  bytea not null,
  used_at    timestamptz,
  created_at timestamptz not null default now()
);

create table audit_log (
  id         bigserial primary key,
  user_id    uuid references users(id) on delete set null,
  action     text not null,                       -- 'auth.login', 'garmin.key_set', 'ai.report_regenerate', ...
  entity     text,
  entity_id  text,
  ip_hash    bytea,
  meta       jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now()
);
create index audit_log_recent on audit_log (created_at desc);
create index audit_log_action on audit_log (action, created_at desc);

create table app_settings (
  key        text primary key,
  value      jsonb not null,
  updated_at timestamptz not null default now()
);

-- Postgres-backed job queue (architecture.md §3.1)
create table jobs (
  id            uuid primary key default gen_random_uuid(),
  kind          text not null,                    -- 'garmin.sync', 'ai.weekly_report', 'ai.plan_proposal', 'export.bundle'
  payload       jsonb not null default '{}'::jsonb,
  status        text not null default 'queued'
                check (status in ('queued','running','succeeded','failed','cancelled')),
  run_after     timestamptz not null default now(),
  attempts      integer not null default 0,
  max_attempts  integer not null default 5,
  locked_by     text,
  locked_until  timestamptz,
  last_error    text,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now()
);
create index jobs_ready on jobs (run_after) where status = 'queued';
create index jobs_lease on jobs (locked_until) where status = 'running';
```

**Job claiming** (the only piece of hand-written concurrency in the system):

```sql
with candidate as (
  select id from jobs
  where status = 'queued' and run_after <= now()
     or status = 'running' and locked_until < now()      -- lease expired
  order by run_after
  for update skip locked
  limit 1
)
update jobs j set status = 'running', locked_by = $1, locked_until = now() + interval '5 minutes',
                   attempts = attempts + 1, updated_at = now()
from candidate c where j.id = c.id
returning j.*;
```

Handlers must be idempotent, because a lease can expire while a handler is still running.

---

## 4. Exercise catalogue

```sql
create table muscles (
  id        smallserial primary key,
  slug      text not null unique,                 -- 'pectoralis-major', 'vastus-lateralis'
  name      text not null,
  region    text not null check (region in ('chest','back','shoulders','arms','legs','core','full-body')),
  parent_id smallint references muscles(id)
);

create table equipment (
  id        smallserial primary key,
  slug      text not null unique,                 -- 'barbell', 'dumbbell', 'cable', 'bodyweight', ...
  name      text not null,
  category  text not null check (category in ('free-weight','machine','bodyweight','accessory','cardio'))
);

create table exercises (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid references users(id) on delete cascade,   -- null = shared seed catalogue
  slug            text not null,
  name            text not null,
  category        text not null check (category in ('strength','cardio','mobility','carry')),
  movement_pattern text check (movement_pattern in
                    ('squat','hinge','lunge','push-horizontal','push-vertical','pull-horizontal',
                     'pull-vertical','carry','rotation','isolation','conditioning')),
  mechanic        text check (mechanic in ('compound','isolation')),
  force           text check (force in ('push','pull','static')),
  difficulty      text check (difficulty in ('beginner','intermediate','advanced')),
  is_unilateral   boolean not null default false,
  is_timed        boolean not null default false,
  uses_bodyweight boolean not null default false,
  instructions_md text not null,
  cues_md         text,
  source          text not null check (source in ('seed','custom','imported')),
  license         text not null,                  -- 'CC0-1.0', 'proprietary-own', ...
  source_ref      text,                           -- upstream id when imported
  archived_at     timestamptz,
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now(),
  version         integer not null default 1,
  search_tsv      tsvector generated always as
                    (to_tsvector('simple', coalesce(name,'') || ' ' || coalesce(slug,''))) stored
);
create unique index exercises_slug_per_user on exercises (coalesce(user_id, '00000000-0000-0000-0000-000000000000'::uuid), slug);
create index exercises_search on exercises using gin (search_tsv);
create index exercises_filter on exercises (category, movement_pattern) where archived_at is null;

create table exercise_muscles (
  exercise_id uuid not null references exercises(id) on delete cascade,
  muscle_id   smallint not null references muscles(id),
  role        text not null check (role in ('primary','secondary')),
  weight      numeric(3,2) not null default 1.0,   -- set-credit multiplier
  primary key (exercise_id, muscle_id)
);

create table exercise_equipment (
  exercise_id  uuid not null references exercises(id) on delete cascade,
  equipment_id smallint not null references equipment(id),
  is_required  boolean not null default true,
  primary key (exercise_id, equipment_id)
);

create table exercise_aliases (
  exercise_id uuid not null references exercises(id) on delete cascade,
  alias       text not null,
  primary key (exercise_id, alias)
);
create index exercise_aliases_lookup on exercise_aliases (lower(alias));
```

**Set credit for volume-by-muscle** (PRD AC-E6.2): `primary` rows default to `1.0`, `secondary` to `0.5`, both overridable per exercise when the physiology warrants it.

---

## 5. Plans: routines, versions, scheduling

```sql
create table routines (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references users(id) on delete cascade,
  name       text not null,
  goal       text,
  archived_at timestamptz,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table routine_versions (
  id             uuid primary key default gen_random_uuid(),
  routine_id     uuid not null references routines(id) on delete cascade,
  version_no     integer not null,
  is_current     boolean not null default true,
  created_from   text not null default 'manual'
                 check (created_from in ('manual','import','ai_proposal')),
  proposal_id    uuid,                            -- fk added after ai tables exist
  notes          text,
  created_at     timestamptz not null default now(),
  unique (routine_id, version_no)
);
create unique index routine_versions_one_current on routine_versions (routine_id) where is_current;
```

Why versions: PRD AC-E12.3 requires that accepting a proposal never mutates a routine in place, and AC-E3.4 requires that editing a routine never rewrites logged history. Versioning satisfies both without copying data into every session.

```sql
create table routine_days (
  id                uuid primary key default gen_random_uuid(),
  routine_version_id uuid not null references routine_versions(id) on delete cascade,
  position          smallint not null,
  name              text not null,                -- 'Push A', 'Lower', ...
  is_deload         boolean not null default false,
  unique (routine_version_id, position)
);

create table routine_exercises (
  id               uuid primary key default gen_random_uuid(),
  routine_day_id   uuid not null references routine_days(id) on delete cascade,
  exercise_id      uuid not null references exercises(id),
  position         smallint not null,
  superset_group   smallint,
  rest_seconds     integer check (rest_seconds between 0 and 1800),
  target_sets      smallint check (target_sets between 1 and 20),
  target_reps_min  smallint check (target_reps_min between 1 and 200),
  target_reps_max  smallint check (target_reps_max between 1 and 200),
  target_rpe       numeric(3,1) check (target_rpe between 1 and 10),
  progression_rule text not null default 'none'
                   check (progression_rule in ('none','linear','double_progression','add_reps_then_load')),
  notes            text,
  unique (routine_day_id, position),
  check (target_reps_max is null or target_reps_min is null or target_reps_max >= target_reps_min)
);

create table routine_exercise_sets (
  id                  uuid primary key default gen_random_uuid(),
  routine_exercise_id uuid not null references routine_exercises(id) on delete cascade,
  position            smallint not null,
  kind                text not null default 'working'
                      check (kind in ('warmup','working','drop','amrap','timed')),
  target_reps         smallint,
  target_duration_s   integer,
  target_load_kg      numeric(6,2),
  target_pct_1rm      numeric(5,2) check (target_pct_1rm between 0 and 100),
  rest_seconds        integer,
  unique (routine_exercise_id, position)
);
```

Scheduling (one row per user, because v1 is single-athlete):

```sql
create table schedules (
  user_id         uuid primary key references users(id) on delete cascade,
  mode            text not null default 'weekly' check (mode in ('weekly','rotation')),
  updated_at      timestamptz not null default now()
);

create table schedule_week (
  user_id     uuid not null references schedules(user_id) on delete cascade,
  weekday     smallint not null check (weekday between 0 and 6),   -- 0 = Sunday
  routine_day_id uuid not null references routine_days(id) on delete cascade,
  primary key (user_id, weekday)
);

create table schedule_rotation (
  user_id        uuid not null references schedules(user_id) on delete cascade,
  position       smallint not null,
  routine_day_id uuid not null references routine_days(id) on delete cascade,
  primary key (user_id, position)
);

create table schedule_overrides (
  user_id        uuid not null references users(id) on delete cascade,
  on_date        date not null,
  kind           text not null check (kind in ('workout','rest')),
  routine_day_id uuid references routine_days(id) on delete cascade,
  note           text,
  primary key (user_id, on_date),
  check ((kind = 'workout') = (routine_day_id is not null))
);
```

**Resolution order for "what is today":** `schedule_overrides` → `schedule_week` (weekly mode) → next undone entry in `schedule_rotation` → rest. Implemented once, in `internal/domain/training/resolve.go`, and tested against a table of ~30 cases.

---

## 6. Logged training

```sql
create table workout_sessions (
  id             uuid primary key default gen_random_uuid(),
  user_id        uuid not null references users(id) on delete cascade,
  local_date     date not null,                   -- the athlete's day, from users.timezone
  started_at     timestamptz,
  ended_at       timestamptz,
  status         text not null default 'in_progress'
                 check (status in ('planned','in_progress','completed','skipped')),
  -- snapshot of what was planned (nullable for freestyle sessions)
  routine_id     uuid references routines(id) on delete set null,
  routine_day_id uuid references routine_days(id) on delete set null,
  name           text not null,
  notes          text,
  bodyweight_kg  numeric(6,2),
  session_rpe    numeric(3,1) check (session_rpe between 1 and 10),
  volume_kg      numeric(10,2) not null default 0,   -- derived, materialised on completion
  working_sets   smallint not null default 0,
  load_srpe      numeric(10,2),                      -- derived; null when no RPE
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  version        integer not null default 1
);
create index workout_sessions_user_date on workout_sessions (user_id, local_date desc);
create index workout_sessions_open on workout_sessions (user_id, updated_at)
  where status = 'in_progress';

create table workout_exercises (
  id                uuid primary key default gen_random_uuid(),
  workout_session_id uuid not null references workout_sessions(id) on delete cascade,
  exercise_id       uuid not null references exercises(id),
  position          smallint not null,
  superset_group    smallint,
  rest_seconds      integer,
  target_sets       smallint,
  target_reps_min   smallint,
  target_reps_max   smallint,
  notes             text,
  unique (workout_session_id, position)
);

create table workout_sets (
  id                  uuid primary key default gen_random_uuid(),
  workout_exercise_id uuid not null references workout_exercises(id) on delete cascade,
  position            smallint not null,
  kind                text not null default 'working'
                      check (kind in ('warmup','working','drop','amrap','timed')),
  weight_kg           numeric(6,2) check (weight_kg >= 0),
  added_load_kg       numeric(6,2) check (added_load_kg >= 0),
  reps                smallint check (reps >= 0),
  reps_per_side       boolean not null default false,
  duration_s          integer check (duration_s >= 0),
  distance_m          numeric(9,2) check (distance_m >= 0),
  rir                 smallint check (rir between 0 and 10),
  rpe                 numeric(3,1) check (rpe between 1 and 10),
  is_completed        boolean not null default true,
  completed_at        timestamptz,
  e1rm_kg             numeric(6,2),               -- computed by domain.Epley, stored for query speed
  volume_kg           numeric(10,2),              -- 0 for timed sets
  is_pr               boolean not null default false,
  unique (workout_exercise_id, position),
  check (rir is null or rpe is null),             -- one effort scale per set
  check (duration_s is null or duration_s >= 0)
);
create index workout_sets_exercise on workout_sets (workout_exercise_id);
```

**PR ledger** — append-only, with supersession so a correction never loses history:

```sql
create table personal_records (
  id             uuid primary key default gen_random_uuid(),
  user_id        uuid not null references users(id) on delete cascade,
  exercise_id    uuid not null references exercises(id) on delete cascade,
  kind           text not null check (kind in ('e1rm','weight_for_reps','reps_at_weight','volume')),
  value          numeric(10,2) not null,
  reps           smallint,
  achieved_on    date not null,
  workout_set_id uuid references workout_sets(id) on delete set null,
  previous_id    uuid references personal_records(id) on delete set null,
  superseded_at  timestamptz,                     -- set when a correction invalidates this PR
  created_at     timestamptz not null default now()
);
create unique index personal_records_current on personal_records (user_id, exercise_id, kind)
  where superseded_at is null;
create index personal_records_ledger on personal_records (user_id, achieved_on desc);
```

The partial unique index is the invariant: **an exercise has exactly one current PR per kind.** AC-E5.3 is satisfied by a maintenance function that walks sets in `achieved_on` order and rewrites the ledger; it is called by `fitos-worker recompute --entity personal_records --exercise <id>` and automatically after a session edit.

---

## 7. Body measurements

> **Phase 2 note.** The initial migration ships `body_weight_entries`, a strict
> subset of this table (weight plus provenance). Fat percentage and girths are
> added in the measurements phase by an additive migration; no column is renamed.

```sql
create table body_measurements (
  id            uuid primary key default gen_random_uuid(),
  user_id       uuid not null references users(id) on delete cascade,
  measured_on   date not null,
  measured_at   timestamptz,
  weight_kg     numeric(6,2) check (weight_kg between 20 and 400),
  body_fat_pct  numeric(4,1) check (body_fat_pct between 1 and 70),
  waist_cm      numeric(5,1),
  chest_cm      numeric(5,1),
  arm_cm        numeric(5,1),
  thigh_cm      numeric(5,1),
  resting_hr    smallint check (resting_hr between 20 and 200),
  note          text,
  source        text not null default 'manual' check (source in ('manual','garmin')),
  source_key    text,                             -- Garmin weight sample id when source='garmin'
  source_updated_at timestamptz,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  version       integer not null default 1
);
create unique index body_measurements_manual_day on body_measurements (user_id, measured_on)
  where source = 'manual';
create unique index body_measurements_garmin_key on body_measurements (user_id, source_key)
  where source = 'garmin';
create index body_measurements_series on body_measurements (user_id, measured_on desc);
```

Manual and Garmin rows coexist. Display prefers `manual` on a given day; both are exportable. This is deliberate — auto-sync must never silently delete a weight the athlete typed.

---

## 8. Garmin integration

```sql
create table garmin_connections (
  id                    uuid primary key default gen_random_uuid(),
  user_id               uuid not null references users(id) on delete cascade,
  provider              text not null default 'garmin',     -- room for a second provider without a migration
  is_active             boolean not null default true,
  status                text not null default 'connected'
                        check (status in ('connected','needs_rekey','disabled','expired')),
  -- envelope encryption (security.md §5); the KEK is never in the DB
  api_key_ct            bytea not null,
  api_key_nonce         bytea not null,
  api_key_key_id        text not null,
  api_key_fingerprint   text not null,            -- '…' + last 4 chars, for display only
  key_expires_on        date,
  access_token_ct       bytea,
  access_token_nonce    bytea,
  access_token_key_id   text,
  access_token_expires_at timestamptz,
  display_name          text,                     -- from /userprofile-service/userprofile/settings
  timezone              text,
  last_success_at       timestamptz,
  last_attempt_at       timestamptz,
  last_error            text,
  consecutive_failures  smallint not null default 0,
  created_at            timestamptz not null default now(),
  updated_at            timestamptz not null default now()
);
-- v1 permits one active connection per user per provider; a second provider is additive (decisions.md D1)
create unique index garmin_connections_one_active
  on garmin_connections (user_id, provider) where is_active;

create table garmin_sync_runs (
  id            uuid primary key default gen_random_uuid(),
  connection_id uuid not null references garmin_connections(id) on delete cascade,
  kind          text not null check (kind in ('incremental','backfill','manual','reprocess')),
  window_start  date,
  window_end    date,
  status        text not null check (status in ('running','succeeded','partial','failed')),
  requests      integer not null default 0,
  rows_written  integer not null default 0,
  rows_skipped  integer not null default 0,
  started_at    timestamptz not null default now(),
  finished_at   timestamptz,
  error         text
);
create index garmin_sync_runs_recent on garmin_sync_runs (connection_id, started_at desc);

create table garmin_raw_payloads (
  id            bigserial primary key,
  user_id       uuid not null references users(id) on delete cascade,
  endpoint      text not null,                    -- path only, never a full URL with secrets
  external_key  text not null,                    -- e.g. '2026-10-26' or activity id
  http_status   smallint not null,
  payload_gz    bytea not null,                   -- null when http_status = 204
  payload_sha256 bytea not null,
  bytes         integer not null,
  status        text not null default 'ok' check (status in ('ok','invalid','quarantined')),
  error         text,
  fetched_at    timestamptz not null default now(),
  unique (user_id, endpoint, external_key, fetched_at)
);
create index garmin_raw_payloads_lookup on garmin_raw_payloads (user_id, endpoint, external_key, fetched_at desc);
create index garmin_raw_payloads_retention on garmin_raw_payloads (fetched_at);

create table garmin_activities (
  id                    uuid primary key default gen_random_uuid(),
  user_id               uuid not null references users(id) on delete cascade,
  garmin_activity_id    bigint not null,
  name                  text,
  activity_type         text,                     -- parent key, e.g. 'running'
  activity_subtype      text,
  event_type            text,
  started_at            timestamptz not null,
  local_date            date not null,
  timezone              text,
  duration_s            integer,                  -- timer time
  elapsed_s             integer,
  moving_s              integer,
  distance_m            numeric(10,2),
  elevation_gain_m      numeric(8,2),
  elevation_loss_m      numeric(8,2),
  avg_speed_mps         numeric(6,3),
  max_speed_mps         numeric(6,3),
  avg_pace_s_per_km     numeric(7,2),             -- derived, stored for sorting
  avg_hr                smallint,
  max_hr                smallint,
  calories              integer,
  avg_cadence           numeric(6,2),
  avg_power_w           numeric(7,2),
  norm_power_w          numeric(7,2),
  training_effect_aerobic   numeric(3,1),
  training_effect_anaerobic numeric(3,1),
  training_effect_label text,
  activity_training_load numeric(7,2),            -- Garmin's number, kept distinct from FitOS load
  tss                   numeric(7,2),
  intensity_factor      numeric(5,3),
  vo2max_value          numeric(4,1),
  avg_stride_length_m   numeric(5,3),
  avg_gct_ms            smallint,
  avg_vertical_osc_cm   numeric(5,2),
  perceived_effort      smallint,
  has_laps              boolean not null default false,
  raw_payload_id        bigint references garmin_raw_payloads(id) on delete set null,
  source_updated_at     timestamptz,
  created_at            timestamptz not null default now(),
  updated_at            timestamptz not null default now(),
  version               integer not null default 1,
  unique (user_id, garmin_activity_id)
);
create index garmin_activities_series on garmin_activities (user_id, started_at desc);
create index garmin_activities_type on garmin_activities (user_id, activity_type, started_at desc);

create table garmin_activity_laps (
  id          uuid primary key default gen_random_uuid(),
  activity_id uuid not null references garmin_activities(id) on delete cascade,
  lap_index   smallint not null,
  distance_m  numeric(10,2),
  duration_s  integer,
  avg_hr      smallint,
  max_hr      smallint,
  avg_pace_s_per_km numeric(7,2),
  elevation_gain_m  numeric(8,2),
  unique (activity_id, lap_index)
);

-- Phase 6, only if FIT parsing is enabled
create table garmin_activity_streams (
  activity_id uuid primary key references garmin_activities(id) on delete cascade,
  sample_rate_s smallint not null,
  channels    jsonb not null,                     -- { "heart_rate": [...], "pace": [...], ... }
  fit_sha256  bytea,
  created_at  timestamptz not null default now()
);
```

Per-day wellness, all nullable, one row per day:

```sql
create table daily_metrics (
  id                 uuid primary key default gen_random_uuid(),
  user_id            uuid not null references users(id) on delete cascade,
  local_date         date not null,
  -- movement
  steps              integer,
  step_goal          integer,
  distance_m         integer,
  floors_ascended    integer,
  -- energy
  total_kcal         numeric(8,1),
  active_kcal        numeric(8,1),
  bmr_kcal           numeric(8,1),
  -- heart
  resting_hr         smallint,
  min_hr             smallint,
  max_hr             smallint,
  hr_7d_avg_resting  smallint,
  -- intensity
  moderate_min       smallint,
  vigorous_min       smallint,
  intensity_goal_min smallint,
  -- stress
  stress_avg         smallint,
  stress_max         smallint,
  stress_rest_s      integer,
  stress_activity_s  integer,
  stress_low_s       integer,
  stress_medium_s    integer,
  stress_high_s      integer,
  stress_qualifier   text,
  -- body battery
  bb_charged         smallint,
  bb_drained         smallint,
  bb_highest         smallint,
  bb_lowest          smallint,
  bb_at_wake         smallint,
  bb_most_recent     smallint,
  -- respiration / spo2 / hydration
  spo2_avg           numeric(4,1),
  spo2_lowest        smallint,
  respiration_avg    numeric(4,1),
  hydration_ml       integer,
  hydration_goal_ml  integer,
  -- hrv summary
  hrv_last_night_ms  smallint,
  hrv_weekly_avg_ms  smallint,
  hrv_baseline_low   smallint,
  hrv_baseline_high  smallint,
  hrv_status         text,
  -- provenance
  source             text not null default 'garmin',
  source_updated_at  timestamptz,
  raw_payload_id     bigint references garmin_raw_payloads(id) on delete set null,
  updated_at         timestamptz not null default now(),
  unique (user_id, local_date)
);
create index daily_metrics_series on daily_metrics (user_id, local_date desc);

create table sleep_sessions (
  id                 uuid primary key default gen_random_uuid(),
  user_id            uuid not null references users(id) on delete cascade,
  local_date         date not null,               -- the wake day, as Garmin reports calendarDate
  started_at         timestamptz,
  ended_at           timestamptz,
  total_sleep_s      integer,
  nap_s              integer not null default 0,
  deep_s             integer,
  light_s            integer,
  rem_s              integer,
  awake_s            integer,
  unmeasurable_s     integer,
  time_in_bed_s      integer,
  efficiency         numeric(4,3),
  sleep_score        smallint,
  score_quality      text,
  feedback           text,
  insight            text,
  avg_hr             smallint,
  avg_stress         numeric(4,1),
  avg_spo2           numeric(4,1),
  lowest_spo2        smallint,
  avg_respiration    numeric(4,1),
  awake_count        smallint,
  breathing_disruption text,
  is_from_device     boolean,
  raw_payload_id     bigint references garmin_raw_payloads(id) on delete set null,
  source_updated_at  timestamptz,
  updated_at         timestamptz not null default now(),
  unique (user_id, local_date),
  constraint sleep_stages_le_total check (
    total_sleep_s is null or
    coalesce(deep_s,0) + coalesce(light_s,0) + coalesce(rem_s,0) <= total_sleep_s + 60
  )
);
create index sleep_sessions_series on sleep_sessions (user_id, local_date desc);

create table hrv_readings (
  id         bigserial primary key,
  user_id    uuid not null references users(id) on delete cascade,
  local_date date not null,
  at         timestamptz not null,
  hrv_ms     smallint not null,
  unique (user_id, at)
);
create index hrv_readings_series on hrv_readings (user_id, local_date);

create table body_battery_samples (
  id         bigserial primary key,
  user_id    uuid not null references users(id) on delete cascade,
  local_date date not null,
  at         timestamptz not null,
  level      smallint not null check (level between 0 and 100),
  status     text,
  unique (user_id, at)
);
create index body_battery_series on body_battery_samples (user_id, local_date);

create table stress_samples (
  id         bigserial primary key,
  user_id    uuid not null references users(id) on delete cascade,
  local_date date not null,
  at         timestamptz not null,
  level      smallint,
  unique (user_id, at)
);

create table hr_zones (
  id             uuid primary key default gen_random_uuid(),
  user_id        uuid not null references users(id) on delete cascade,
  sport          text not null,
  method         text,
  max_hr         smallint,
  resting_hr     smallint,
  lt_hr          smallint,
  zone1_floor    smallint,
  zone2_floor    smallint,
  zone3_floor    smallint,
  zone4_floor    smallint,
  zone5_floor    smallint,
  effective_from timestamptz not null default now(),
  created_at     timestamptz not null default now(),
  unique (user_id, sport, effective_from),
  constraint zones_monotonic check (
    zone1_floor is null or zone2_floor is null or
    (zone1_floor < zone2_floor and zone2_floor < zone3_floor
     and zone3_floor < zone4_floor and zone4_floor < zone5_floor)
  )
);

create table training_goals (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references users(id) on delete cascade,
  kind       text not null check (kind in ('weight','weekly_volume','weekly_distance','body_fat')),
  value      numeric(9,2) not null,
  unit       text not null,
  starts_on  date not null,
  ends_on    date,
  created_at timestamptz not null default now()
);
```

---

## 9. Derived analytics

Both tables are recomputable from facts. They exist for query speed and for the AI tools' bounded reads.

```sql
create table daily_load (
  user_id          uuid not null references users(id) on delete cascade,
  local_date       date not null,
  strength_load    numeric(10,2) not null default 0,
  cardio_load      numeric(10,2) not null default 0,
  total_load       numeric(10,2) not null default 0,
  acute_load       numeric(10,2),                 -- 7-day mean
  chronic_load     numeric(10,2),                 -- 28-day mean
  acwr             numeric(5,3),
  load_confidence  text not null default 'high' check (load_confidence in ('high','low')),
  computed_at      timestamptz not null default now(),
  primary key (user_id, local_date)
);

create table readiness_daily (
  user_id        uuid not null references users(id) on delete cascade,
  local_date     date not null,
  score          smallint check (score between 0 and 100),
  confidence     text not null check (confidence in ('high','medium','low')),
  components     jsonb not null,                  -- { sleep_score: {raw, norm, weight, present}, ... }
  model_version  text not null,                   -- 'readiness-v1'
  computed_at    timestamptz not null default now(),
  primary key (user_id, local_date)
);
```

`components` is `jsonb` on purpose: the readiness model will be tuned, and its inputs must remain inspectable per historical day even after a formula change. `model_version` is how the UI says "computed with readiness-v1".

---

## 10. AI

```sql
create table ai_conversations (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references users(id) on delete cascade,
  title      text,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  archived_at timestamptz
);

create table ai_messages (
  id              uuid primary key default gen_random_uuid(),
  conversation_id uuid not null references ai_conversations(id) on delete cascade,
  role            text not null check (role in ('system','user','assistant','tool')),
  content_md      text,
  tool_call_name  text,
  tool_call_args  jsonb,
  citations       jsonb not null default '[]'::jsonb,   -- [{tool, args_hash, row_range}]
  tokens_in       integer,
  tokens_out      integer,
  created_at      timestamptz not null default now()
);
create index ai_messages_thread on ai_messages (conversation_id, created_at);

create table ai_runs (
  id            uuid primary key default gen_random_uuid(),
  user_id       uuid not null references users(id) on delete cascade,
  kind          text not null check (kind in ('chat','weekly_report','plan_proposal','debrief')),
  status        text not null default 'running'
                check (status in ('running','succeeded','failed','budget_exhausted','invalid_output')),
  provider      text,
  model         text,
  prompt_version text not null,                   -- 'chat-v1', 'report-v1'
  tokens_in     integer,
  tokens_out    integer,
  cost_usd      numeric(10,6),
  error         text,
  started_at    timestamptz not null default now(),
  finished_at   timestamptz
);
create index ai_runs_recent on ai_runs (user_id, started_at desc);

create table ai_tool_invocations (
  id             bigserial primary key,
  ai_run_id      uuid not null references ai_runs(id) on delete cascade,
  tool_name      text not null,
  arguments      jsonb not null,
  args_hash      bytea not null,                  -- cited by ai_messages.citations
  row_count      integer,
  duration_ms    integer,
  ok             boolean not null default true,
  error          text,
  created_at     timestamptz not null default now()
);

create table ai_reports (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid not null references users(id) on delete cascade,
  week_start      date not null,                  -- ISO Monday
  week_end        date not null,
  status          text not null default 'draft'
                  check (status in ('draft','published','validation_failed','superseded')),
  metrics         jsonb not null,                 -- deterministic ReportMetrics
  narrative_md    text,
  narrative_source text check (narrative_source in ('model','template')),
  model           text,
  validation      jsonb,                          -- {ok, missing:[], extra:[]}
  ai_run_id       uuid references ai_runs(id) on delete set null,
  created_at      timestamptz not null default now(),
  published_at    timestamptz,
  unique (user_id, week_start)                    -- one live report per week; regeneration supersedes
);

create table ai_plan_proposals (
  id          uuid primary key default gen_random_uuid(),
  user_id     uuid not null references users(id) on delete cascade,
  week_start  date not null,
  rationale_md text,
  status      text not null default 'proposed'
              check (status in ('proposed','partially_accepted','accepted','rejected','superseded','invalid')),
  ai_run_id   uuid references ai_runs(id) on delete set null,
  created_at  timestamptz not null default now(),
  decided_at  timestamptz,
  decision_note text
);

create table ai_plan_proposal_days (
  id          uuid primary key default gen_random_uuid(),
  proposal_id uuid not null references ai_plan_proposals(id) on delete cascade,
  day_index   smallint not null check (day_index between 1 and 7),
  name        text not null,
  is_rest     boolean not null default false,
  accepted    boolean,
  unique (proposal_id, day_index)
);

create table ai_plan_proposal_exercises (
  id              uuid primary key default gen_random_uuid(),
  proposal_day_id uuid not null references ai_plan_proposal_days(id) on delete cascade,
  exercise_id     uuid not null references exercises(id),   -- validated before display (AC-E12.5)
  position        smallint not null,
  target_sets     smallint,
  target_reps_min smallint,
  target_reps_max smallint,
  target_load_kg  numeric(6,2),
  target_rpe      numeric(3,1),
  rationale       text,
  accepted        boolean,
  previous_target jsonb,                          -- snapshot for the diff view
  unique (proposal_day_id, position)
);

create table ai_usage_daily (
  user_id    uuid not null references users(id) on delete cascade,
  usage_date date not null,
  tokens_in  bigint not null default 0,
  tokens_out bigint not null default 0,
  cost_usd   numeric(10,4) not null default 0,
  primary key (user_id, usage_date)
);

alter table routine_versions
  add constraint routine_versions_proposal_fk
  foreign key (proposal_id) references ai_plan_proposals(id) on delete set null;
```

Storing `previous_target` on the proposal row makes the diff a read, not a re-computation, and makes the accepted baseline auditable even after the routine moves on.

---

## 11. Indexes and query patterns that drove the design

| Query | Table | Index |
|---|---|---|
| Today screen: current routine day + last loads per exercise | `routine_versions`, `routine_exercises`, `workout_sets` | `routine_versions_one_current`; `workout_sets_exercise` |
| History list (50 rows, paged) | `workout_sessions` | `workout_sessions_user_date` |
| e1RM chart for one exercise, 2 years | `workout_sets` | join via `workout_exercises.exercise_id` → needs `create index workout_exercises_exercise on workout_exercises (exercise_id);` |
| Recovery view, 90 days | `daily_metrics`, `sleep_sessions` | `(user_id, local_date desc)` |
| Activity list filtered by type | `garmin_activities` | `garmin_activities_type` |
| AI tool: 84 points of exercise history | any | bounded by `limit` in the repository, not just the tool schema |
| Readiness recompute for a date range | `daily_metrics` + `sleep_sessions` + `daily_load` | PK lookups |
| Job claim | `jobs` | `jobs_ready` partial index + `skip locked` |

Missing index to add in the first migration, stated explicitly so it is not forgotten:

```sql
create index workout_exercises_exercise on workout_exercises (exercise_id);
create index workout_exercises_session on workout_exercises (workout_session_id);
```

---

## 12. Reconciliation jobs

| Job | Cadence | What it recomputes | Why it exists |
|---|---|---|---|
| `recompute.session` | on session create/edit/delete | `workout_sessions.volume_kg`, `working_sets`, `load_srpe`; `workout_sets.e1rm_kg`, `volume_kg` | Materialised values must never drift from sets |
| `recompute.prs` | after `recompute.session`, scoped to the exercise | `personal_records` ledger | AC-E5.3 |
| `recompute.daily_load` | nightly + after any session/training change | `daily_load` | Rolling windows are expensive per request |
| `recompute.readiness` | nightly + after a sync writes health data | `readiness_daily` | Model versioning and confidence |
| `garmin.backfill_gaps` | nightly | missing dates in the last 365 days | Garmin sometimes returns 204 for a day that later has data |
| `retention.raw_payloads` | daily | delete rows past `GARMIN_RAW_RETENTION_DAYS` | Disk control |
| `retention.sessions` | daily | delete expired `user_sessions`, `jobs`, `ai_tool_invocations` older than 180 days | Hygiene |

All are idempotent and safe to run concurrently with user traffic.

---

## 13. Growth estimates

| Table | Rows/year (one athlete) | Notes |
|---|---|---|
| `workout_sessions` | ~200 | 4/week |
| `workout_exercises` | ~1,400 | 7 per session |
| `workout_sets` | ~21,000 | 15 per exercise |
| `personal_records` | ~300 | |
| `garmin_activities` | ~250 | |
| `daily_metrics` | 365 | |
| `sleep_sessions` | 365 | |
| `hrv_readings` | ~180,000 | one sample per ~3 min, 10 h/night |
| `body_battery_samples` | ~105,000 | ~2 min resolution when present |
| `stress_samples` | ~105,000 | |
| `garmin_raw_payloads` | ~9,000 blobs | ~40 KB gzipped each → ~360 MB/year before retention |

**The sample tables dominate.** At 10 years they would be ~4 M rows each — fine for Postgres with the right index, but the raw-payload archive is the real disk risk. Retention is therefore **disabled by default** (`GARMIN_RAW_RETENTION_DAYS=0`) until Garmin's terms are reviewed ([decisions.md](./decisions.md) D4), and the decision to keep samples at full resolution vs downsampling after 180 days is still open. A downsampling job that keeps 15-minute means older than 180 days would cut these tables by ~95% with no analytical loss for the views FitOS ships.

---

## 14. Export format (E13)

One ZIP:

```
export/
  manifest.json          { "schema_version": 1, "exported_at": "...", "app_version": "0.1.0",
                           "tables": [ {"name": "...", "rows": 1234, "sha256": "..."} ] }
  json/
    users.json           (secrets removed)
    exercises.json
    routines.json
    workouts.json
    workout_sets.json
    body_measurements.json
    daily_metrics.json
    sleep_sessions.json
    garmin_activities.json
    ai_reports.json
  csv/
    sets.csv             one row per set, flat, documented columns
    workouts.csv
    activities.csv
    daily_metrics.csv
    sleep.csv
    bodyweight.csv
  README.txt             column dictionary for every CSV
```

Rules: no passwords, no TOTP secrets, no Garmin key, no access tokens, no AI provider key. `manifest.json` carries per-table row counts and checksums so AC-E13.2 can be verified mechanically.

---

## 15. Data-model acceptance criteria

| # | Criterion | Status |
|---|---|---|
| D-1 | Every Garmin metric referenced in the UI has a nullable column with a documented source endpoint | Met (§8) |
| D-2 | No derived value can be edited directly; all are recomputable | Met (§12) |
| D-3 | Editing a routine cannot alter logged history | Met (§5, versioning) |
| D-4 | A session edit cannot leave an orphan PR | Met (§6, partial unique index + reconciliation) |
| D-5 | Manual and auto-synced bodyweight coexist without data loss | Met (§7) |
| D-6 | Every external row is traceable to the archived payload that produced it | Met (`raw_payload_id`, `source_updated_at`) |
| D-7 | Secrets are absent from the database in plaintext | Met (`*_ct`, `*_nonce`, `*_key_id` only) |
| D-8 | Size at 10 years is bounded and documented | Met (§13) |
