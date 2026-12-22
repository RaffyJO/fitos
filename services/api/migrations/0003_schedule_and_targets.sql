-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Phase 3: scheduling, target load, and decoupling logged sessions from
-- versioned routine days.
--
-- Why the decoupling: a routine edit creates a new routine_version, which
-- creates new routine_days rows. A past workout must not point at a row that
-- may be superseded, so a session stores the routine id and the day's position,
-- and keeps its own snapshot of the exercises in workout_exercises.

alter table workout_sessions drop column if exists routine_day_id;
alter table workout_sessions add column if not exists routine_day_position smallint;

alter table routine_exercises add column if not exists target_weight_kg numeric(6, 2)
  check (target_weight_kg is null or target_weight_kg >= 0);

-- Weekly plan, rotation, and per-date overrides.
-- Both reference a routine by id + day position so they survive new versions.
create table schedules (
  user_id    uuid primary key references users(id) on delete cascade,
  mode       text not null default 'weekly' check (mode in ('weekly', 'rotation')),
  updated_at timestamptz not null default now()
);

create table schedule_week (
  user_id      uuid not null references users(id) on delete cascade,
  weekday      smallint not null check (weekday between 0 and 6),
  routine_id   uuid not null references routines(id) on delete cascade,
  day_position smallint not null default 0 check (day_position >= 0),
  primary key (user_id, weekday)
);

create table schedule_rotation (
  user_id      uuid not null references users(id) on delete cascade,
  position     smallint not null check (position >= 0),
  routine_id   uuid not null references routines(id) on delete cascade,
  day_position smallint not null default 0 check (day_position >= 0),
  primary key (user_id, position)
);

create table schedule_overrides (
  user_id      uuid not null references users(id) on delete cascade,
  on_date      date not null,
  kind         text not null check (kind in ('workout', 'rest')),
  routine_id   uuid references routines(id) on delete cascade,
  day_position smallint,
  primary key (user_id, on_date),
  check ((kind = 'workout') = (routine_id is not null))
);

-- Statistics read completed sessions by date.
create index if not exists workout_sessions_completed
  on workout_sessions (user_id, local_date desc) where status = 'completed';

create index if not exists workout_sessions_routine
  on workout_sessions (user_id, routine_id) where routine_id is not null;
