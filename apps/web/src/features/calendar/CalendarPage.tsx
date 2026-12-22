import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../../lib/api'
import type { CalendarDay, CalendarKind } from '../../lib/api'
import {
  addDays,
  formatDate,
  formatVolume,
  monthLabel,
  parseISODate,
  todayISO,
  toISODate,
} from '../../lib/format'
import { EmptyState, ErrorState, LoadingBlock, Modal, Pill } from '../../components/feedback'
import { Button, Card } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'

const KIND_STYLE: Record<CalendarKind, string> = {
  completed: 'border-pr/50 bg-pr/10',
  in_progress: 'border-warn/60 bg-warn/10',
  planned: 'border-endurance/40 bg-endurance/5',
  missed: 'border-danger/30 bg-danger/5',
  rest: 'border-line bg-transparent',
  run: 'border-endurance/30 bg-endurance/[0.04]',
}

const KIND_LABEL: Record<CalendarKind, string> = {
  completed: 'Completed',
  in_progress: 'In progress',
  planned: 'Planned',
  missed: 'Missed',
  rest: 'Rest',
  run: 'Run',
}

const KIND_TONE = {
  completed: 'ok',
  in_progress: 'warn',
  planned: 'info',
  missed: 'danger',
  rest: 'neutral',
  run: 'info',
} as const

/** Monday-first grid covering the whole month plus the leading/trailing days. */
function monthGrid(monthStart: string): { from: string; to: string } {
  const first = parseISODate(monthStart)
  const offset = (first.getDay() + 6) % 7
  const from = addDays(monthStart, -offset)
  return { from, to: addDays(from, 41) }
}

export function CalendarPage() {
  const { settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const today = todayISO()

  const [monthStart, setMonthStart] = useState(() => `${today.slice(0, 7)}-01`)
  const [selected, setSelected] = useState<CalendarDay | null>(null)

  const range = useMemo(() => monthGrid(monthStart), [monthStart])
  const calendar = useQuery({
    queryKey: ['calendar', range.from, range.to],
    queryFn: () => api.calendar(range.from, range.to),
  })

  const refresh = () => {
    queryClient.invalidateQueries({ queryKey: ['calendar'] })
    queryClient.invalidateQueries({ queryKey: ['overview'] })
    queryClient.invalidateQueries({ queryKey: ['workouts'] })
  }

  const start = useMutation({
    mutationFn: (day: CalendarDay) =>
      api.startWorkout({
        name: day.planned?.day_name ?? 'Workout',
        routine_id: day.planned?.routine_id,
        routine_day_position: day.planned?.day_position,
        local_date: day.date,
      }),
    onSuccess: (workout) => {
      refresh()
      setSelected(null)
      navigate(`/sessions/${workout.id}`)
    },
  })

  const markRest = useMutation({
    mutationFn: (date: string) => api.setCalendarDay(date, { kind: 'rest' }),
    onSuccess: () => {
      refresh()
      setSelected(null)
    },
  })

  const clearOverride = useMutation({
    mutationFn: (date: string) => api.clearCalendarDay(date),
    onSuccess: () => {
      refresh()
      setSelected(null)
    },
  })

  const days = calendar.data?.days ?? []
  const weeks: CalendarDay[][] = []
  for (let i = 0; i < days.length; i += 7) weeks.push(days.slice(i, i + 7))

  const shiftMonth = (delta: number) => {
    const date = parseISODate(monthStart)
    date.setMonth(date.getMonth() + delta)
    setMonthStart(toISODate(new Date(date.getFullYear(), date.getMonth(), 1)))
  }

  return (
    <>
      <PageHeader
        eyebrow="Plan"
        title="Calendar"
        subtitle="Planned days and what you actually did, side by side."
        actions={
          <>
            <Button variant="ghost" onClick={() => shiftMonth(-1)} aria-label="Previous month">
              ←
            </Button>
            <span className="numeric min-w-28 text-center text-sm text-ink">{monthLabel(monthStart)}</span>
            <Button variant="ghost" onClick={() => shiftMonth(1)} aria-label="Next month">
              →
            </Button>
          </>
        }
      />

      <Card>
        {calendar.isLoading ? (
          <LoadingBlock rows={5} label="Loading the calendar" />
        ) : calendar.error ? (
          <ErrorState error={calendar.error} onRetry={() => calendar.refetch()} />
        ) : days.length === 0 ? (
          <EmptyState
            title="Nothing to show"
            body="Set a weekly plan in Routines and it will appear here."
            action={
              <Link to="/routines">
                <Button variant="secondary">Set up a plan</Button>
              </Link>
            }
          />
        ) : (
          <div className="-mx-1 overflow-x-auto">
            <div className="min-w-[640px] px-1">
              <div className="grid grid-cols-7 gap-1 pb-1">
                {['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'].map((day) => (
                  <div
                    key={day}
                    className="px-1 py-1 text-[11px] font-medium uppercase tracking-[0.1em] text-ink-3"
                  >
                    {day}
                  </div>
                ))}
              </div>

              {weeks.map((week) => (
                <div key={week[0]?.date} className="grid grid-cols-7 gap-1 pb-1">
                  {week.map((day) => {
                    const outside = day.date.slice(0, 7) !== monthStart.slice(0, 7)
                    const isToday = day.date === today
                    return (
                      <button
                        key={day.date}
                        type="button"
                        onClick={() => setSelected(day)}
                        className={`flex min-h-[76px] flex-col gap-1 rounded-[var(--radius-data)] border p-1.5 text-left transition-colors hover:border-ink-3 ${
                          KIND_STYLE[day.kind]
                        } ${outside ? 'opacity-40' : ''}`}
                      >
                        <span
                          className={`numeric text-[11px] ${
                            isToday ? 'font-semibold text-ink' : 'text-ink-3'
                          }`}
                        >
                          {day.date.slice(8)}
                          {isToday ? ' · today' : ''}
                        </span>
                        {day.planned ? (
                          <span className="line-clamp-2 text-[11px] leading-tight text-ink-2">
                            {day.planned.day_name}
                          </span>
                        ) : day.kind === 'run' ? (
                          <span className="line-clamp-2 text-[11px] leading-tight text-ink-2">
                            {day.label || 'Run'}
                          </span>
                        ) : (
                          <span className="text-[11px] text-ink-3">Rest</span>
                        )}
                        {day.workouts.length > 0 ? (
                          <span className="numeric text-[10px] text-ink-3">
                            {day.workouts.length > 1
                              ? `${day.workouts.length} sessions`
                              : formatVolume(day.workouts[0]?.volume_kg ?? 0, units)}
                          </span>
                        ) : null}
                      </button>
                    )
                  })}
                </div>
              ))}
            </div>
          </div>
        )}
      </Card>

      <Modal open={selected !== null} title={selected ? formatDate(selected.date) : ''} onClose={() => setSelected(null)}>
        {selected ? (
          <div className="flex flex-col gap-4">
            <div className="flex items-center gap-2">
              <Pill tone={KIND_TONE[selected.kind]}>{KIND_LABEL[selected.kind]}</Pill>
              {selected.planned ? (
                <span className="text-sm text-ink">
                  {selected.planned.day_name}
                  <span className="text-ink-3"> · {selected.planned.routine_name}</span>
                </span>
              ) : (
                <span className="text-sm text-ink-3">Nothing planned</span>
              )}
            </div>

          {selected.workouts.length > 0 ? (
              <ul className="flex flex-col divide-y divide-line rounded-[var(--radius-data)] border border-line">
                {selected.workouts.map((workout) => (
                  <li key={workout.id} className="flex items-center justify-between gap-2 px-3 py-2">
                    <div className="min-w-0">
                      <Link to={`/sessions/${workout.id}`} className="text-sm text-ink hover:underline">
                        {workout.name}
                      </Link>
                      <p className="numeric text-[11px] text-ink-3">
                        {workout.working_sets} sets · {formatVolume(workout.volume_kg, units)}
                      </p>
                    </div>
                    <Pill tone={workout.status === 'completed' ? 'ok' : 'warn'}>
                      {workout.status === 'completed' ? 'Completed' : 'In progress'}
                    </Pill>
                  </li>
                ))}
              </ul>
            ) : null}

            <div className="flex flex-wrap gap-2">
              {selected.planned || selected.workouts.some((w) => w.status === 'in_progress') ? null : (
                <Button
                  onClick={() =>
                    start.mutate({
                      ...selected,
                      planned: selected.planned ?? null,
                    })
                  }
                  disabled={start.isPending}
                >
                  Start an empty session
                </Button>
              )}

              {selected.planned ? (
                <Button onClick={() => start.mutate(selected)} disabled={start.isPending}>
                  {start.isPending ? 'Starting…' : 'Start this session'}
                </Button>
              ) : null}

              {selected.kind !== 'rest' ? (
                <Button
                  variant="secondary"
                  onClick={() => markRest.mutate(selected.date)}
                  disabled={markRest.isPending}
                >
                  Mark as rest
                </Button>
              ) : (
                <Button
                  variant="secondary"
                  onClick={() => clearOverride.mutate(selected.date)}
                  disabled={clearOverride.isPending}
                >
                  Restore the plan
                </Button>
              )}
            </div>

            {start.error ? <ErrorState error={start.error} /> : null}
            {markRest.error ? <ErrorState error={markRest.error} /> : null}
            {clearOverride.error ? <ErrorState error={clearOverride.error} /> : null}
          </div>
        ) : null}
      </Modal>
    </>
  )
}
