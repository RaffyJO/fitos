import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { api } from '../../lib/api'
import type { Exercise, RoutineInput } from '../../lib/api'
import { parseDecimal, weightToKg, parseISODate } from '../../lib/format'
import { ExercisePicker } from '../../components/ExercisePicker'
import { EmptyState, ErrorState, LoadingBlock } from '../../components/feedback'
import { Button, Card, Field, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'

interface EditorExercise {
  key: string
  exerciseID: string
  name: string
  sets: string
  repsMin: string
  repsMax: string
  weight: string
  rest: string
}

interface EditorDay {
  key: string
  name: string
  exercises: EditorExercise[]
}

const newKey = () =>
  typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : Math.random().toString(36).slice(2)

function emptyExercise(exercise: Exercise): EditorExercise {
  return {
    key: newKey(),
    exerciseID: exercise.id,
    name: exercise.name,
    sets: '3',
    repsMin: '8',
    repsMax: '12',
    weight: '',
    rest: '',
  }
}

export function RoutineEditorPage() {
  const { id } = useParams()
  const isNew = !id || id === 'new'
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { settings } = useSession()
  const units = settings?.unit_system ?? 'metric'

  const existing = useQuery({
    queryKey: ['routine', id],
    queryFn: () => api.routine(id!),
    enabled: !isNew,
  })

  const [name, setName] = useState('')
  const [goal, setGoal] = useState('')
  const [days, setDays] = useState<EditorDay[]>([
    { key: newKey(), name: 'Day 1', exercises: [] },
  ])
  const [pickerFor, setPickerFor] = useState<number | null>(null)
  const [seeded, setSeeded] = useState(false)

  // Seed the form from the server once.
  useEffect(() => {
    if (isNew || seeded || !existing.data) return
    const routine = existing.data
    setName(routine.name)
    setGoal(routine.goal ?? '')
    setDays(
      routine.days.map((day) => ({
        key: day.id || newKey(),
        name: day.name,
        exercises: day.exercises.map((exercise) => ({
          key: exercise.id || newKey(),
          exerciseID: exercise.exercise_id,
          name: exercise.exercise_name,
          sets: exercise.target_sets?.toString() ?? '',
          repsMin: exercise.target_reps_min?.toString() ?? '',
          repsMax: exercise.target_reps_max?.toString() ?? '',
          weight: exercise.target_weight_kg ? String(Math.round(exercise.target_weight_kg * (units === 'imperial' ? 2.20462262 : 1) * 10) / 10) : '',
          rest: exercise.rest_seconds?.toString() ?? '',
        })),
      })),
    )
    setSeeded(true)
  }, [existing.data, isNew, seeded, units])

  const save = useMutation({
    mutationFn: () => {
      const payload: RoutineInput = {
        name: name.trim(),
        goal: goal.trim() === '' ? null : goal.trim(),
        days: days.map((day) => ({
          name: day.name.trim(),
          exercises: day.exercises.map((exercise) => {
            const weight = parseDecimal(exercise.weight)
            return {
              exercise_id: exercise.exerciseID,
              target_sets: toInt(exercise.sets),
              target_reps_min: toInt(exercise.repsMin),
              target_reps_max: toInt(exercise.repsMax),
              target_weight_kg: weight === null ? null : Math.round(weightToKg(weight, units) * 100) / 100,
              rest_seconds: toInt(exercise.rest),
            }
          }),
        })),
      }
      return isNew ? api.createRoutine(payload) : api.updateRoutine(id!, payload)
    },
    onSuccess: (routine) => {
      queryClient.invalidateQueries({ queryKey: ['routines'] })
      queryClient.invalidateQueries({ queryKey: ['routine', routine.id] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      navigate('/routines')
    },
  })

  const remove = useMutation({
    mutationFn: () => api.deleteRoutine(id!),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['routines'] })
      navigate('/routines')
    },
  })

  const addExercise = (index: number, exercise: Exercise) => {
    const next = [...days]
    const day = next[index]
    if (!day) return
    day.exercises = [...day.exercises, emptyExercise(exercise)]
    setDays(next)
  }

  const updateExercise = (dayIndex: number, exerciseIndex: number, patch: Partial<EditorExercise>) => {
    const next = [...days]
    const day = next[dayIndex]
    if (!day) return
    const exercise = day.exercises[exerciseIndex]
    if (!exercise) return
    day.exercises = day.exercises.map((item, i) => (i === exerciseIndex ? { ...exercise, ...patch } : item))
    setDays(next)
  }

  if (!isNew && existing.isLoading) {
    return (
      <>
        <PageHeader eyebrow="Routine" title="Loading…" />
        <LoadingBlock rows={4} label="Loading the routine" />
      </>
    )
  }

  if (!isNew && existing.error) {
    return (
      <>
        <PageHeader eyebrow="Routine" title="Routine" />
        <ErrorState error={existing.error} onRetry={() => existing.refetch()} />
      </>
    )
  }

  const canSave = name.trim() !== '' && days.length > 0 && days.every((d) => d.name.trim() !== '')

  return (
    <>
      <PageHeader
        eyebrow={isNew ? 'New routine' : `Version ${existing.data?.version_no ?? 1}`}
        title={isNew ? 'Build a routine' : name || 'Routine'}
        subtitle="Targets are the plan. What you actually lift is recorded separately when you train."
        actions={
          <>
            <Button variant="secondary" onClick={() => navigate('/routines')}>
              Cancel
            </Button>
            <Button onClick={() => save.mutate()} disabled={!canSave || save.isPending}>
              {save.isPending ? 'Saving…' : 'Save routine'}
            </Button>
          </>
        }
      />

      <div className="flex flex-col gap-5">
        <Card>
          <SectionTitle>Details</SectionTitle>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Routine name"
              value={name}
              maxLength={120}
              placeholder="Push Pull Legs"
              onChange={(event) => setName(event.target.value)}
            />
            <Field
              label="Goal"
              value={goal}
              maxLength={200}
              placeholder="Strength, hypertrophy…"
              onChange={(event) => setGoal(event.target.value)}
            />
          </div>
        </Card>

        {days.map((day, dayIndex) => (
          <Card key={day.key}>
            <div className="mb-3 flex flex-wrap items-end justify-between gap-2">
              <div className="min-w-0 flex-1">
                <Field
                  label={`Day ${dayIndex + 1}`}
                  value={day.name}
                  maxLength={60}
                  onChange={(event) => {
                    const next = [...days]
                    const target = next[dayIndex]
                    if (target) target.name = event.target.value
                    setDays(next)
                  }}
                />
              </div>
              <div className="flex gap-2">
                <Button variant="secondary" onClick={() => setPickerFor(dayIndex)}>
                  Add exercise
                </Button>
                {days.length > 1 ? (
                  <Button
                    variant="ghost"
                    onClick={() => setDays(days.filter((_, i) => i !== dayIndex))}
                  >
                    Remove day
                  </Button>
                ) : null}
              </div>
            </div>

            {day.exercises.length === 0 ? (
              <EmptyState
                title="No exercises on this day"
                body="Add the movements you want to train, in order."
              />
            ) : (
              <ol className="flex flex-col divide-y divide-line">
                {day.exercises.map((exercise, exerciseIndex) => (
                  <li key={exercise.key} className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-sm text-ink">
                        <span className="numeric mr-2 text-xs text-ink-3">{exerciseIndex + 1}</span>
                        {exercise.name}
                      </span>
                      <Button
                        variant="ghost"
                        onClick={() =>
                          setDays(
                            days.map((d, i) =>
                              i === dayIndex
                                ? { ...d, exercises: d.exercises.filter((_, j) => j !== exerciseIndex) }
                                : d,
                            ),
                          )
                        }
                      >
                        Remove
                      </Button>
                    </div>

                    <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
                      <CompactField
                        label="Sets"
                        value={exercise.sets}
                        onChange={(value) => updateExercise(dayIndex, exerciseIndex, { sets: value })}
                      />
                      <CompactField
                        label="Reps min"
                        value={exercise.repsMin}
                        onChange={(value) => updateExercise(dayIndex, exerciseIndex, { repsMin: value })}
                      />
                      <CompactField
                        label="Reps max"
                        value={exercise.repsMax}
                        onChange={(value) => updateExercise(dayIndex, exerciseIndex, { repsMax: value })}
                      />
                      <CompactField
                        label={`Weight (${units === 'imperial' ? 'lb' : 'kg'})`}
                        value={exercise.weight}
                        onChange={(value) => updateExercise(dayIndex, exerciseIndex, { weight: value })}
                      />
                      <CompactField
                        label="Rest (s)"
                        value={exercise.rest}
                        onChange={(value) => updateExercise(dayIndex, exerciseIndex, { rest: value })}
                      />
                    </div>
                  </li>
                ))}
              </ol>
            )}
          </Card>
        ))}

        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            onClick={() =>
              setDays([...days, { key: newKey(), name: `Day ${days.length + 1}`, exercises: [] }])
            }
          >
            Add a day
          </Button>
          {!isNew ? (
            <Button variant="danger" onClick={() => remove.mutate()} disabled={remove.isPending}>
              {remove.isPending ? 'Deleting…' : 'Delete routine'}
            </Button>
          ) : null}
        </div>

        {save.error ? <ErrorState error={save.error} /> : null}
        {remove.error ? <ErrorState error={remove.error} /> : null}
      </div>

      <ExercisePicker
        open={pickerFor !== null}
        onClose={() => setPickerFor(null)}
        onPick={(exercise) => {
          if (pickerFor !== null) addExercise(pickerFor, exercise)
        }}
      />
    </>
  )
}

function CompactField({
  label,
  value,
  onChange,
}: {
  label: string
  value: string
  onChange: (value: string) => void
}) {
  return (
    <label className="flex flex-col gap-1">
      <span className="text-[11px] text-ink-3">{label}</span>
      <input
        inputMode="decimal"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        className="numeric rounded-[var(--radius-data)] border border-line bg-canvas px-2 py-1.5 text-sm text-ink focus:border-endurance focus:outline-none"
      />
    </label>
  )
}

function toInt(raw: string): number | null {
  const value = parseDecimal(raw)
  if (value === null) return null
  return Math.round(value)
}

export { parseISODate }
