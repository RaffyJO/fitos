-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Muscle groups for the workout summary and the share cards.
--
-- The catalogue had movement patterns but no muscles, so "muscles trained" could
-- not be answered without inventing it in the client. Two arrays, backfilled for
-- the seeded catalogue, keep the mapping explicit and editable:
--
--   primary_muscles   the muscles that do the work
--   secondary_muscles muscles that assist
--
-- These are coaching labels for grouping volume, not a measurement of
-- physiological activation. docs/workout-timer.md says so too.
--
-- A custom exercise with no mapping falls back to its movement pattern, so the
-- summary never shows an empty section.

alter table exercises
  add column primary_muscles text[] not null default '{}',
  add column secondary_muscles text[] not null default '{}';

-- Seeded catalogue. Slugs are stable and the update is idempotent.
update exercises set
  primary_muscles = case slug
    when 'back-squat' then '{quadriceps,glutes}'
    when 'front-squat' then '{quadriceps}'
    when 'goblet-squat' then '{quadriceps,glutes}'
    when 'leg-press' then '{quadriceps,glutes}'
    when 'bulgarian-split-squat' then '{quadriceps,glutes}'
    when 'walking-lunge' then '{quadriceps,glutes}'
    when 'conventional-deadlift' then '{hamstrings,glutes,back}'
    when 'romanian-deadlift' then '{hamstrings,glutes}'
    when 'hip-thrust' then '{glutes}'
    when 'leg-curl' then '{hamstrings}'
    when 'standing-calf-raise' then '{calves}'
    when 'bench-press' then '{chest}'
    when 'incline-dumbbell-press' then '{chest}'
    when 'push-up' then '{chest}'
    when 'overhead-press' then '{shoulders}'
    when 'dumbbell-shoulder-press' then '{shoulders}'
    when 'barbell-row' then '{back}'
    when 'seated-cable-row' then '{back}'
    when 'lat-pulldown' then '{back}'
    when 'pull-up' then '{back}'
    when 'face-pull' then '{shoulders,back}'
    when 'barbell-curl' then '{biceps}'
    when 'rope-triceps-pushdown' then '{triceps}'
    when 'plank' then '{core}'
    when 'hanging-leg-raise' then '{core}'
    when 'farmers-carry' then '{forearms,core}'
    else primary_muscles
  end,
  secondary_muscles = case slug
    when 'back-squat' then '{hamstrings,core}'
    when 'front-squat' then '{glutes,core}'
    when 'goblet-squat' then '{core}'
    when 'leg-press' then '{hamstrings}'
    when 'bulgarian-split-squat' then '{hamstrings,core}'
    when 'walking-lunge' then '{hamstrings,core}'
    when 'conventional-deadlift' then '{quadriceps,forearms,core}'
    when 'romanian-deadlift' then '{back,core}'
    when 'hip-thrust' then '{hamstrings,core}'
    when 'bench-press' then '{triceps,shoulders}'
    when 'incline-dumbbell-press' then '{shoulders,triceps}'
    when 'push-up' then '{triceps,shoulders,core}'
    when 'overhead-press' then '{triceps,core}'
    when 'dumbbell-shoulder-press' then '{triceps}'
    when 'barbell-row' then '{biceps,core}'
    when 'seated-cable-row' then '{biceps}'
    when 'lat-pulldown' then '{biceps}'
    when 'pull-up' then '{biceps,core}'
    when 'face-pull' then '{}'
    when 'barbell-curl' then '{forearms}'
    when 'rope-triceps-pushdown' then '{}'
    when 'plank' then '{shoulders,glutes}'
    when 'hanging-leg-raise' then '{forearms}'
    when 'farmers-carry' then '{shoulders,back}'
    else secondary_muscles
  end
where user_id is null;

create index exercises_primary_muscles on exercises using gin (primary_muscles);
