-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Phase 8: a reliable workout timer.
--
-- The client never owns the duration: it is projected from server timestamps.
-- A session accumulates active time in segments, so pause/resume cannot
-- double-count and a closed browser cannot lose time.
--
--   in progress: elapsed = accumulated_active_seconds + (now() - active_segment_started_at)
--   paused:      elapsed = accumulated_active_seconds
--   completed:   elapsed = duration_seconds
--
-- Existing columns are reused: started_at and ended_at already existed, so the
-- new state lives beside them instead of duplicating them.

alter table workout_sessions drop constraint workout_sessions_status_check;

alter table workout_sessions
  add constraint workout_sessions_status_check
  check (status in ('planned', 'in_progress', 'paused', 'completed', 'skipped', 'discarded'));

alter table workout_sessions
  add column paused_at timestamptz,
  add column active_segment_started_at timestamptz,
  add column accumulated_active_seconds bigint not null default 0
    check (accumulated_active_seconds >= 0),
  add column duration_seconds bigint check (duration_seconds >= 0);

-- Historical completed sessions: duration is derivable when both timestamps
-- exist. Where they do not, the duration stays null rather than being invented,
-- and the UI shows "not recorded".
update workout_sessions
set duration_seconds = greatest(0, floor(extract(epoch from (ended_at - started_at)))::bigint)
where status = 'completed'
  and duration_seconds is null
  and started_at is not null
  and ended_at is not null;

-- Sessions that were open before this migration get a defined segment origin.
update workout_sessions
set active_segment_started_at = coalesce(started_at, created_at, now())
where status = 'in_progress' and active_segment_started_at is null;

-- One live session per account. Without this, a double click or two tabs could
-- start two timers and the duration of both would be wrong.
create unique index workout_sessions_one_live
  on workout_sessions (user_id) where status in ('in_progress', 'paused');

-- The active-session lookup and the history list both go through this.
create index workout_sessions_live_lookup
  on workout_sessions (user_id, updated_at desc) where status in ('in_progress', 'paused');
