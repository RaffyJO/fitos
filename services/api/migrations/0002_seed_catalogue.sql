-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Seed catalogue for development and tests.
--
-- Every name, classification and instruction below is original text written for
-- FitOS. No third-party catalogue, description or media is used
-- (docs/licensing.md §5). The catalogue is intentionally small: Phase 3 adds
-- the full, reviewed library and the import path.
--
-- All rows have user_id = null (shared) and license = 'AGPL-3.0-or-later'.

insert into muscles (slug, name, region) values
  ('quadriceps',        'Quadriceps',        'legs'),
  ('hamstrings',        'Hamstrings',        'legs'),
  ('glutes',            'Glutes',            'legs'),
  ('calves',            'Calves',            'legs'),
  ('adductors',         'Adductors',         'legs'),
  ('erector-spinae',    'Erector spinae',    'back'),
  ('latissimus-dorsi',  'Latissimus dorsi',  'back'),
  ('rhomboids',         'Rhomboids',         'back'),
  ('trapezius',         'Trapezius',         'back'),
  ('pectoralis-major',  'Pectoralis major',  'chest'),
  ('deltoid-anterior',  'Anterior deltoid',  'shoulders'),
  ('deltoid-lateral',   'Lateral deltoid',   'shoulders'),
  ('deltoid-posterior', 'Posterior deltoid', 'shoulders'),
  ('biceps-brachii',    'Biceps brachii',    'arms'),
  ('triceps-brachii',   'Triceps brachii',   'arms'),
  ('forearms',          'Forearms',          'arms'),
  ('rectus-abdominis',  'Rectus abdominis',  'core'),
  ('obliques',          'Obliques',          'core'),
  ('transverse-abdominis', 'Transverse abdominis', 'core')
on conflict (slug) do nothing;

insert into equipment (slug, name, category) values
  ('barbell',      'Barbell',        'free-weight'),
  ('ez-bar',       'EZ bar',         'free-weight'),
  ('dumbbell',     'Dumbbell',       'free-weight'),
  ('kettlebell',   'Kettlebell',     'free-weight'),
  ('cable',        'Cable machine',  'machine'),
  ('machine',      'Machine',        'machine'),
  ('bench',        'Bench',          'accessory'),
  ('pull-up-bar',  'Pull-up bar',    'accessory'),
  ('bodyweight',   'Bodyweight',     'bodyweight')
on conflict (slug) do nothing;

insert into exercises
  (slug, name, category, movement_pattern, mechanic, difficulty, is_unilateral, is_timed, uses_bodyweight, instructions_md, source, license)
values
  ('back-squat', 'Back Squat', 'strength', 'squat', 'compound', 'intermediate', false, false, false,
   'Rest the bar across your upper back, take a breath and brace, then sit down between your hips and stand up without letting your knees drift inward.',
   'seed', 'AGPL-3.0-or-later'),

  ('front-squat', 'Front Squat', 'strength', 'squat', 'compound', 'advanced', false, false, false,
   'Hold the bar on your front delts with your elbows high, keep your torso upright, and squat to a depth you can reach without losing the bar forward.',
   'seed', 'AGPL-3.0-or-later'),

  ('goblet-squat', 'Goblet Squat', 'strength', 'squat', 'compound', 'beginner', false, false, false,
   'Hold a single weight at your chest, keep your ribs down, and squat until your elbows pass inside your knees.',
   'seed', 'AGPL-3.0-or-later'),

  ('conventional-deadlift', 'Conventional Deadlift', 'strength', 'hinge', 'compound', 'intermediate', false, false, false,
   'Stand with the bar over mid-foot, take the slack out of the bar, push the floor away, and finish standing tall without leaning back.',
   'seed', 'AGPL-3.0-or-later'),

  ('romanian-deadlift', 'Romanian Deadlift', 'strength', 'hinge', 'compound', 'intermediate', false, false, false,
   'Start standing, unlock your knees slightly, and push your hips back until you feel a stretch in your hamstrings, keeping the bar close to your legs.',
   'seed', 'AGPL-3.0-or-later'),

  ('hip-thrust', 'Hip Thrust', 'strength', 'hinge', 'compound', 'beginner', false, false, false,
   'With your upper back on a bench and the load across your hips, drive your heels down and finish with your ribs stacked over your pelvis.',
   'seed', 'AGPL-3.0-or-later'),

  ('bulgarian-split-squat', 'Bulgarian Split Squat', 'strength', 'lunge', 'compound', 'intermediate', true, false, false,
   'Place your rear foot on a bench, keep most of your weight on the front leg, and lower until your front thigh is roughly parallel to the floor.',
   'seed', 'AGPL-3.0-or-later'),

  ('walking-lunge', 'Walking Lunge', 'strength', 'lunge', 'compound', 'beginner', true, false, false,
   'Step forward far enough that both knees bend comfortably, then drive through the front foot to bring the rear leg through into the next step.',
   'seed', 'AGPL-3.0-or-later'),

  ('bench-press', 'Bench Press', 'strength', 'push-horizontal', 'compound', 'intermediate', false, false, false,
   'Plant your feet, keep your shoulder blades set back and down, lower the bar to the lower chest, and press without letting your shoulders roll forward.',
   'seed', 'AGPL-3.0-or-later'),

  ('incline-dumbbell-press', 'Incline Dumbbell Press', 'strength', 'push-horizontal', 'compound', 'beginner', false, false, false,
   'Set the bench to a shallow incline, lower the dumbbells until your upper arms are just below parallel, and press them slightly inward at the top.',
   'seed', 'AGPL-3.0-or-later'),

  ('push-up', 'Push-Up', 'strength', 'push-horizontal', 'compound', 'beginner', false, false, true,
   'Keep a straight line from your ears to your heels, lower until your chest is a fist from the floor, and press without letting your hips sag.',
   'seed', 'AGPL-3.0-or-later'),

  ('overhead-press', 'Overhead Press', 'strength', 'push-vertical', 'compound', 'intermediate', false, false, false,
   'Brace your midline, press the bar overhead while moving your head back out of the way, and finish with the bar over the middle of your foot.',
   'seed', 'AGPL-3.0-or-later'),

  ('dumbbell-shoulder-press', 'Dumbbell Shoulder Press', 'strength', 'push-vertical', 'compound', 'beginner', false, false, false,
   'Hold the dumbbells at shoulder height with your ribs down, and press until your arms are straight without arching your lower back.',
   'seed', 'AGPL-3.0-or-later'),

  ('barbell-row', 'Barbell Row', 'strength', 'pull-horizontal', 'compound', 'intermediate', false, false, false,
   'Hinge until your torso is close to horizontal, pull the bar to your lower ribs, and lower it under control without standing up.',
   'seed', 'AGPL-3.0-or-later'),

  ('seated-cable-row', 'Seated Cable Row', 'strength', 'pull-horizontal', 'compound', 'beginner', false, false, false,
   'Sit tall with a slight forward lean, pull the handle to your navel, and let your shoulder blades travel without shrugging.',
   'seed', 'AGPL-3.0-or-later'),

  ('face-pull', 'Face Pull', 'strength', 'pull-horizontal', 'isolation', 'beginner', false, false, false,
   'Set the cable at eye height, pull the rope apart toward your forehead, and finish with your thumbs pointing behind you.',
   'seed', 'AGPL-3.0-or-later'),

  ('pull-up', 'Pull-Up', 'strength', 'pull-vertical', 'compound', 'intermediate', false, false, true,
   'Hang with your shoulders active, pull your elbows toward your ribs until your chin clears the bar, and lower all the way.',
   'seed', 'AGPL-3.0-or-later'),

  ('lat-pulldown', 'Lat Pulldown', 'strength', 'pull-vertical', 'compound', 'beginner', false, false, false,
   'Start from a full hang with your chest lifted, and pull the bar to your upper chest by driving your elbows down rather than leaning back.',
   'seed', 'AGPL-3.0-or-later'),

  ('barbell-curl', 'Barbell Curl', 'strength', 'isolation', 'isolation', 'beginner', false, false, false,
   'Keep your elbows near your ribs, curl without swinging, and lower until your arms are almost straight.',
   'seed', 'AGPL-3.0-or-later'),

  ('rope-triceps-pushdown', 'Rope Triceps Pushdown', 'strength', 'isolation', 'isolation', 'beginner', false, false, false,
   'Pin your elbows to your sides, extend your arms, and spread the rope at the bottom without leaning your torso forward.',
   'seed', 'AGPL-3.0-or-later'),

  ('plank', 'Plank', 'strength', 'isolation', 'isolation', 'beginner', false, true, true,
   'Rest on your forearms and toes with your ribs down and your glutes tight, and stop the set when your lower back starts to sag.',
   'seed', 'AGPL-3.0-or-later'),

  ('hanging-leg-raise', 'Hanging Leg Raise', 'strength', 'isolation', 'isolation', 'advanced', false, false, true,
   'Hang without swinging, curl your pelvis toward your ribs to lift your legs, and lower slowly to a controlled stop.',
   'seed', 'AGPL-3.0-or-later'),

  ('farmers-carry', 'Farmer''s Carry', 'carry', 'carry', 'compound', 'beginner', false, true, false,
   'Pick up two heavy weights and walk with tall posture, short steps and quiet feet.',
   'seed', 'AGPL-3.0-or-later'),

  ('leg-press', 'Leg Press', 'strength', 'squat', 'compound', 'beginner', false, false, false,
   'Lower the platform until your knees are near your ribs without letting your lower back lift off the pad, then press through your whole foot.',
   'seed', 'AGPL-3.0-or-later'),

  ('leg-curl', 'Leg Curl', 'strength', 'isolation', 'isolation', 'beginner', false, false, false,
   'Curl the pad with your hamstrings while keeping your hips down on the bench, and lower without letting the weight snap back.',
   'seed', 'AGPL-3.0-or-later'),

  ('standing-calf-raise', 'Standing Calf Raise', 'strength', 'isolation', 'isolation', 'beginner', false, false, false,
   'Rise onto the balls of your feet through a full range, pause at the top, and lower until you feel a stretch in your calves.',
   'seed', 'AGPL-3.0-or-later')
on conflict do nothing;

insert into exercise_muscles (exercise_id, muscle_id, role, weight)
select e.id, m.id, v.role, v.weight::numeric
from (values
  ('back-squat', 'quadriceps', 'primary', 1.0),
  ('back-squat', 'glutes', 'secondary', 0.5),
  ('back-squat', 'erector-spinae', 'secondary', 0.5),
  ('front-squat', 'quadriceps', 'primary', 1.0),
  ('front-squat', 'glutes', 'secondary', 0.5),
  ('goblet-squat', 'quadriceps', 'primary', 1.0),
  ('goblet-squat', 'glutes', 'secondary', 0.5),
  ('conventional-deadlift', 'hamstrings', 'primary', 1.0),
  ('conventional-deadlift', 'glutes', 'primary', 1.0),
  ('conventional-deadlift', 'erector-spinae', 'secondary', 0.5),
  ('conventional-deadlift', 'trapezius', 'secondary', 0.5),
  ('romanian-deadlift', 'hamstrings', 'primary', 1.0),
  ('romanian-deadlift', 'glutes', 'secondary', 0.5),
  ('romanian-deadlift', 'erector-spinae', 'secondary', 0.5),
  ('hip-thrust', 'glutes', 'primary', 1.0),
  ('hip-thrust', 'hamstrings', 'secondary', 0.5),
  ('bulgarian-split-squat', 'quadriceps', 'primary', 1.0),
  ('bulgarian-split-squat', 'glutes', 'secondary', 0.5),
  ('walking-lunge', 'quadriceps', 'primary', 1.0),
  ('walking-lunge', 'glutes', 'secondary', 0.5),
  ('bench-press', 'pectoralis-major', 'primary', 1.0),
  ('bench-press', 'triceps-brachii', 'secondary', 0.5),
  ('bench-press', 'deltoid-anterior', 'secondary', 0.5),
  ('incline-dumbbell-press', 'pectoralis-major', 'primary', 1.0),
  ('incline-dumbbell-press', 'deltoid-anterior', 'secondary', 0.5),
  ('push-up', 'pectoralis-major', 'primary', 1.0),
  ('push-up', 'triceps-brachii', 'secondary', 0.5),
  ('overhead-press', 'deltoid-anterior', 'primary', 1.0),
  ('overhead-press', 'triceps-brachii', 'secondary', 0.5),
  ('dumbbell-shoulder-press', 'deltoid-anterior', 'primary', 1.0),
  ('dumbbell-shoulder-press', 'deltoid-lateral', 'secondary', 0.5),
  ('barbell-row', 'latissimus-dorsi', 'primary', 1.0),
  ('barbell-row', 'rhomboids', 'secondary', 0.5),
  ('barbell-row', 'biceps-brachii', 'secondary', 0.5),
  ('seated-cable-row', 'latissimus-dorsi', 'primary', 1.0),
  ('seated-cable-row', 'rhomboids', 'secondary', 0.5),
  ('face-pull', 'deltoid-posterior', 'primary', 1.0),
  ('face-pull', 'rhomboids', 'secondary', 0.5),
  ('pull-up', 'latissimus-dorsi', 'primary', 1.0),
  ('pull-up', 'biceps-brachii', 'secondary', 0.5),
  ('lat-pulldown', 'latissimus-dorsi', 'primary', 1.0),
  ('lat-pulldown', 'biceps-brachii', 'secondary', 0.5),
  ('barbell-curl', 'biceps-brachii', 'primary', 1.0),
  ('barbell-curl', 'forearms', 'secondary', 0.5),
  ('rope-triceps-pushdown', 'triceps-brachii', 'primary', 1.0),
  ('plank', 'transverse-abdominis', 'primary', 1.0),
  ('plank', 'rectus-abdominis', 'secondary', 0.5),
  ('hanging-leg-raise', 'rectus-abdominis', 'primary', 1.0),
  ('hanging-leg-raise', 'obliques', 'secondary', 0.5),
  ('farmers-carry', 'forearms', 'primary', 1.0),
  ('farmers-carry', 'trapezius', 'secondary', 0.5),
  ('leg-press', 'quadriceps', 'primary', 1.0),
  ('leg-press', 'glutes', 'secondary', 0.5),
  ('leg-curl', 'hamstrings', 'primary', 1.0),
  ('standing-calf-raise', 'calves', 'primary', 1.0)
) as v(exercise_slug, muscle_slug, role, weight)
join exercises e on e.slug = v.exercise_slug and e.user_id is null
join muscles m on m.slug = v.muscle_slug
on conflict (exercise_id, muscle_id) do nothing;

insert into exercise_equipment (exercise_id, equipment_id, is_required)
select e.id, q.id, true
from (values
  ('back-squat', 'barbell'),
  ('back-squat', 'bench'),
  ('front-squat', 'barbell'),
  ('goblet-squat', 'dumbbell'),
  ('conventional-deadlift', 'barbell'),
  ('romanian-deadlift', 'barbell'),
  ('hip-thrust', 'barbell'),
  ('hip-thrust', 'bench'),
  ('bulgarian-split-squat', 'dumbbell'),
  ('bulgarian-split-squat', 'bench'),
  ('walking-lunge', 'dumbbell'),
  ('bench-press', 'barbell'),
  ('bench-press', 'bench'),
  ('incline-dumbbell-press', 'dumbbell'),
  ('incline-dumbbell-press', 'bench'),
  ('push-up', 'bodyweight'),
  ('overhead-press', 'barbell'),
  ('dumbbell-shoulder-press', 'dumbbell'),
  ('barbell-row', 'barbell'),
  ('seated-cable-row', 'cable'),
  ('face-pull', 'cable'),
  ('pull-up', 'pull-up-bar'),
  ('lat-pulldown', 'cable'),
  ('barbell-curl', 'barbell'),
  ('rope-triceps-pushdown', 'cable'),
  ('plank', 'bodyweight'),
  ('hanging-leg-raise', 'pull-up-bar'),
  ('farmers-carry', 'dumbbell'),
  ('leg-press', 'machine'),
  ('leg-curl', 'machine'),
  ('standing-calf-raise', 'machine')
) as v(exercise_slug, equipment_slug)
join exercises e on e.slug = v.exercise_slug and e.user_id is null
join equipment q on q.slug = v.equipment_slug
on conflict (exercise_id, equipment_id) do nothing;

insert into exercise_aliases (exercise_id, alias)
select e.id, v.alias
from (values
  ('romanian-deadlift', 'RDL'),
  ('romanian-deadlift', 'stiff-leg deadlift'),
  ('overhead-press', 'OHP'),
  ('overhead-press', 'military press'),
  ('bulgarian-split-squat', 'BSS'),
  ('bench-press', 'flat bench'),
  ('pull-up', 'chin-up overhand'),
  ('face-pull', 'rear delt pull')
) as v(exercise_slug, alias)
join exercises e on e.slug = v.exercise_slug and e.user_id is null
on conflict (exercise_id, alias) do nothing;
