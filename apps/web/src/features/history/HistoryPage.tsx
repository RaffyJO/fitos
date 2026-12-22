import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { api } from '../../lib/api'
import { addDays, formatClock, formatDate, formatVolume, relativeDay, todayISO } from '../../lib/format'
import { EmptyState, ErrorState, LoadingBlock, Segmented } from '../../components/feedback'
import { Button, Card, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'
import { StatusPill } from '../dashboard/DashboardPage'

type Range = '30' | '90' | 'all'

export function HistoryPage() {
  const { settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const [range, setRange] = useState<Range>('90')

  const from = useMemo(() => {
    if (range === 'all') return undefined
    return addDays(todayISO(), -Number(range))
  }, [range])

  const workouts = useQuery({
    queryKey: ['workouts', 'history', range],
    queryFn: () => api.workouts({ from, limit: 200 }),
  })

  const list = workouts.data?.workouts ?? []
  const completed = list.filter((w) => w.status === 'completed')
  const totalVolume = completed.reduce((sum, w) => sum + w.volume_kg, 0)

  return (
    <>
      <PageHeader
        eyebrow="Log"
        title="History"
        subtitle={`${completed.length} completed sessions · ${formatVolume(totalVolume, units)} moved`}
        actions={
          <Segmented
            label="Date range"
            value={range}
            onChange={setRange}
            options={[
              { value: '30', label: '30 days' },
              { value: '90', label: '90 days' },
              { value: 'all', label: 'All' },
            ]}
          />
        }
      />

      <Card>
        <SectionTitle hint="newest first">Sessions</SectionTitle>

        {workouts.isLoading ? (
          <LoadingBlock rows={5} label="Loading history" />
        ) : workouts.error ? (
          <ErrorState error={workouts.error} onRetry={() => workouts.refetch()} />
        ) : list.length === 0 ? (
          <EmptyState
            title="No sessions in this range"
            body="Widen the range, or start a workout from the calendar."
            action={
              <Link to="/calendar">
                <Button variant="secondary">Open calendar</Button>
              </Link>
            }
          />
        ) : (
          <ul className="flex flex-col divide-y divide-line">
            {list.map((workout) => (
              <li key={workout.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
                <div className="min-w-0">
                  <Link to={`/sessions/${workout.id}`} className="text-sm font-medium text-ink hover:underline">
                    {workout.name}
                  </Link>
                  <p className="numeric text-[11px] text-ink-3">
                    {formatDate(workout.local_date)} · {relativeDay(workout.local_date)} ·{' '}
                    {workout.exercise_count} exercises · {workout.working_sets} sets ·{' '}
                    {formatClock(workout.duration_seconds)}
                  </p>
                </div>
                <div className="flex items-center gap-3">
                  <span className="numeric text-sm text-load">{formatVolume(workout.volume_kg, units)}</span>
                  <StatusPill status={workout.status} />
                  {workout.status === 'completed' ? (
                    <Link to={`/workouts/${workout.id}/summary`}>
                      <Button variant="ghost">Summary</Button>
                    </Link>
                  ) : null}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  )
}
