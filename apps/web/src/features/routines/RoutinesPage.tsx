import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { api } from '../../lib/api'
import type { Routine, Schedule, ScheduleEntry } from '../../lib/api'
import { EmptyState, ErrorState, LoadingBlock, Pill, Segmented } from '../../components/feedback'
import { Button, Card, Field, SectionTitle, SelectField } from '../../components/ui'
import { PageHeader } from '../../components/Shell'

const WEEKDAYS = [
  { value: 1, label: 'Monday' },
  { value: 2, label: 'Tuesday' },
  { value: 3, label: 'Wednesday' },
  { value: 4, label: 'Thursday' },
  { value: 5, label: 'Friday' },
  { value: 6, label: 'Saturday' },
  { value: 0, label: 'Sunday' },
]

function planKey(routineId: string, dayPosition: number) {
  return `${routineId}#${dayPosition}`
}

export function RoutinesPage() {
  const queryClient = useQueryClient()
  const routines = useQuery({ queryKey: ['routines'], queryFn: api.routines })
  const schedule = useQuery({ queryKey: ['schedule'], queryFn: api.schedule })

  const [mode, setMode] = useState<'weekly' | 'rotation'>('weekly')
  const [week, setWeek] = useState<Record<number, string>>({})
  const [rotation, setRotation] = useState<string[]>([])
  const [saved, setSaved] = useState(false)

  // Seed the editor once the server data arrives.
  useEffect(() => {
    if (!schedule.data) return
    setMode(schedule.data.mode)
    const nextWeek: Record<number, string> = {}
    for (const entry of schedule.data.week) {
      nextWeek[entry.weekday ?? 0] = planKey(entry.routine_id, entry.day_position)
    }
    setWeek(nextWeek)
    setRotation(schedule.data.rotation.map((e) => planKey(e.routine_id, e.day_position)))
  }, [schedule.data])

  const options = (routines.data?.routines ?? []).flatMap((routine) =>
    (routine.days ?? []).map((day) => ({
      value: planKey(routine.id, day.position),
      label: `${routine.name} · ${day.name}`,
    })),
  )

  const save = useMutation({
    mutationFn: () => {
      const toEntry = (key: string): ScheduleEntry => {
        const [routineId = '', position = '0'] = key.split('#')
        return { routine_id: routineId, day_position: Number(position) }
      }
      const payload: Schedule = {
        mode,
        week: Object.entries(week)
          .filter(([, key]) => key !== '')
          .map(([weekday, key]) => ({ ...toEntry(key), weekday: Number(weekday) })),
        rotation: rotation.filter((key) => key !== '').map(toEntry),
      }
      return api.saveSchedule(payload)
    },
    onSuccess: () => {
      setSaved(true)
      queryClient.invalidateQueries({ queryKey: ['schedule'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
    },
  })

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteRoutine(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['routines'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      queryClient.invalidateQueries({ queryKey: ['schedule'] })
    },
  })

  return (
    <>
      <PageHeader
        eyebrow="Plan"
        title="Routines"
        subtitle="Build the work once, then schedule it."
        actions={
          <Link to="/routines/new">
            <Button>New routine</Button>
          </Link>
        }
      />

      <div className="flex flex-col gap-5">
        <Card>
          <SectionTitle hint={`${routines.data?.routines.length ?? 0} total`}>Your routines</SectionTitle>

          {routines.isLoading ? (
            <LoadingBlock rows={3} label="Loading routines" />
          ) : routines.error ? (
            <ErrorState error={routines.error} onRetry={() => routines.refetch()} />
          ) : routines.data?.routines.length === 0 ? (
            <EmptyState
              title="No routines yet"
              body="A routine is a set of days, each with ordered exercises and targets."
              action={
                <Link to="/routines/new">
                  <Button>Create your first routine</Button>
                </Link>
              }
            />
          ) : (
            <ul className="grid gap-3 sm:grid-cols-2">
              {routines.data?.routines.map((routine) => (
                <RoutineCard
                  key={routine.id}
                  routine={routine}
                  onDelete={() => remove.mutate(routine.id)}
                  deleting={remove.isPending && remove.variables === routine.id}
                />
              ))}
            </ul>
          )}
          {remove.error ? <div className="mt-3"><ErrorState error={remove.error} /></div> : null}
        </Card>

        <Card>
          <SectionTitle hint={mode === 'weekly' ? 'fixed weekdays' : 'A → B → C'}>Schedule</SectionTitle>

          {schedule.isLoading ? (
            <LoadingBlock rows={3} label="Loading the schedule" />
          ) : schedule.error ? (
            <ErrorState error={schedule.error} onRetry={() => schedule.refetch()} />
          ) : options.length === 0 ? (
            <EmptyState
              title="Create a routine first"
              body="Once a routine exists, its days can be assigned to weekdays or a rotation."
            />
          ) : (
            <div className="flex flex-col gap-4">
              <Segmented
                label="Schedule mode"
                value={mode}
                onChange={(value) => {
                  setMode(value)
                  setSaved(false)
                }}
                options={[
                  { value: 'weekly', label: 'Weekly plan' },
                  { value: 'rotation', label: 'Rotation' },
                ]}
              />

              {mode === 'weekly' ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  {WEEKDAYS.map((day) => (
                    <SelectField
                      key={day.value}
                      label={day.label}
                      value={week[day.value] ?? ''}
                      options={[{ value: '', label: 'Rest' }, ...options]}
                      onChange={(event) => {
                        setWeek({ ...week, [day.value]: event.target.value })
                        setSaved(false)
                      }}
                    />
                  ))}
                </div>
              ) : (
                <div className="flex flex-col gap-3">
                  {rotation.length === 0 ? (
                    <p className="text-sm text-ink-3">
                      No rotation yet. Add the days in the order you want to cycle through them.
                    </p>
                  ) : null}
                  {rotation.map((key, index) => (
                    <div key={`${key}-${index}`} className="flex items-end gap-2">
                      <span className="numeric w-6 pb-2 text-xs text-ink-3">{index + 1}</span>
                      <div className="flex-1">
                        <SelectField
                          label={`Slot ${index + 1}`}
                          value={key}
                          options={options}
                          onChange={(event) => {
                            const next = [...rotation]
                            next[index] = event.target.value
                            setRotation(next)
                            setSaved(false)
                          }}
                        />
                      </div>
                      <Button
                        variant="ghost"
                        onClick={() => {
                          setRotation(rotation.filter((_, i) => i !== index))
                          setSaved(false)
                        }}
                      >
                        Remove
                      </Button>
                    </div>
                  ))}
                  <div>
                    <Button
                      variant="secondary"
                      onClick={() => {
                        setRotation([...rotation, options[0]?.value ?? ''])
                        setSaved(false)
                      }}
                    >
                      Add a slot
                    </Button>
                  </div>
                </div>
              )}

              <div className="flex items-center gap-3">
                <Button onClick={() => save.mutate()} disabled={save.isPending}>
                  {save.isPending ? 'Saving…' : 'Save schedule'}
                </Button>
                {saved && !save.isPending ? (
                  <span role="status" className="text-xs text-pr">
                    Saved
                  </span>
                ) : null}
              </div>
              {save.error ? <ErrorState error={save.error} /> : null}
            </div>
          )}
        </Card>
      </div>
    </>
  )
}

function RoutineCard({
  routine,
  onDelete,
  deleting,
}: {
  routine: Routine
  onDelete: () => void
  deleting: boolean
}) {
  const [confirming, setConfirming] = useState(false)

  return (
    <li className="flex flex-col gap-2 rounded-[var(--radius-data)] border border-line bg-canvas p-3">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <Link to={`/routines/${routine.id}`} className="truncate text-sm font-medium text-ink hover:underline">
            {routine.name}
          </Link>
          <p className="numeric text-[11px] text-ink-3">
            {routine.day_count} days · {routine.exercise_count} exercises · v{routine.version_no}
          </p>
        </div>
        <Pill>{routine.goal ?? 'general'}</Pill>
      </div>

      <ul className="flex flex-wrap gap-1">
        {(routine.days ?? []).map((day) => (
          <li key={day.id} className="rounded-full border border-line px-2 py-0.5 text-[11px] text-ink-2">
            {day.name}
          </li>
        ))}
      </ul>

      <div className="mt-1 flex items-center gap-2">
        <Link to={`/routines/${routine.id}`}>
          <Button variant="secondary">Edit</Button>
        </Link>
        {confirming ? (
          <>
            <Button variant="danger" onClick={onDelete} disabled={deleting}>
              {deleting ? 'Deleting…' : 'Confirm'}
            </Button>
            <Button variant="ghost" onClick={() => setConfirming(false)}>
              Cancel
            </Button>
          </>
        ) : (
          <Button variant="ghost" onClick={() => setConfirming(true)}>
            Delete
          </Button>
        )}
      </div>
    </li>
  )
}

export { Field }
