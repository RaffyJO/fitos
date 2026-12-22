import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '../../lib/api'
import { formatClock, formatDate, formatWeight } from '../../lib/format'
import { ErrorState, LoadingBlock, Pill } from '../../components/feedback'
import { Button, Card, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'
import { WorkoutShareModal } from '../share/WorkoutShareModal'
import type { CardStats } from '../share/cards'

/**
 * The post-workout summary. Every number comes from the server's own aggregate,
 * so the page cannot disagree with the history list or the share card.
 */
export function WorkoutSummaryPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const { user, settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const [sharing, setSharing] = useState(false)

  const summary = useQuery({
    queryKey: ['workout-summary', id],
    queryFn: () => api.workoutSummary(id!),
    enabled: Boolean(id),
  })

  if (summary.isLoading) {
    return (
      <>
        <PageHeader eyebrow="Summary" title="Loading…" />
        <LoadingBlock rows={4} label="Loading the summary" />
      </>
    )
  }

  if (summary.error) {
    return (
      <>
        <PageHeader eyebrow="Summary" title="Summary" />
        <ErrorState error={summary.error} onRetry={() => summary.refetch()} />
      </>
    )
  }

  const stats = summary.data!.summary
  const records = summary.data!.records

  const cardStats: CardStats = {
    title: stats.name,
    date: formatDate(stats.local_date),
    durationSeconds: stats.duration_seconds,
    volumeKg: stats.volume_kg,
    sets: stats.working_sets,
    exercises: stats.exercise_count,
    records: records.length,
    unit: units,
    muscles: stats.muscles.map((muscle) => ({ muscle: muscle.muscle, share: muscle.share })),
  }

  return (
    <>
      <PageHeader
        eyebrow="Summary"
        title={`${stats.name} completed`}
        subtitle={`${formatDate(stats.local_date)}${
          stats.ended_at
            ? ` · finished ${new Date(stats.ended_at).toLocaleTimeString(undefined, {
                hour: '2-digit',
                minute: '2-digit',
              })}`
            : ''
        }`}
        actions={
          <>
            <Button variant="secondary" onClick={() => navigate(`/sessions/${stats.workout_id}`)}>
              View details
            </Button>
            <Button onClick={() => setSharing(true)}>Share workout</Button>
          </>
        }
      />

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
        <Card>
          <SectionTitle hint={`${stats.exercise_count} exercises`}>Session</SectionTitle>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
            <Metric label="Duration" value={formatClock(stats.duration_seconds)} big />
            <Metric label="Volume" value={formatWeight(stats.volume_kg, units)} big />
            <Metric label="Sets" value={String(stats.working_sets)} />
            <Metric label="Reps" value={String(stats.rep_count)} />
          </div>

          {stats.duration_seconds === null ? (
            <p className="mt-4 rounded-[var(--radius-data)] border border-line px-3 py-2 text-xs text-ink-3">
              This session predates the timer, so its duration was not recorded. It is not shown as
              zero.
            </p>
          ) : null}

          <div className="mt-5 border-t border-line pt-4">
            <SectionTitle hint={`${stats.working_sets} working sets`}>Muscle groups</SectionTitle>
            {stats.muscles.length === 0 ? (
              <p className="text-xs text-ink-3">
                No working sets were recorded, so there is nothing to group.
              </p>
            ) : (
              <ul className="flex flex-col gap-2">
                {stats.muscles.map((muscle) => (
                  <li key={muscle.muscle} className="flex items-center gap-3">
                    <span className="w-24 shrink-0 text-xs capitalize text-ink-2">{muscle.muscle}</span>
                    <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-raised">
                      <span
                        className="block h-full rounded-full bg-endurance"
                        style={{ width: `${Math.max(4, Math.round(muscle.share * 100))}%` }}
                      />
                    </span>
                    <span className="numeric w-16 text-right text-[11px] text-ink-3">
                      {Math.round(muscle.share * 100)}% · {muscle.sets} sets
                    </span>
                  </li>
                ))}
              </ul>
            )}
            <p className="mt-3 text-[11px] text-ink-3">
              Grouped by each exercise's primary muscles. This is a coaching label for volume, not a
              measurement of muscle activation.
            </p>
          </div>
        </Card>

        <div className="flex flex-col gap-4">
          <Card>
            <SectionTitle hint={String(records.length)}>Personal records</SectionTitle>
            {records.length === 0 ? (
              <p className="text-xs text-ink-3">
                No records set in this session. That is normal: records need a best-ever effort.
              </p>
            ) : (
              <ul className="flex flex-col divide-y divide-line">
                {records.map((record) => (
                  <li key={record.exercise_id} className="flex items-center justify-between gap-3 py-2">
                    <span className="min-w-0 truncate text-sm text-ink">{record.exercise_name}</span>
                    <Pill tone="ok">{formatWeight(record.e1rm_kg, units)} e1RM</Pill>
                  </li>
                ))}
              </ul>
            )}
            <p className="mt-3 text-[11px] text-ink-3">
              Records are matched by session date, so a second session on the same day may share them.
            </p>
          </Card>

          <Card>
            <SectionTitle>Next</SectionTitle>
            <div className="flex flex-col gap-2">
              <Link to="/history">
                <Button variant="secondary">Back to history</Button>
              </Link>
              <Link to="/">
                <Button variant="ghost">Back to dashboard</Button>
              </Link>
            </div>
          </Card>
        </div>
      </div>

      <WorkoutShareModal
        stats={cardStats}
        open={sharing}
        onClose={() => setSharing(false)}
        defaultDisplayName=""
      />
      {user ? null : null}
    </>
  )
}

function Metric({
  label,
  value,
  big = false,
}: {
  label: string
  value: string
  big?: boolean
}) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">{label}</span>
      <span
        className={`numeric font-semibold text-ink ${big ? 'text-2xl' : 'text-lg'}`}
      >
        {value}
      </span>
    </div>
  )
}
