-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Let a plan contain running days.
--
-- A routine models strength work (ordered exercises with targets); a run is not
-- an exercise, so a running day is a calendar pin instead: kind 'run' with a
-- short label such as "Easy run · 8 km". Approving an AI plan writes both — the
-- routine for the gym days and these pins for the runs (docs/ai.md §10).

alter table schedule_overrides drop constraint schedule_overrides_kind_check;
alter table schedule_overrides drop constraint schedule_overrides_check;

alter table schedule_overrides
  add column label text;

alter table schedule_overrides
  add constraint schedule_overrides_kind_check
  check (kind in ('workout', 'rest', 'run'));

-- A workout points at a routine day; a rest or run day does not, and a run needs
-- a label so the calendar can say what the run is.
alter table schedule_overrides
  add constraint schedule_overrides_check
  check (
    ((kind = 'workout') = (routine_id is not null))
    and (kind <> 'run' or (label is not null and length(btrim(label)) > 0))
  );
