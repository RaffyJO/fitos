-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Initial schema for FitOS.
--
-- Scope (Phase 2): identity, per-user settings, invites, sessions, audit, the
-- exercise catalogue, routines, logged training and body weight.
--
-- Deliberate omissions, added in later phases:
--   * Garmin tables (waiting on the terms review, docs/decisions.md D4)
--   * AI tables (docs/architecture.md §7)
--
-- Naming note: the design document calls the body-composition table
-- `body_measurements`. Phase 2 only needs weight, so the table is a strict
-- subset named `body_weight_entries`; widening it later is an additive
-- migration.

create extension if not exists citext;

-- ------------------------------------------------------------------ identity

create table users (
  id                uuid primary key default gen_random_uuid(),
  email             citext not null unique,
  display_name      text not null check (length(display_name) between 1 and 80),
  password_hash     text not null,
  role              text not null default 'member' check (role in ('owner', 'member')),
  status            text not null default 'active' check (status in ('active', 'disabled')),
  totp_secret_enc   bytea,
  totp_confirmed_at timestamptz,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now(),
  version           integer not null default 1
);

-- Exactly one instance owner. The first registered account takes the role.
create unique index users_one_owner on users ((true)) where role = 'owner';

create table user_settings (
  user_id              uuid primary key references users(id) on delete cascade,
  unit_system          text not null default 'metric' check (unit_system in ('metric', 'imperial')),
  timezone             text not null default 'UTC',
  week_starts_on       smallint not null default 1 check (week_starts_on between 0 and 6),
  locale               text not null default 'en',
  default_rest_seconds integer not null default 120 check (default_rest_seconds between 0 and 1800),
  effort_scale         text not null default 'none' check (effort_scale in ('none', 'rir', 'rpe')),
  sex_for_load_model   text check (sex_for_load_model in ('male', 'female', 'neutral')),
  updated_at           timestamptz not null default now(),
  version              integer not null default 1
);

create table invites (
  id         uuid primary key default gen_random_uuid(),
  code_hash  bytea not null unique,
  label      text,
  created_by uuid not null references users(id) on delete cascade,
  expires_at timestamptz not null,
  used_at    timestamptz,
  used_by    uuid references users(id) on delete set null,
  created_at timestamptz not null default now()
);
create index invites_open on invites (expires_at) where used_at is null;

create table user_sessions (
  id           uuid primary key default gen_random_uuid(),
  user_id      uuid not null references users(id) on delete cascade,
  token_hash   bytea not null unique,
  user_agent   text,
  ip_hash      bytea,
  created_at   timestamptz not null default now(),
  last_seen_at timestamptz not null default now(),
  expires_at   timestamptz not null,
  revoked_at   timestamptz
);
create index user_sessions_active on user_sessions (user_id, expires_at desc) where revoked_at is null;
create index user_sessions_expiry on user_sessions (expires_at) where revoked_at is null;

create table audit_log (
  id         bigint generated always as identity primary key,
  user_id    uuid references users(id) on delete set null,
  action     text not null,
  entity     text,
  entity_id  text,
  ip_hash    bytea,
  meta       jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now()
);
create index audit_log_recent on audit_log (created_at desc);
create index audit_log_action on audit_log (action, created_at desc);

-- ---------------------------------------------------------------- catalogue

create table muscles (
  id     smallint generated always as identity primary key,
  slug   text not null unique,
  name   text not null,
  region text not null check (region in ('chest', 'back', 'shoulders', 'arms', 'legs', 'core', 'full-body'))
);

create table equipment (
  id       smallint generated always as identity primary key,
  slug     text not null unique,
  name     text not null,
  category text not null check (category in ('free-weight', 'machine', 'bodyweight', 'accessory', 'cardio'))
);

create table exercises (
  id               uuid primary key default gen_random_uuid(),
  user_id          uuid references users(id) on delete cascade,   -- null = shared seed catalogue
  slug             text not null,
  name             text not null check (length(name) between 1 and 120),
  category         text not null default 'strength'
                   check (category in ('strength', 'cardio', 'mobility', 'carry')),
  movement_pattern text check (movement_pattern in
                     ('squat', 'hinge', 'lunge', 'push-horizontal', 'push-vertical',
                      'pull-horizontal', 'pull-vertical', 'carry', 'rotation', 'isolation', 'conditioning')),
  mechanic         text check (mechanic in ('compound', 'isolation')),
  difficulty       text check (difficulty in ('beginner', 'intermediate', 'advanced')),
  is_unilateral    boolean not null default false,
  is_timed         boolean not null default false,
  uses_bodyweight  boolean not null default false,
  instructions_md  text not null default '',
  source           text not null default 'custom' check (source in ('seed', 'custom', 'imported')),
  license          text not null default 'unknown',
  archived_at      timestamptz,
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  version          integer not null default 1,
  search_tsv       tsvector generated always as
                     (to_tsvector('simple', coalesce(name, '') || ' ' || coalesce(slug, ''))) stored
);

-- A slug is unique among the shared catalogue and, separately, among one user's own exercises.
create unique index exercises_slug_global on exercises (slug) where user_id is null;
create unique index exercises_slug_user on exercises (user_id, slug) where user_id is not null;
create index exercises_search on exercises using gin (search_tsv);
create index exercises_filter on exercises (category, movement_pattern) where archived_at is null;

create table exercise_muscles (
  exercise_id uuid not null references exercises(id) on delete cascade,
  muscle_id   smallint not null references muscles(id),
  role        text not null check (role in ('primary', 'secondary')),
  weight      numeric(3, 2) not null default 1.0 check (weight > 0 and weight <= 1),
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

-- -------------------------------------------------------------------- plans

create table routines (
  id          uuid primary key default gen_random_uuid(),
  user_id     uuid not null references users(id) on delete cascade,
  name        text not null check (length(name) between 1 and 120),
  goal        text,
  archived_at timestamptz,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);
create index routines_user on routines (user_id) where archived_at is null;

create table routine_versions (
  id           uuid primary key default gen_random_uuid(),
  routine_id   uuid not null references routines(id) on delete cascade,
  version_no   integer not null check (version_no > 0),
  is_current   boolean not null default true,
  created_from text not null default 'manual' check (created_from in ('manual', 'import', 'ai_proposal')),
  notes        text,
  created_at   timestamptz not null default now(),
  unique (routine_id, version_no)
);
create unique index routine_versions_one_current on routine_versions (routine_id) where is_current;

create table routine_days (
  id                 uuid primary key default gen_random_uuid(),
  routine_version_id uuid not null references routine_versions(id) on delete cascade,
  position           smallint not null check (position >= 0),
  name               text not null,
  is_deload          boolean not null default false,
  unique (routine_version_id, position)
);

create table routine_exercises (
  id               uuid primary key default gen_random_uuid(),
  routine_day_id   uuid not null references routine_days(id) on delete cascade,
  exercise_id      uuid not null references exercises(id),
  position         smallint not null check (position >= 0),
  superset_group   smallint,
  rest_seconds     integer check (rest_seconds between 0 and 1800),
  target_sets      smallint check (target_sets between 1 and 20),
  target_reps_min  smallint check (target_reps_min between 1 and 200),
  target_reps_max  smallint check (target_reps_max between 1 and 200),
  target_rpe       numeric(3, 1) check (target_rpe between 1 and 10),
  notes            text,
  unique (routine_day_id, position),
  check (target_reps_max is null or target_reps_min is null or target_reps_max >= target_reps_min)
);

create table routine_exercise_sets (
  id                  uuid primary key default gen_random_uuid(),
  routine_exercise_id uuid not null references routine_exercises(id) on delete cascade,
  position            smallint not null check (position >= 0),
  kind                text not null default 'working'
                      check (kind in ('warmup', 'working', 'drop', 'amrap', 'timed')),
  target_reps         smallint check (target_reps between 0 and 200),
  target_duration_s   integer check (target_duration_s >= 0),
  target_load_kg      numeric(6, 2) check (target_load_kg >= 0),
  rest_seconds        integer check (rest_seconds between 0 and 1800),
  unique (routine_exercise_id, position)
);

-- ------------------------------------------------------------------ training

create table workout_sessions (
  id             uuid primary key default gen_random_uuid(),
  user_id        uuid not null references users(id) on delete cascade,
  local_date     date not null,
  started_at     timestamptz,
  ended_at       timestamptz,
  status         text not null default 'in_progress'
                 check (status in ('planned', 'in_progress', 'completed', 'skipped')),
  routine_id     uuid references routines(id) on delete set null,
  routine_day_id uuid references routine_days(id) on delete set null,
  name           text not null,
  notes          text,
  bodyweight_kg  numeric(6, 2) check (bodyweight_kg between 20 and 400),
  session_rpe    numeric(3, 1) check (session_rpe between 1 and 10),
  volume_kg      numeric(10, 2) not null default 0,
  working_sets   smallint not null default 0,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  version        integer not null default 1,
  check (ended_at is null or started_at is null or ended_at >= started_at)
);
create index workout_sessions_user_date on workout_sessions (user_id, local_date desc);
create index workout_sessions_open on workout_sessions (user_id, updated_at) where status = 'in_progress';

create table workout_exercises (
  id                 uuid primary key default gen_random_uuid(),
  workout_session_id uuid not null references workout_sessions(id) on delete cascade,
  exercise_id        uuid not null references exercises(id),
  position           smallint not null check (position >= 0),
  superset_group     smallint,
  rest_seconds       integer check (rest_seconds between 0 and 1800),
  notes              text,
  unique (workout_session_id, position)
);
create index workout_exercises_session on workout_exercises (workout_session_id);
create index workout_exercises_exercise on workout_exercises (exercise_id);

create table workout_sets (
  id                  uuid primary key default gen_random_uuid(),
  workout_exercise_id uuid not null references workout_exercises(id) on delete cascade,
  position            smallint not null check (position >= 0),
  kind                text not null default 'working'
                      check (kind in ('warmup', 'working', 'drop', 'amrap', 'timed')),
  weight_kg           numeric(6, 2) check (weight_kg >= 0),
  added_load_kg       numeric(6, 2) check (added_load_kg >= 0),
  reps                smallint check (reps between 0 and 200),
  reps_per_side       boolean not null default false,
  duration_s          integer check (duration_s >= 0),
  distance_m          numeric(9, 2) check (distance_m >= 0),
  rir                 smallint check (rir between 0 and 10),
  rpe                 numeric(3, 1) check (rpe between 1 and 10),
  is_completed        boolean not null default true,
  completed_at        timestamptz,
  e1rm_kg             numeric(6, 2) check (e1rm_kg >= 0),
  volume_kg           numeric(10, 2) check (volume_kg >= 0),
  is_pr               boolean not null default false,
  unique (workout_exercise_id, position),
  check (rir is null or rpe is null)
);
create index workout_sets_exercise on workout_sets (workout_exercise_id);

create table body_weight_entries (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references users(id) on delete cascade,
  measured_on date not null,
  weight_kg  numeric(6, 2) not null check (weight_kg between 20 and 400),
  note       text,
  source     text not null default 'manual' check (source in ('manual', 'garmin')),
  source_key text,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  version    integer not null default 1
);
create unique index body_weight_manual_day on body_weight_entries (user_id, measured_on) where source = 'manual';
create unique index body_weight_source_key on body_weight_entries (user_id, source_key) where source_key is not null;
create index body_weight_series on body_weight_entries (user_id, measured_on desc);
