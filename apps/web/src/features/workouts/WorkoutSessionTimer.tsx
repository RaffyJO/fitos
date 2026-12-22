import { useEffect, useRef, useState } from 'react'
import { formatClock } from '../../lib/format'
import { Pill } from '../../components/feedback'
import { Button } from '../../components/ui'
import type { Workout } from '../../lib/api'

/**
 * Project a session's clock forward from server state.
 *
 * The interval is a *renderer*, not a source of truth: every tick is recomputed
 * from `elapsed_seconds` + `server_now`, so a refresh, a sleeping laptop or a
 * background tab cannot drift the total. Only an in-progress session ticks; a
 * paused or finished one is static.
 */
export function useSessionClock(workout: Workout | undefined, tickMs = 1000) {
  const anchor = useRef<{ elapsed: number; at: number } | null>(null)
  const [, force] = useState(0)

  // Re-anchor whenever the server answers.
  if (workout) {
    if (
      anchor.current === null ||
      anchor.current.elapsed !== workout.elapsed_seconds ||
      anchor.current.at !== Date.parse(workout.server_now)
    ) {
      anchor.current = { elapsed: workout.elapsed_seconds, at: Date.parse(workout.server_now) }
    }
  }

  useEffect(() => {
    if (workout?.status !== 'in_progress' || !anchor.current) return
    const id = window.setInterval(() => force((value) => value + 1), tickMs)
    return () => window.clearInterval(id)
  }, [workout?.status, workout?.elapsed_seconds, workout?.server_now, tickMs])

  if (!workout || !anchor.current) return 0
  if (workout.status !== 'in_progress') return workout.elapsed_seconds

  const since = Math.max(0, Date.now() - anchor.current.at) / 1000
  return anchor.current.elapsed + Math.floor(since)
}

const STATUS_LABEL: Record<string, string> = {
  in_progress: 'Workout in progress',
  paused: 'Paused',
  completed: 'Completed',
  discarded: 'Discarded',
  planned: 'Planned',
  skipped: 'Skipped',
}

export interface WorkoutSessionTimerProps {
  workout: Workout
  onPause: () => void
  onResume: () => void
  onFinish: () => void
  onDiscard: () => void
  busy?: boolean
}

/**
 * The session clock. Server-projected, large enough to read at arm's length, and
 * sticky on mobile so it stays visible while sets are logged further down.
 */
export function WorkoutSessionTimer({
  workout,
  onPause,
  onResume,
  onFinish,
  onDiscard,
  busy = false,
}: WorkoutSessionTimerProps) {
  const elapsed = useSessionClock(workout)
  const live = workout.status === 'in_progress' || workout.status === 'paused'

  return (
    <section
      aria-live="off"
      className="sticky top-0 z-20 -mx-4 mb-4 border-b border-line bg-panel/95 px-4 py-3 backdrop-blur md:static md:mx-0 md:rounded-[var(--radius-data)] md:border md:px-5 md:py-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span
            className={`text-[11px] font-semibold uppercase tracking-[0.14em] ${
              live ? 'text-ink-3' : 'text-pr'
            }`}
          >
            {STATUS_LABEL[workout.status] ?? workout.status}
          </span>
          {workout.status === 'paused' ? <Pill tone="warn">paused</Pill> : null}
          {workout.status === 'in_progress' ? (
            <span className="flex items-center gap-1.5 text-[11px] text-ink-3">
              <span className="inline-block h-1.5 w-1.5 animate-pulse rounded-full bg-danger" />
              recording
            </span>
          ) : null}
        </div>

        <div className="flex items-center gap-2">
          {workout.status === 'in_progress' ? (
            <Button variant="secondary" onClick={onPause} disabled={busy}>
              Pause
            </Button>
          ) : null}
          {workout.status === 'paused' ? (
            <Button variant="secondary" onClick={onResume} disabled={busy}>
              Resume
            </Button>
          ) : null}
          {live ? (
            <>
              <Button variant="ghost" onClick={onDiscard} disabled={busy}>
                Discard
              </Button>
              <Button onClick={onFinish} disabled={busy}>
                {busy ? 'Finishing…' : 'Finish workout'}
              </Button>
            </>
          ) : null}
        </div>
      </div>

      <div className="mt-2 flex flex-wrap items-baseline gap-3">
        <output
          className="numeric text-4xl font-semibold leading-none tracking-tight text-ink md:text-5xl"
          aria-label="Elapsed time"
        >
          {formatClock(elapsed)}
        </output>
        {workout.started_at ? (
          <span className="numeric text-xs text-ink-3">
            started{' '}
            {new Date(workout.started_at).toLocaleTimeString(undefined, {
              hour: '2-digit',
              minute: '2-digit',
            })}
          </span>
        ) : null}
        {workout.status === 'completed' && workout.duration_seconds !== null ? (
          <span className="text-xs text-ink-3">duration is frozen</span>
        ) : null}
      </div>
    </section>
  )
}
