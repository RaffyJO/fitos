import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import type { ReactNode } from 'react'
import { api } from '../../lib/api'
import type { AnalyticsPeriod, CalendarDay, MetricSource, UnitSystem } from '../../lib/api'
import {
  distanceUnit,
  distanceValue,
  formatDateShort,
  formatDistance,
  formatHours,
  formatNumber,
  formatPace,
  formatVolume,
  formatWeight,
  relativeDay,
  todayISO,
  weekdayShort,
  weightFromKg,
  weightUnit,
} from '../../lib/format'
import { BarChart, LineChart } from '../../components/charts'
import { EmptyState, ErrorState, LoadingBlock, Pill, Stat } from '../../components/feedback'
import { Button, Card, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'

export function DashboardPage() {
  const { user, settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const today = todayISO()

  const records = useQuery({ queryKey: ['records'], queryFn: api.records })
  const analytics = useQuery({
    queryKey: ['analytics', 12, 6],
    queryFn: () => api.analytics({ weeks: 12, months: 6 }),
  })
  const todayPlan = useQuery({
    queryKey: ['calendar', today, today],
    queryFn: () => api.calendar(today, today),
  })
  const recent = useQuery({
    queryKey: ['workouts', 'recent'],
    queryFn: () => api.workouts({ limit: 6 }),
  })

  const start = useMutation({
    mutationFn: (day: CalendarDay | null) =>
      api.startWorkout({
        name: day?.planned?.day_name ?? 'Workout',
        routine_id: day?.planned?.routine_id,
        routine_day_position: day?.planned?.day_position,
        local_date: today,
      }),
    onSuccess: (workout) => {
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
      queryClient.invalidateQueries({ queryKey: ['workouts'] })
      navigate(`/sessions/${workout.id}`)
    },
  })

  const day = todayPlan.data?.days[0]
  const inProgress = day?.workouts?.find((w) => w.status === 'in_progress')
  const completedToday = day?.workouts?.filter((w) => w.status === 'completed') ?? []

  // Every number below comes from /stats/analytics, computed server-side from the
  // persisted rows with the athlete's own time zone and week start.
  const snapshot = analytics.data
  const weeks = snapshot?.weeks ?? []
  const week = snapshot?.current_week
  const month = snapshot?.current_month

  const weekly = (pick: (point: AnalyticsPeriod) => number | null) =>
    weeks.map((point) => ({ x: formatDateShort(point.start), y: pick(point) }))
  const has = (points: { y: number | null }[]) =>
    points.some((point) => point.y !== null && point.y > 0)

  const distanceSeries = weekly((point) => distanceValue(point.running_distance_m, units))
  const volumeSeries = weekly((point) => weightFromKg(point.strength_volume_kg, units))
  const activeDaySeries = weekly((point) => point.active_days)
  const paceSeries = weekly((point) => point.running_pace_s_per_km)
  const hrSeries = weekly((point) => point.running_avg_hr)
  const sleepSeries = weekly((point) => point.sleep_hours_avg)
  const hrvSeries = weekly((point) => point.hrv_avg)
  const weightSeries = weekly((point) =>
    point.weight_kg_avg === null ? null : weightFromKg(point.weight_kg_avg, units),
  )

  return (
    <>
      <PageHeader
        eyebrow={weekdayShort(today)}
        title={`Hello, ${user?.display_name ?? ''}`}
        subtitle={formatDateShort(today)}
        actions={
          <Link to="/calendar">
            <Button variant="secondary">Calendar</Button>
          </Link>
        }
      />

      <div className="flex flex-col gap-5">
        <Card>
          <SectionTitle hint={day ? day.kind : ''}>Today</SectionTitle>

          {todayPlan.isLoading ? (
            <LoadingBlock rows={2} label="Loading today's plan" />
          ) : todayPlan.error ? (
            <ErrorState error={todayPlan.error} onRetry={() => todayPlan.refetch()} />
          ) : (
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="min-w-0">
                {inProgress ? (
                  <>
                    <p className="text-lg font-semibold text-ink">{inProgress.name}</p>
                    <p className="mt-0.5 text-sm text-ink-3">
                      Session in progress · {inProgress.working_sets} sets logged
                    </p>
                  </>
                ) : day?.planned ? (
                  <>
                    <p className="text-lg font-semibold text-ink">{day.planned.day_name}</p>
                    <p className="mt-0.5 text-sm text-ink-3">{day.planned.routine_name}</p>
                  </>
                ) : completedToday.length > 0 ? (
                  <>
                    <p className="text-lg font-semibold text-ink">Done for today</p>
                    <p className="mt-0.5 text-sm text-ink-3">
                      {formatVolume(completedToday.reduce((sum, w) => sum + w.volume_kg, 0), units)} moved
                    </p>
                  </>
                ) : (
                  <>
                    <p className="text-lg font-semibold text-ink">Rest day</p>
                    <p className="mt-0.5 text-sm text-ink-3">Nothing planned. You can still train.</p>
                  </>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {inProgress ? (
                  <Link to={`/sessions/${inProgress.id}`}>
                    <Button>Continue session</Button>
                  </Link>
                ) : (
                  <>
                    {day?.planned ? (
                      <Button onClick={() => start.mutate(day)} disabled={start.isPending}>
                        {start.isPending ? 'Starting…' : 'Start session'}
                      </Button>
                    ) : null}
                    <Button variant="secondary" onClick={() => start.mutate(null)} disabled={start.isPending}>
                      Empty session
                    </Button>
                  </>
                )}
              </div>
            </div>
          )}

          {start.error ? (
            <div className="mt-3">
              <ErrorState error={start.error} />
            </div>
          ) : null}
        </Card>

        {analytics.isLoading ? (
          <LoadingBlock rows={2} label="Loading your training summary" />
        ) : analytics.error ? (
          <ErrorState error={analytics.error} onRetry={() => analytics.refetch()} />
        ) : week && month ? (
          <div className="grid gap-5 lg:grid-cols-2">
            <Card>
              <SectionTitle
                hint={windowLabel(week)}
                badge={week.partial ? <Pill tone="warn">Partial</Pill> : undefined}
              >
                This week
              </SectionTitle>
              <div className="grid grid-cols-2 gap-6">
                <Stat
                  label="Running"
                  value={formatDistance(week.running_distance_m, units)}
                  hint={[
                    `${week.running_sessions} ${week.running_sessions === 1 ? 'run' : 'runs'}`,
                    week.running_pace_s_per_km ? formatPace(week.running_pace_s_per_km, units) : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                  tone="endurance"
                />
                <Stat
                  label="Strength volume"
                  value={formatVolume(week.strength_volume_kg, units)}
                  hint={`${week.strength_sets} working sets`}
                  tone="load"
                />
                <Stat
                  label="Active days"
                  value={String(week.active_days)}
                  unit={`of ${week.days_total}`}
                  hint="strength or imported activity"
                />
                <Stat
                  label="Sleep"
                  value={formatHours(week.sleep_hours_avg)}
                  hint={
                    week.sleep_nights === 0
                      ? 'no nights recorded'
                      : `${week.sleep_nights} ${week.sleep_nights === 1 ? 'night' : 'nights'}`
                  }
                  tone="recovery"
                />
              </div>
            </Card>

            <Card>
              <SectionTitle hint={windowLabel(month)}>This month</SectionTitle>
              <div className="grid grid-cols-2 gap-6">
                <Stat
                  label="Running"
                  value={formatDistance(month.running_distance_m, units)}
                  hint={`${month.running_sessions} ${month.running_sessions === 1 ? 'run' : 'runs'} · ${formatDistance(month.running_elevation_m, units)} climbed`}
                  tone="endurance"
                />
                <Stat
                  label="Strength volume"
                  value={formatVolume(month.strength_volume_kg, units)}
                  hint={`${month.strength_sessions} ${month.strength_sessions === 1 ? 'session' : 'sessions'}`}
                  tone="load"
                />
                <Stat
                  label="HRV"
                  value={month.hrv_avg === null ? '—' : `${Math.round(month.hrv_avg)}`}
                  unit={month.hrv_avg === null ? undefined : 'ms'}
                  hint={
                    month.hrv_nights === 0
                      ? 'not available'
                      : `last-night avg · ${month.hrv_nights} nights`
                  }
                  tone="recovery"
                />
                <Stat
                  label="Body weight"
                  value={formatWeight(month.weight_kg_avg, units)}
                  hint={
                    month.weight_entries === 0
                      ? 'no weigh-ins'
                      : `mean of ${month.weight_entries} ${month.weight_entries === 1 ? 'day' : 'days'}`
                  }
                />
              </div>
            </Card>
          </div>
        ) : null}

        <div className="grid gap-5 lg:grid-cols-2">
          <ChartCard
            title="Running distance"
            hint={`last ${weeks.length} weeks`}
            source={snapshot?.sources.running_distance}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(distanceSeries)}
            emptyTitle="No running imported yet"
            emptyBody="Connect Garmin in Settings and run a sync. FitOS only charts distances a device measured."
          >
            <BarChart
              points={distanceSeries}
              color="var(--color-endurance)"
              label={`Running distance per week for the last ${weeks.length} weeks, in ${distanceUnit(units)}`}
              valueLabel={`Distance (${distanceUnit(units)})`}
              formatValue={(v) => `${formatNumber(v, 1)} ${distanceUnit(units)}`}
              summary={`You ran ${formatDistance(
                weeks.reduce((sum, point) => sum + point.running_distance_m, 0),
                units,
              )} over ${weeks.reduce((sum, point) => sum + point.running_sessions, 0)} runs in the last ${weeks.length} weeks.`}
            />
          </ChartCard>

          <ChartCard
            title="Running pace"
            hint="weekly, duration ÷ distance"
            source={snapshot?.sources.running_pace}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(paceSeries)}
            emptyTitle="No pace to show"
            emptyBody="Pace needs a run of at least 500 m; below that the figure would be noise."
          >
            <LineChart
              points={paceSeries}
              color="var(--color-endurance)"
              label={`Average running pace per week, in minutes per ${distanceUnit(units)}`}
              valueLabel="Pace"
              formatValue={(v) => formatPace(v, units)}
              summary={paceSummary(weeks, units)}
            />
          </ChartCard>

          <ChartCard
            title="Average heart rate"
            hint="duration-weighted"
            source={snapshot?.sources.running_avg_hr}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(hrSeries)}
            emptyTitle="No heart rate recorded"
            emptyBody="Only runs whose Garmin record includes an average heart rate count here."
          >
            <LineChart
              points={hrSeries}
              color="var(--color-load)"
              label="Duration-weighted average running heart rate per week"
              valueLabel="Average HR"
              formatValue={(v) => `${Math.round(v)} bpm`}
              summary={hrSummary(weeks)}
            />
          </ChartCard>

          <ChartCard
            title="Strength volume"
            hint="working sets only"
            source={snapshot?.sources.strength_volume}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(volumeSeries)}
            emptyTitle="No completed sessions yet"
            emptyBody="Volume appears once you finish a session with working sets. Warm-ups are excluded."
          >
            <BarChart
              points={volumeSeries}
              label={`Strength volume per week in ${weightUnit(units)}`}
              valueLabel={`Volume (${weightUnit(units)})`}
              formatValue={(v) => `${formatNumber(Math.round(v))} ${weightUnit(units)}`}
              summary={`You moved ${formatVolume(
                weeks.reduce((sum, point) => sum + point.strength_volume_kg, 0),
                units,
              )} across ${weeks.reduce((sum, point) => sum + point.strength_sets, 0)} working sets.`}
            />
          </ChartCard>

          <ChartCard
            title="Sleep"
            hint="mean of recorded nights"
            source={snapshot?.sources.sleep}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(sleepSeries)}
            emptyTitle="No sleep data"
            emptyBody="Sleep appears when your Garmin account has sleep summaries for the window."
          >
            <LineChart
              points={sleepSeries}
              color="var(--color-recovery)"
              label="Average sleep per night, by week"
              valueLabel="Sleep"
              formatValue={(v) => formatHours(v)}
              summary={recoverySummary(weeks, (point) => point.sleep_nights, 'night', (point) =>
                point.sleep_hours_avg === null ? null : formatHours(point.sleep_hours_avg),
              )}
            />
          </ChartCard>

          <ChartCard
            title="HRV"
            hint="last-night average"
            source={snapshot?.sources.hrv}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(hrvSeries)}
            emptyTitle="No HRV data"
            emptyBody="HRV is only charted where the device reports a nightly average."
          >
            <LineChart
              points={hrvSeries}
              color="var(--color-recovery)"
              label="Average last-night HRV, by week"
              valueLabel="HRV"
              formatValue={(v) => `${Math.round(v)} ms`}
              summary={recoverySummary(weeks, (point) => point.hrv_nights, 'night', (point) =>
                point.hrv_avg === null ? null : `${Math.round(point.hrv_avg)} ms`,
              )}
            />
          </ChartCard>

          <ChartCard
            title="Body weight"
            hint={`mean per day, ${weightUnit(units)}`}
            source={snapshot?.sources.weight}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(weightSeries)}
            emptyTitle="No weight entries"
            emptyBody="Add a weigh-in on the Body weight page, or sync Garmin where it records weight."
          >
            <LineChart
              points={weightSeries}
              color="var(--color-pr)"
              label={`Average body weight per week in ${weightUnit(units)}`}
              valueLabel={`Weight (${weightUnit(units)})`}
              formatValue={(v) => `${formatNumber(v, 1)} ${weightUnit(units)}`}
              summary={weightSummary(weeks, units)}
            />
          </ChartCard>

          <ChartCard
            title="Consistency"
            hint={`active days per week, last ${weeks.length} weeks`}
            source={snapshot?.sources.active_days}
            loading={analytics.isLoading}
            error={analytics.error}
            onRetry={() => analytics.refetch()}
            hasData={has(activeDaySeries)}
            emptyTitle="No activity yet"
            emptyBody="A day counts once you finish a strength session or a Garmin activity lands on it."
          >
            <BarChart
              points={activeDaySeries}
              color="var(--color-ink-2)"
              label="Active training days per week"
              valueLabel="Active days"
              formatValue={(v) => `${v} ${v === 1 ? 'day' : 'days'}`}
              summary={`You were active on ${weeks.filter((point) => point.active_days > 0).length} of the last ${weeks.length} weeks, at most ${Math.max(0, ...weeks.map((point) => point.active_days))} days in one week.`}
            />
          </ChartCard>
        </div>

        <Card>
          <SectionTitle hint="estimated 1RM">Best lifts</SectionTitle>
          {records.isLoading ? (
            <LoadingBlock rows={3} label="Loading personal records" />
          ) : records.error ? (
            <ErrorState error={records.error} onRetry={() => records.refetch()} />
          ) : records.data?.records.length ? (
            <ul className="flex flex-col divide-y divide-line">
              {records.data.records.slice(0, 5).map((record) => (
                  <li
                    key={record.exercise_id}
                    className="flex items-center justify-between gap-3 py-2 first:pt-0 last:pb-0"
                  >
                    <div className="min-w-0">
                      <Link
                        to={`/progress?exercise=${record.exercise_id}`}
                        className="truncate text-sm text-ink hover:underline"
                      >
                        {record.exercise_name}
                      </Link>
                      <p className="numeric text-[11px] text-ink-3">
                        {relativeDay(record.achieved_on)}
                        {record.previous_e1rm_kg && record.previous_e1rm_kg < record.e1rm_kg
                          ? ` · up from ${formatWeight(record.previous_e1rm_kg, units)}`
                          : ' · first record'}
                      </p>
                    </div>
                    <Pill tone="pr">{formatWeight(record.e1rm_kg, units)}</Pill>
                  </li>
                ))}
              </ul>
            ) : (
              <EmptyState
                title="No records yet"
                body="An estimated 1RM appears once you log a working set with weight and reps."
              />
            )}
        </Card>

        <Card>
          <SectionTitle hint="most recent first">Recent sessions</SectionTitle>
          {recent.isLoading ? (
            <LoadingBlock rows={3} label="Loading recent sessions" />
          ) : recent.error ? (
            <ErrorState error={recent.error} onRetry={() => recent.refetch()} />
          ) : recent.data?.workouts.length ? (
            <ul className="flex flex-col divide-y divide-line">
              {recent.data.workouts.map((workout) => (
                <li
                  key={workout.id}
                  className="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
                >
                  <div className="min-w-0">
                    <Link to={`/sessions/${workout.id}`} className="text-sm text-ink hover:underline">
                      {workout.name}
                    </Link>
                    <p className="numeric text-[11px] text-ink-3">
                      {relativeDay(workout.local_date)} · {workout.exercise_count} exercises ·{' '}
                      {formatVolume(workout.volume_kg, units)}
                    </p>
                  </div>
                  <StatusPill status={workout.status} />
                </li>
              ))}
            </ul>
          ) : (
            <EmptyState
              title="Nothing logged yet"
              body="Start a session from Today or from the calendar."
              action={
                <Link to="/calendar">
                  <Button variant="secondary">Open calendar</Button>
                </Link>
              }
            />
          )}
        </Card>
      </div>
    </>
  )
}

/**
 * A card that owns one chart's loading, empty and error states, so a single
 * failed section never blanks the rest of the dashboard.
 */
function ChartCard({
  title,
  hint,
  source,
  loading,
  error,
  onRetry,
  hasData,
  emptyTitle,
  emptyBody,
  children,
}: {
  title: string
  hint?: string
  source?: MetricSource
  loading: boolean
  error: unknown
  onRetry: () => void
  hasData: boolean
  emptyTitle: string
  emptyBody: string
  children: ReactNode
}) {
  return (
    <Card>
      <SectionTitle hint={hint} badge={<SourceBadge source={source} />}>
        {title}
      </SectionTitle>
      {loading ? (
        <LoadingBlock rows={2} label={`Loading ${title.toLowerCase()}`} />
      ) : error ? (
        <ErrorState error={error} onRetry={onRetry} />
      ) : hasData ? (
        children
      ) : (
        <EmptyState title={emptyTitle} body={emptyBody} />
      )}
    </Card>
  )
}

const sourceLabels: Record<MetricSource, { label: string; tone: 'info' | 'neutral' | 'recovery' }> = {
  garmin: { label: 'Garmin', tone: 'info' },
  local: { label: 'FitOS log', tone: 'neutral' },
  calculated: { label: 'Calculated', tone: 'recovery' },
  mixed: { label: 'Mixed', tone: 'neutral' },
}

/** Says where a figure came from. A FitOS calculation is never shown as a Garmin one. */
function SourceBadge({ source }: { source?: MetricSource }) {
  if (!source) return null
  const meta = sourceLabels[source]
  return <Pill tone={meta.tone}>{meta.label}</Pill>
}

function windowLabel(period: AnalyticsPeriod): string {
  return `${formatDateShort(period.start)} – ${formatDateShort(period.end)}`
}

function paceSummary(weeks: AnalyticsPeriod[], units: UnitSystem): string {
  const measured = weeks.filter((point) => point.running_pace_s_per_km !== null)
  if (measured.length === 0) return 'No week in this window had a run long enough to time.'
  const best = measured.reduce((a, b) =>
    (a.running_pace_s_per_km ?? Infinity) <= (b.running_pace_s_per_km ?? Infinity) ? a : b,
  )
  return `Fastest weekly average: ${formatPace(best.running_pace_s_per_km, units)} in the week of ${formatDateShort(best.start)}. Pace is duration ÷ distance, computed by FitOS, not reported by Garmin.`
}

function hrSummary(weeks: AnalyticsPeriod[]): string {
  const measured = weeks.filter((point) => point.running_avg_hr !== null)
  if (measured.length === 0) return 'No run in this window carried a heart-rate average.'
  const values = measured.map((point) => point.running_avg_hr ?? 0)
  const mean = values.reduce((sum, value) => sum + value, 0) / values.length
  return `Across ${measured.length} weeks with heart rate, the weekly average ranged from ${Math.round(Math.min(...values))} to ${Math.round(Math.max(...values))} bpm (mean ${Math.round(mean)} bpm). Each week weights a run by its duration.`
}

function recoverySummary(
  weeks: AnalyticsPeriod[],
  count: (point: AnalyticsPeriod) => number,
  singular: string,
  value: (point: AnalyticsPeriod) => string | null,
): string {
  const measured = weeks.filter((point) => count(point) > 0)
  const firstPoint = measured[0]
  const lastPoint = measured[measured.length - 1]
  if (!firstPoint || !lastPoint) return `No ${singular}s recorded in this window.`
  const first = value(firstPoint) ?? '—'
  const last = value(lastPoint) ?? '—'
  const total = measured.reduce((sum, point) => sum + count(point), 0)
  if (measured.length === 1) {
    return `${plural(total, singular)} in the week of ${formatDateShort(firstPoint.start)}: ${first}. Other weeks in this window are left blank rather than treated as zero.`
  }
  return `${plural(total, singular)} across ${plural(measured.length, 'week')}. Earliest week ${first}, latest week ${last}. Weeks without data are left blank rather than treated as zero.`
}

function weightSummary(weeks: AnalyticsPeriod[], units: UnitSystem): string {
  const measured = weeks.filter((point) => point.weight_kg_avg !== null)
  const firstPoint = measured[0]
  const lastPoint = measured[measured.length - 1]
  if (!firstPoint || !lastPoint) return 'No weigh-ins in this window.'
  const first = firstPoint.weight_kg_avg ?? 0
  const last = lastPoint.weight_kg_avg ?? 0
  if (measured.length === 1) {
    return `One week with weigh-ins: ${formatWeight(first, units)} in the week of ${formatDateShort(firstPoint.start)}. A week is the mean of its daily entries.`
  }
  const delta = weightFromKg(last, units) - weightFromKg(first, units)
  return `${measured.length} weeks with weigh-ins. From ${formatWeight(first, units)} to ${formatWeight(last, units)} (${delta > 0 ? '+' : ''}${delta.toFixed(1)} ${weightUnit(units)}). A week is the mean of its daily entries.`
}

function plural(count: number, word: string): string {
  return `${count} ${word}${count === 1 ? '' : 's'}`
}

export function StatusPill({ status }: { status: string }) {
  if (status === 'completed') return <Pill tone="ok">Completed</Pill>
  if (status === 'in_progress') return <Pill tone="warn">In progress</Pill>
  if (status === 'skipped') return <Pill tone="danger">Skipped</Pill>
  return <Pill>Planned</Pill>
}
