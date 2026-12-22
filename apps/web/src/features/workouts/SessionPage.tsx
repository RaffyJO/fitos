import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { api } from '../../lib/api'
import type {
  Exercise,
  PreviousPerformance,
  SetKind,
  Workout,
  WorkoutInput,
  WorkoutStatus,
} from '../../lib/api'
import {
  formatDate,
  formatDuration,
  formatVolume,
  formatWeight,
  formatWeightValue,
  parseDecimal,
  relativeDay,
  weightToKg,
} from '../../lib/format'
import { previewVolume } from '../../lib/volume'
import { ExercisePicker } from '../../components/ExercisePicker'
import { EmptyState, ErrorState, LoadingBlock, Pill } from '../../components/feedback'
import { Button, Card, Field, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'
import { WorkoutSessionTimer } from './WorkoutSessionTimer'

interface EditorSet {
  key: string
  kind: SetKind
  weight: string
  reps: string
  duration: string
  rir: string
  rpe: string
  done: boolean
}

interface EditorExercise {
  key: string
  exerciseID: string
  name: string
  usesBodyweight: boolean
  isTimed: boolean
  restSeconds: number | null
  target: string
  previous: PreviousPerformance | null
  sets: EditorSet[]
}

const newKey = () =>
  typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : Math.random().toString(36).slice(2)

const KINDS: { value: SetKind; label: string }[] = [
  { value: 'warmup', label: 'Warm-up' },
  { value: 'working', label: 'Working' },
  { value: 'drop', label: 'Drop' },
  { value: 'amrap', label: 'AMRAP' },
  { value: 'timed', label: 'Timed' },
]

function isWorking(kind: SetKind): boolean {
  return kind === 'working' || kind === 'drop' || kind === 'amrap'
}

/** Live total from the shared, tested volume module. */
function preview(
  exercises: EditorExercise[],
  units: 'metric' | 'imperial',
  bodyweightKg: number | null,
) {
  const result = previewVolume(
    exercises.map((exercise) => ({
      usesBodyweight: exercise.usesBodyweight,
      sets: exercise.sets.map((set) => ({ kind: set.kind, weight: set.weight, reps: set.reps })),
    })),
    units,
    bodyweightKg,
  )
  return { volume: result.volumeKg, sets: result.workingSets }
}

function targetLine(exercise: {
  target_sets: number | null
  target_reps_min: number | null
  target_reps_max: number | null
  target_weight_kg: number | null
}, units: 'metric' | 'imperial'): string {
  const parts: string[] = []
  if (exercise.target_sets !== null) {
    const reps =
      exercise.target_reps_min === null
        ? ''
        : exercise.target_reps_min === exercise.target_reps_max || exercise.target_reps_max === null
          ? ` × ${exercise.target_reps_min}`
          : ` × ${exercise.target_reps_min}–${exercise.target_reps_max}`
    parts.push(`${exercise.target_sets}${reps}`)
  }
  if (exercise.target_weight_kg !== null) parts.push(`@ ${formatWeight(exercise.target_weight_kg, units)}`)
  return parts.join(' ')
}

function previousLine(previous: PreviousPerformance | null, units: 'metric' | 'imperial'): string {
  if (!previous || previous.sets.length === 0) return ''
  const sets = previous.sets
    .filter((set) => isWorking(set.kind))
    .slice(0, 6)
    .map((set) =>
      set.duration_s
        ? formatDuration(set.duration_s)
        : `${formatWeightValue(set.weight_kg, units)}×${set.reps ?? 0}`,
    )
  if (sets.length === 0) return ''
  return `Last ${relativeDay(previous.date)}: ${sets.join(', ')}`
}

export function SessionPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const defaultRest = settings?.default_rest_seconds ?? 120

  const workout = useQuery({
    queryKey: ['workout', id],
    queryFn: () => api.workout(id!),
    enabled: Boolean(id),
  })

  const [name, setName] = useState('')
  const [notes, setNotes] = useState('')
  const [localDate, setLocalDate] = useState('')
  const [status, setStatus] = useState<WorkoutStatus>('in_progress')
  const [sessionRPE, setSessionRPE] = useState('')
  const [bodyweight, setBodyweight] = useState('')
  const [exercises, setExercises] = useState<EditorExercise[]>([])
  const [version, setVersion] = useState(1)
  const [seeded, setSeeded] = useState(false)
  const [pickerOpen, setPickerOpen] = useState(false)
  const [restEndsAt, setRestEndsAt] = useState<number | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const [flash, setFlash] = useState<string | null>(null)

  const flashTimer = useRef<number | null>(null)
  const announce = (message: string) => {
    setFlash(message)
    if (flashTimer.current) window.clearTimeout(flashTimer.current)
    flashTimer.current = window.setTimeout(() => setFlash(null), 2400)
  }

  useEffect(() => {
    if (seeded || !workout.data) return
    const w = workout.data
    setName(w.name)
    setNotes(w.notes ?? '')
    setLocalDate(w.local_date)
    setStatus(w.status)
    setSessionRPE(w.session_rpe?.toString() ?? '')
    setBodyweight(w.bodyweight_kg ? String(Math.round(w.bodyweight_kg * (units === 'imperial' ? 2.20462262 : 1) * 10) / 10) : '')
    setVersion(w.version)
    setExercises(
      w.exercises.map((exercise) => ({
        key: exercise.id || newKey(),
        exerciseID: exercise.exercise_id,
        name: exercise.exercise_name,
        usesBodyweight: exercise.uses_bodyweight,
        isTimed: exercise.is_timed,
        restSeconds: exercise.rest_seconds,
        target: targetLine(exercise, units),
        previous: exercise.previous,
        sets: exercise.sets.map((set) => ({
          key: set.id || newKey(),
          kind: set.kind,
          weight: set.weight_kg === null ? '' : formatWeightValue(set.weight_kg, units),
          reps: set.reps?.toString() ?? '',
          duration: set.duration_s?.toString() ?? '',
          rir: set.rir?.toString() ?? '',
          rpe: set.rpe?.toString() ?? '',
          done: set.is_completed,
        })),
      })),
    )
    setSeeded(true)
  }, [workout.data, seeded, units])

  // Rest countdown.
  useEffect(() => {
    if (restEndsAt === null) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [restEndsAt])

  const restRemaining = restEndsAt === null ? 0 : Math.max(0, Math.ceil((restEndsAt - now) / 1000))
  useEffect(() => {
    if (restEndsAt !== null && restRemaining === 0) {
      setRestEndsAt(null)
      announce('Rest finished')
    }
  }, [restRemaining, restEndsAt])

  const bodyweightKg = useMemo(() => {
    const value = parseDecimal(bodyweight)
    return value === null ? null : weightToKg(value, units)
  }, [bodyweight, units])

  const live = useMemo(() => preview(exercises, units, bodyweightKg), [exercises, units, bodyweightKg])

  // buildPayload is shared by Save, Reopen and Finish, so the three paths cannot
  // drift. Status and timestamps are still sent, but the server's lifecycle
  // endpoints are what actually set the end time and the duration.
  const buildPayload = (nextStatus: WorkoutStatus): WorkoutInput => ({
    version,
    name: name.trim() || 'Workout',
    local_date: localDate,
    status: nextStatus,
    started_at: workout.data?.started_at ?? new Date().toISOString(),
    ended_at:
      nextStatus === 'completed'
        ? new Date().toISOString()
        : nextStatus === 'in_progress'
          ? null
          : workout.data?.ended_at ?? null,
    session_rpe: parseDecimal(sessionRPE),
    notes: notes.trim() === '' ? null : notes.trim(),
    bodyweight_kg: bodyweightKg,
    exercises: exercises.map((exercise) => ({
      exercise_id: exercise.exerciseID,
      rest_seconds: exercise.restSeconds,
      sets: exercise.sets.map((set) => ({
        kind: set.kind,
        weight_kg: (() => {
          const value = parseDecimal(set.weight)
          return value === null ? null : Math.round(weightToKg(value, units) * 100) / 100
        })(),
        reps: exercise.isTimed ? null : toIntOrNull(set.reps),
        duration_s: exercise.isTimed ? toIntOrNull(set.duration) : null,
        rir: toIntOrNull(set.rir),
        rpe: parseDecimal(set.rpe),
        is_completed: set.done,
      })),
    })),
  })

  const save = useMutation({
    mutationFn: (nextStatus: WorkoutStatus) => api.saveWorkout(id!, buildPayload(nextStatus)),
    onSuccess: (saved) => {
      setVersion(saved.version)
      setStatus(saved.status)
      queryClient.setQueryData(['workout', id], saved)
      queryClient.invalidateQueries({ queryKey: ['workouts'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
      queryClient.invalidateQueries({ queryKey: ['records'] })
      announce('Saved')
    },
  })

  // The lifecycle lives on the server: the pause/resume/finish endpoints own the
  // clock, so the client never invents a duration.
  const pause = useMutation({
    mutationFn: () => api.pauseWorkout(id!),
    onSuccess: (saved) => {
      setStatus(saved.status)
      // Pausing bumps the row version, and the editor sends that version back on
      // the next save. Forgetting it turns the next save into a 409.
      setVersion(saved.version)
      queryClient.setQueryData(['workout', id], saved)
      announce('Paused')
    },
  })

  const resume = useMutation({
    mutationFn: () => api.resumeWorkout(id!),
    onSuccess: (saved) => {
      setStatus(saved.status)
      setVersion(saved.version)
      queryClient.setQueryData(['workout', id], saved)
      announce('Resumed')
    },
  })

  const finish = useMutation({
    mutationFn: async () => {
      // Persist what is on screen first, then let the server freeze the duration.
      await api.saveWorkout(id!, buildPayload('in_progress'))
      return api.finishWorkout(id!)
    },
    onSuccess: (saved) => {
      setStatus(saved.status)
      setVersion(saved.version)
      queryClient.setQueryData(['workout', id], saved)
      queryClient.invalidateQueries({ queryKey: ['workouts'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
      queryClient.invalidateQueries({ queryKey: ['records'] })
      queryClient.invalidateQueries({ queryKey: ['active-workout'] })
      leaving.current = true
      navigate(`/workouts/${id}/summary`)
    },
  })

  const discard = useMutation({
    mutationFn: () => api.discardWorkout(id!),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workouts'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      queryClient.invalidateQueries({ queryKey: ['active-workout'] })
      leaving.current = true
      navigate('/history')
    },
  })

  // Declared here, above the early returns: a hook after a conditional return
  // changes the hook order between the loading and loaded renders.
  // The guard applies to a live session only, and never to our own navigation
  // after finishing or discarding.
  const leaving = useRef(false)
  useEffect(() => {
    const handler = (event: BeforeUnloadEvent) => {
      if (leaving.current || save.isPending || finish.isPending) return
      if (status !== 'in_progress' && status !== 'paused') return
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', handler)
    return () => window.removeEventListener('beforeunload', handler)
  }, [save.isPending, finish.isPending, status])

  const remove = useMutation({
    mutationFn: () => api.deleteWorkout(id!),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['workouts'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      navigate('/history')
    },
  })

  if (workout.isLoading) {
    return (
      <>
        <PageHeader eyebrow="Session" title="Loading…" />
        <LoadingBlock rows={5} label="Loading the session" />
      </>
    )
  }

  if (workout.error) {
    return (
      <>
        <PageHeader eyebrow="Session" title="Session" />
        <ErrorState error={workout.error} onRetry={() => workout.refetch()} />
      </>
    )
  }

  const updateSet = (exerciseIndex: number, setIndex: number, patch: Partial<EditorSet>) => {
    setExercises((current) =>
      current.map((exercise, i) =>
        i === exerciseIndex
          ? {
              ...exercise,
              sets: exercise.sets.map((set, j) => (j === setIndex ? { ...set, ...patch } : set)),
            }
          : exercise,
      ),
    )
  }

  const addSet = (exerciseIndex: number) => {
    setExercises((current) =>
      current.map((exercise, i) => {
        if (i !== exerciseIndex) return exercise
        const last = exercise.sets[exercise.sets.length - 1]
        const template: EditorSet = last
          ? {
              ...last,
              key: newKey(),
              done: false,
              // A warm-up is a one-off ramp; the next set should be work.
              kind: last.kind === 'warmup' ? 'working' : last.kind,
            }
          : {
              key: newKey(),
              kind: exercise.isTimed ? 'timed' : 'working',
              weight: exercise.usesBodyweight ? '' : '',
              reps: '',
              duration: '',
              rir: '',
              rpe: '',
              done: false,
            }
        return { ...exercise, sets: [...exercise.sets, template] }
      }),
    )
  }

  const toggleDone = (exerciseIndex: number, setIndex: number) => {
    const exercise = exercises[exerciseIndex]
    const set = exercise?.sets[setIndex]
    if (!exercise || !set) return
    const nextDone = !set.done
    updateSet(exerciseIndex, setIndex, { done: nextDone })
    if (nextDone) {
      setRestEndsAt(Date.now() + (exercise.restSeconds ?? defaultRest) * 1000)
    }
  }

  const addExercise = (exercise: Exercise) => {
    setExercises((current) => [
      ...current,
      {
        key: newKey(),
        exerciseID: exercise.id,
        name: exercise.name,
        usesBodyweight: exercise.uses_bodyweight,
        isTimed: exercise.is_timed,
        restSeconds: null,
        target: '',
        previous: null,
        sets: [],
      },
    ])
  }

  const isCompleted = status === 'completed'

  const confirmDiscard = () => {
    if (!window.confirm('Discard this workout? The timer stops and the session is removed from your history.')) {
      return
    }
    discard.mutate()
  }

  return (
    <>
      <PageHeader
        eyebrow={relativeDay(localDate)}
        title={name || 'Workout'}
        subtitle={`${formatDate(localDate)} · ${formatVolume(live.volume, units)} · ${live.sets} working sets`}
        actions={
          <>
            <Pill tone={isCompleted ? 'ok' : status === 'paused' ? 'warn' : 'warn'}>
              {isCompleted ? 'Completed' : status === 'paused' ? 'Paused' : 'In progress'}
            </Pill>
            <Button variant="secondary" onClick={() => save.mutate('in_progress')} disabled={save.isPending}>
              Save
            </Button>
            {isCompleted ? (
              <Button variant="secondary" onClick={() => save.mutate('in_progress')} disabled={save.isPending}>
                Reopen
              </Button>
            ) : null}
          </>
        }
      />

      {workout.data ? (
        <WorkoutSessionTimer
          workout={workout.data}
          busy={pause.isPending || resume.isPending || finish.isPending || discard.isPending}
          onPause={() => pause.mutate()}
          onResume={() => resume.mutate()}
          onFinish={() => finish.mutate()}
          onDiscard={confirmDiscard}
        />
      ) : null}
      {finish.error ? <ErrorState error={finish.error} /> : null}
      {pause.error ? <ErrorState error={pause.error} /> : null}
      {resume.error ? <ErrorState error={resume.error} /> : null}
      {discard.error ? <ErrorState error={discard.error} /> : null}

      <div className="flex flex-col gap-4">
        <Card>
          <SectionTitle hint={`v${version}`}>Session</SectionTitle>
          <div className="grid gap-3 sm:grid-cols-4">
            <Field label="Name" value={name} maxLength={120} onChange={(event) => setName(event.target.value)} />
            <Field
              label="Date"
              type="date"
              value={localDate}
              onChange={(event) => setLocalDate(event.target.value)}
            />
            <Field
              label={`Body weight (${units === 'imperial' ? 'lb' : 'kg'})`}
              inputMode="decimal"
              value={bodyweight}
              onChange={(event) => setBodyweight(event.target.value)}
            />
            <Field
              label="Session RPE"
              inputMode="decimal"
              placeholder="optional"
              value={sessionRPE}
              onChange={(event) => setSessionRPE(event.target.value)}
            />
          </div>
          <div className="mt-3">
            <Field
              label="Notes"
              value={notes}
              maxLength={4000}
              placeholder="How did it feel?"
              onChange={(event) => setNotes(event.target.value)}
            />
          </div>
        </Card>

        {exercises.length === 0 ? (
          <EmptyState
            title="No exercises yet"
            body="Add the first movement to start logging sets."
            action={<Button onClick={() => setPickerOpen(true)}>Add exercise</Button>}
          />
        ) : (
          exercises.map((exercise, exerciseIndex) => (
            <Card key={exercise.key}>
              <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
                <div className="min-w-0">
                  <h2 className="text-sm font-semibold text-ink">{exercise.name}</h2>
                  <p className="numeric mt-0.5 text-[11px] text-ink-3">
                    {exercise.target ? `Plan ${exercise.target}` : 'No target'}
                    {exercise.previous ? ` · ${previousLine(exercise.previous, units)}` : ''}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  onClick={() => setExercises((current) => current.filter((_, i) => i !== exerciseIndex))}
                >
                  Remove
                </Button>
              </div>

              {exercise.sets.length === 0 ? (
                <p className="text-xs text-ink-3">No sets yet.</p>
              ) : (
                <div className="flex flex-col gap-2">
                  <div className="hidden grid-cols-[28px_130px_1fr_1fr_70px_70px_56px_32px] gap-2 px-1 text-[11px] uppercase tracking-[0.08em] text-ink-3 sm:grid">
                    <span>#</span>
                    <span>Kind</span>
                    <span>{exercise.isTimed ? 'Seconds' : `Weight (${units === 'imperial' ? 'lb' : 'kg'})`}</span>
                    <span>{exercise.isTimed ? '—' : 'Reps'}</span>
                    <span>RIR</span>
                    <span>RPE</span>
                    <span>Done</span>
                    <span />
                  </div>

                  {exercise.sets.map((set, setIndex) => (
                    <div
                      key={set.key}
                      className="grid grid-cols-2 gap-2 rounded-[var(--radius-data)] border border-line p-2 sm:grid-cols-[28px_130px_1fr_1fr_70px_70px_56px_32px] sm:items-center sm:border-0 sm:p-1"
                    >
                      <span className="numeric hidden text-xs text-ink-3 sm:block">{setIndex + 1}</span>

                      <label className="col-span-2 flex items-center gap-2 sm:col-span-1">
                        <span className="text-[11px] text-ink-3 sm:hidden">Kind</span>
                        <select
                          aria-label={`Set ${setIndex + 1} kind`}
                          value={set.kind}
                          onChange={(event) =>
                            updateSet(exerciseIndex, setIndex, {
                              kind: event.target.value as SetKind,
                            })
                          }
                          className="w-full rounded-[var(--radius-data)] border border-line bg-canvas px-2 py-1.5 text-xs text-ink focus:border-endurance focus:outline-none"
                        >
                          {KINDS.map((kind) => (
                            <option key={kind.value} value={kind.value}>
                              {kind.label}
                            </option>
                          ))}
                        </select>
                      </label>

                      <NumCell
                        label={`Set ${setIndex + 1} weight`}
                        value={exercise.isTimed ? '' : set.weight}
                        disabled={exercise.isTimed}
                        placeholder={exercise.usesBodyweight ? 'BW' : '0'}
                        onChange={(value) => updateSet(exerciseIndex, setIndex, { weight: value })}
                      />
                      <NumCell
                        label={`Set ${setIndex + 1} reps`}
                        value={exercise.isTimed ? set.duration : set.reps}
                        placeholder={exercise.isTimed ? 'seconds' : '0'}
                        onChange={(value) =>
                          updateSet(
                            exerciseIndex,
                            setIndex,
                            exercise.isTimed ? { duration: value } : { reps: value },
                          )
                        }
                      />
                      <NumCell
                        label={`Set ${setIndex + 1} RIR`}
                        value={set.rir}
                        placeholder="—"
                        onChange={(value) => updateSet(exerciseIndex, setIndex, { rir: value })}
                      />
                      <NumCell
                        label={`Set ${setIndex + 1} RPE`}
                        value={set.rpe}
                        placeholder="—"
                        onChange={(value) => updateSet(exerciseIndex, setIndex, { rpe: value })}
                      />

                      <label className="flex items-center gap-1.5 text-xs text-ink-2">
                        <input
                          type="checkbox"
                          checked={set.done}
                          onChange={() => toggleDone(exerciseIndex, setIndex)}
                          className="h-4 w-4 accent-[var(--color-pr)]"
                        />
                        <span className="sm:hidden">Done</span>
                      </label>

                      <button
                        type="button"
                        aria-label={`Remove set ${setIndex + 1}`}
                        onClick={() =>
                          setExercises((current) =>
                            current.map((item, i) =>
                              i === exerciseIndex
                                ? { ...item, sets: item.sets.filter((_, j) => j !== setIndex) }
                                : item,
                            ),
                          )
                        }
                        className="justify-self-end rounded px-2 py-1 text-xs text-ink-3 hover:text-danger"
                      >
                        ×
                      </button>
                    </div>
                  ))}
                </div>
              )}

              <div className="mt-3 flex flex-wrap items-center gap-2">
                <Button variant="secondary" onClick={() => addSet(exerciseIndex)}>
                  Add set
                </Button>
                <span className="numeric text-[11px] text-ink-3">
                  {exercise.sets.filter((s) => isWorking(s.kind)).length} working sets
                </span>
              </div>
            </Card>
          ))
        )}

        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" onClick={() => setPickerOpen(true)}>
            Add exercise
          </Button>
          <Button variant="danger" onClick={() => remove.mutate()} disabled={remove.isPending}>
            {remove.isPending ? 'Deleting…' : 'Delete session'}
          </Button>
        </div>

        {save.error ? <ErrorState error={save.error} /> : null}
        {remove.error ? <ErrorState error={remove.error} /> : null}
      </div>

      <ExercisePicker open={pickerOpen} onClose={() => setPickerOpen(false)} onPick={addExercise} />

      {/* Rest timer */}
      {restEndsAt !== null && restRemaining > 0 ? (
        <div className="fixed inset-x-0 bottom-0 z-40 border-t border-line bg-panel/95 px-4 py-3 backdrop-blur">
          <div className="mx-auto flex max-w-5xl items-center justify-between gap-4">
            <div className="flex items-baseline gap-2">
              <span className="text-[11px] uppercase tracking-[0.14em] text-ink-3">Rest</span>
              <span className="numeric text-2xl font-semibold text-endurance">
                {Math.floor(restRemaining / 60)}:{String(restRemaining % 60).padStart(2, '0')}
              </span>
            </div>
            <div className="flex gap-2">
              <Button variant="secondary" onClick={() => setRestEndsAt(Date.now() + 30_000)}>
                +30s
              </Button>
              <Button variant="ghost" onClick={() => setRestEndsAt(null)}>
                Stop
              </Button>
            </div>
          </div>
        </div>
      ) : null}

      <div aria-live="polite" className="sr-only">
        {flash}
      </div>
      {flash ? (
        <div
          role="status"
          className="fixed bottom-4 left-1/2 z-50 -translate-x-1/2 rounded-full border border-line bg-panel px-4 py-2 text-xs text-ink shadow-lg"
        >
          {flash}
        </div>
      ) : null}
    </>
  )
}

function NumCell({
  label,
  value,
  onChange,
  placeholder,
  disabled,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
}) {
  return (
    <input
      aria-label={label}
      inputMode="decimal"
      value={value}
      disabled={disabled}
      placeholder={placeholder}
      onChange={(event) => onChange(event.target.value)}
      className="numeric w-full rounded-[var(--radius-data)] border border-line bg-canvas px-2 py-1.5 text-sm text-ink placeholder:text-ink-3 focus:border-endurance focus:outline-none disabled:opacity-40"
    />
  )
}

function toIntOrNull(raw: string): number | null {
  const value = parseDecimal(raw)
  return value === null ? null : Math.round(value)
}

export type { Workout }
