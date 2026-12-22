-- SPDX-License-Identifier: AGPL-3.0-or-later

-- A logged session keeps a snapshot of the targets it was started from, so the
-- plan can change without rewriting what the athlete was asked to do.
--
-- Separate migration rather than an edit to 0003: applied migrations are
-- checksummed, and editing one is an error by design.

alter table workout_exercises add column if not exists target_sets smallint;
alter table workout_exercises add column if not exists target_reps_min smallint;
alter table workout_exercises add column if not exists target_reps_max smallint;
alter table workout_exercises add column if not exists target_weight_kg numeric(6, 2);
