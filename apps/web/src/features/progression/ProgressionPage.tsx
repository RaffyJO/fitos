import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { api } from '../../lib/api'
import { formatDateShort, formatVolume, formatWeight, relativeDay } from '../../lib/format'
import { LineChart, BarChart } from '../../components/charts'
import { EmptyState, ErrorState, LoadingBlock, Pill } from '../../components/feedback'
import { Card, SectionTitle, SelectField } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'

export function ProgressionPage() {
  const { settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const [params, setParams] = useSearchParams()
  const [exerciseID, setExerciseID] = useState(params.get('exercise') ?? '')

  // Keep the URL shareable: selecting an exercise updates ?exercise=.
  useEffect(() => {
    const next = new URLSearchParams(params)
    if (exerciseID) next.set('exercise', exerciseID)
    else next.delete('exercise')
    setParams(next, { replace: true })
  }, [exerciseID]) // eslint-disable-line react-hooks/exhaustive-deps

  const records = useQuery({ queryKey: ['records'], queryFn: api.records })
  const progression = useQuery({
    queryKey: ['progression', exerciseID],
    queryFn: () => api.progression(exerciseID),
    enabled: Boolean(exerciseID),
  })

  const options = (records.data?.records ?? []).map((record) => ({
    value: record.exercise_id,
    label: record.exercise_name,
  }))

  const selected = records.data?.records.find((record) => record.exercise_id === exerciseID)
  const points = progression.data?.points ?? []
  const best = points.reduce<number | null>(
    (max, point) => (point.best_e1rm_kg !== null && (max === null || point.best_e1rm_kg > max) ? point.best_e1rm_kg : max),
    null,
  )
  const totalVolume = points.reduce((sum, point) => sum + point.volume_kg, 0)

  return (
    <>
      <PageHeader
        eyebrow="Progress"
        title="Progression & records"
        subtitle="Estimated 1RM uses Epley: weight × (1 + reps ÷ 30), capped at 12 reps."
      />

      <div className="flex flex-col gap-5">
        <Card>
          <SectionTitle hint={`${options.length} tracked`}>Exercise</SectionTitle>
          {records.isLoading ? (
            <LoadingBlock rows={2} label="Loading records" />
          ) : records.error ? (
            <ErrorState error={records.error} onRetry={() => records.refetch()} />
          ) : options.length === 0 ? (
            <EmptyState
              title="No records yet"
              body="Log a working set with weight and reps and this page fills in."
            />
          ) : (
            <div className="max-w-sm">
              <SelectField
                label="Exercise"
                value={exerciseID}
                options={[{ value: '', label: 'Choose an exercise…' }, ...options]}
                onChange={(event) => setExerciseID(event.target.value)}
              />
            </div>
          )}
        </Card>

        {exerciseID ? (
          <>
            <Card>
              <SectionTitle hint={selected ? formatWeight(selected.e1rm_kg, units) : ''}>
                Estimated 1RM
              </SectionTitle>
              {progression.isLoading ? (
                <LoadingBlock rows={3} label="Loading progression" />
              ) : progression.error ? (
                <ErrorState error={progression.error} onRetry={() => progression.refetch()} />
              ) : (
                <LineChart
                  label={`Estimated one-rep max over time for ${selected?.exercise_name ?? 'this exercise'}`}
                  valueLabel="Estimated 1RM"
                  points={points.map((point) => ({ x: formatDateShort(point.date), y: point.best_e1rm_kg }))}
                  summary={
                    points.length === 0
                      ? 'No completed sessions for this exercise yet.'
                      : `Across ${points.length} sessions the best estimate is ${best ? formatWeight(best, units) : '—'}, and total volume is ${formatVolume(totalVolume, units)}.`
                  }
                  formatValue={(value) => formatWeight(value, units)}
                />
              )}
            </Card>

            <Card>
              <SectionTitle hint="per session">Volume</SectionTitle>
              {progressBar(points, units, progression.isLoading)}
            </Card>

            <Card>
              <SectionTitle>Session log</SectionTitle>
              {points.length === 0 ? (
                <EmptyState title="Nothing logged" body="This exercise has no completed sets yet." />
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full border-collapse text-left text-sm">
                    <thead>
                      <tr className="border-b border-line text-[11px] uppercase tracking-[0.08em] text-ink-3">
                        <th scope="col" className="py-2 pr-3 font-medium">Date</th>
                        <th scope="col" className="py-2 pr-3 font-medium">Top set</th>
                        <th scope="col" className="py-2 pr-3 font-medium">Sets</th>
                        <th scope="col" className="py-2 pr-3 font-medium">Volume</th>
                        <th scope="col" className="py-2 font-medium">Est. 1RM</th>
                      </tr>
                    </thead>
                    <tbody>
                      {[...points].reverse().map((point) => (
                        <tr key={point.date} className="border-b border-line/60 last:border-0">
                          <td className="py-2 pr-3">{formatDateShort(point.date)}</td>
                          <td className="numeric py-2 pr-3">
                            {point.top_weight_kg !== null
                              ? `${formatWeight(point.top_weight_kg, units)} × ${point.top_reps ?? 0}`
                              : '—'}
                          </td>
                          <td className="numeric py-2 pr-3">{point.sets}</td>
                          <td className="numeric py-2 pr-3">{formatVolume(point.volume_kg, units)}</td>
                          <td className="numeric py-2">
                            {point.best_e1rm_kg !== null ? formatWeight(point.best_e1rm_kg, units) : '—'}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Card>
          </>
        ) : null}

        <Card>
          <SectionTitle hint={`${records.data?.records.length ?? 0} exercises`}>Current records</SectionTitle>
          {records.data?.records.length ? (
            <ul className="flex flex-col divide-y divide-line">
              {records.data.records.map((record) => {
                const gain =
                  record.previous_e1rm_kg !== null ? record.e1rm_kg - record.previous_e1rm_kg : null
                return (
                  <li key={record.exercise_id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0">
                    <button
                      type="button"
                      onClick={() => setExerciseID(record.exercise_id)}
                      className="min-w-0 text-left text-sm text-ink hover:underline"
                    >
                      {record.exercise_name}
                      <span className="numeric block text-[11px] text-ink-3">
                        {relativeDay(record.achieved_on)}
                        {record.previous_on ? ` · previous best ${relativeDay(record.previous_on)}` : ''}
                      </span>
                    </button>
                    <div className="flex items-center gap-2">
                      {gain !== null && gain > 0 ? (
                        <Pill tone="ok">+{formatWeight(gain, units)}</Pill>
                      ) : null}
                      <span className="numeric text-sm text-pr">{formatWeight(record.e1rm_kg, units)}</span>
                    </div>
                  </li>
                )
              })}
            </ul>
          ) : (
            <EmptyState title="No records" body="Records appear after your first weighted working set." />
          )}
        </Card>
      </div>
    </>
  )
}

function progressBar(
  points: { date: string; volume_kg: number }[],
  units: 'metric' | 'imperial',
  loading: boolean,
) {
  if (loading) return <LoadingBlock rows={3} label="Loading volume" />
  if (points.length === 0) {
    return <EmptyState title="No volume yet" body="Working sets contribute volume; warm-ups do not." />
  }
  const total = points.reduce((sum, point) => sum + point.volume_kg, 0)
  return (
    <BarChart
      label="Volume per session"
      valueLabel="Volume"
      points={points.map((point) => ({ x: formatDateShort(point.date), y: Math.round(point.volume_kg) }))}
      summary={`Total volume across ${points.length} sessions is ${formatVolume(total, units)}.`}
      formatValue={(value) => formatVolume(value, units)}
    />
  )
}
