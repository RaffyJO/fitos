-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Phase 4: Garmin Connect Personal API integration.
--
-- See docs/garmin-integration.md for the verified contract. Nothing here depends
-- on a field that the official specification does not declare.

create table garmin_connections (
  id                 uuid primary key default gen_random_uuid(),
  user_id            uuid not null references users(id) on delete cascade,
  provider           text not null default 'garmin',
  -- Envelope-encrypted with the instance key; the AAD binds user id and purpose,
  -- so a ciphertext copied to another account cannot be opened.
  api_key_enc        bytea not null,
  key_id             text not null,
  key_last4          text,
  access_token_enc   bytea,
  token_expires_at   timestamptz,
  status             text not null default 'connected'
                     check (status in ('connected', 'needs_rekey', 'error', 'disconnected')),
  last_error         text,
  last_synced_at     timestamptz,
  activities_synced_at timestamptz,
  health_synced_through date,
  is_active          boolean not null default true,
  created_at         timestamptz not null default now(),
  updated_at         timestamptz not null default now()
);

-- v1: one active connection per user per provider; a second provider is additive.
create unique index garmin_connections_one_active
  on garmin_connections (user_id, provider) where is_active;

create table garmin_sync_runs (
  id            uuid primary key default gen_random_uuid(),
  connection_id uuid not null references garmin_connections(id) on delete cascade,
  user_id       uuid not null references users(id) on delete cascade,
  kind          text not null check (kind in ('incremental', 'backfill')),
  status        text not null check (status in ('running', 'succeeded', 'partial', 'failed', 'skipped')),
  started_at    timestamptz not null default now(),
  finished_at   timestamptz,
  stats         jsonb not null default '{}'::jsonb,
  error_code    text,
  error_detail  text
);
create index garmin_sync_runs_recent on garmin_sync_runs (user_id, started_at desc);
-- One running run per connection: a second job cannot start while one is live.
create unique index garmin_sync_runs_one_running
  on garmin_sync_runs (connection_id) where status = 'running';

create table garmin_activities (
  id                 uuid primary key default gen_random_uuid(),
  user_id            uuid not null references users(id) on delete cascade,
  activity_id        bigint not null,
  name               text,
  type_key           text,
  event_type_key     text,
  start_time_gmt     timestamptz,
  start_time_local   timestamp,
  local_date         date,
  local_date_source  text check (local_date_source in ('start_time_local', 'start_time_gmt', 'begin_timestamp')),
  duration_s         double precision,
  elapsed_s          double precision,
  moving_s           double precision,
  distance_m         double precision,
  calories           double precision,
  avg_hr             double precision,
  max_hr             double precision,
  avg_power          double precision,
  max_power          double precision,
  norm_power         double precision,
  elevation_gain_m   double precision,
  steps              bigint,
  aerobic_te         double precision,
  anaerobic_te       double precision,
  tss                double precision,
  vo2max             double precision,
  manufacturer       text,
  lap_count          integer,
  detail_synced_at   timestamptz,
  synced_at          timestamptz not null default now(),
  created_at         timestamptz not null default now(),
  unique (user_id, activity_id)
);
create index garmin_activities_date on garmin_activities (user_id, local_date desc);
create index garmin_activities_detail_pending
  on garmin_activities (user_id, start_time_gmt desc) where detail_synced_at is null;

create table garmin_activity_laps (
  id             uuid primary key default gen_random_uuid(),
  activity_row_id uuid not null references garmin_activities(id) on delete cascade,
  lap_index      smallint not null,
  start_time_gmt timestamptz,
  distance_m     double precision,
  duration_s     double precision,
  avg_hr         double precision,
  max_hr         double precision,
  avg_power      double precision,
  unique (activity_row_id, lap_index)
);

-- Daily health. Nullable everywhere: a day without a watch must be stored as
-- "not measured", never as zero.
create table daily_metrics (
  user_id                    uuid not null references users(id) on delete cascade,
  metric_date                date not null,
  steps                      integer,
  step_goal                  integer,
  distance_m                 double precision,
  total_calories             double precision,
  active_calories            double precision,
  bmr_calories               double precision,
  resting_hr                 integer,
  min_hr                     integer,
  max_hr                     integer,
  avg_stress                 integer,
  max_stress                 integer,
  stress_qualifier           text,
  body_battery_charged       integer,
  body_battery_drained       integer,
  body_battery_highest       integer,
  body_battery_lowest        integer,
  body_battery_at_wake       integer,
  spo2_avg                   double precision,
  spo2_lowest                integer,
  respiration_avg            double precision,
  moderate_intensity_minutes integer,
  vigorous_intensity_minutes integer,
  floors_ascended            integer,
  hydration_ml               double precision,
  source                     text not null default 'garmin',
  synced_at                  timestamptz not null default now(),
  primary key (user_id, metric_date)
);

create table sleep_sessions (
  user_id         uuid not null references users(id) on delete cascade,
  sleep_date      date not null,
  start_gmt       timestamptz,
  end_gmt         timestamptz,
  total_s         integer,
  nap_s           integer,
  deep_s          integer,
  light_s         integer,
  rem_s           integer,
  awake_s         integer,
  awake_count     integer,
  avg_hr          double precision,
  avg_spo2        double precision,
  lowest_spo2     integer,
  avg_respiration double precision,
  avg_stress      double precision,
  source          text not null default 'garmin',
  synced_at       timestamptz not null default now(),
  primary key (user_id, sleep_date)
);

create table hrv_readings (
  user_id                uuid not null references users(id) on delete cascade,
  hrv_date               date not null,
  last_night_avg         integer,
  weekly_avg             integer,
  last_night_5min_high   integer,
  baseline_low_upper     integer,
  baseline_balanced_low  integer,
  baseline_balanced_upper integer,
  status                 text,
  feedback               text,
  synced_at              timestamptz not null default now(),
  primary key (user_id, hrv_date)
);

-- Durable job queue for the worker. Claims use FOR UPDATE SKIP LOCKED.
create table jobs (
  id           uuid primary key default gen_random_uuid(),
  kind         text not null,
  payload      jsonb not null default '{}'::jsonb,
  status       text not null default 'queued'
               check (status in ('queued', 'running', 'succeeded', 'failed', 'cancelled')),
  run_after    timestamptz not null default now(),
  attempts     integer not null default 0,
  max_attempts integer not null default 3,
  locked_at    timestamptz,
  locked_by    text,
  last_error   text,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now()
);
create index jobs_ready on jobs (run_after) where status = 'queued';
create index jobs_stale on jobs (locked_at) where status = 'running';

-- Weight measured by Garmin is stored in the same series as manual entries,
-- distinguished by source.
alter table body_weight_entries
  drop constraint if exists body_weight_entries_source_check;
alter table body_weight_entries
  add constraint body_weight_entries_source_check
  check (source in ('manual', 'garmin'));
