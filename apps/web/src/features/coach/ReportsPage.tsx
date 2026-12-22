import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../../lib/api'
import type { AIReport } from '../../lib/api'
import { formatDate, formatHours, formatPace } from '../../lib/format'
import { EmptyState, ErrorState, LoadingBlock, Pill } from '../../components/feedback'
import { Button, Card, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'

/**
 * Weekly and monthly reports. The numbers are computed in Go before the model is
 * called; the narrative may only mention numbers that were in that payload, and a
 * report that breaks the rule is stored with template text instead.
 */
export function ReportsPage() {
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<string | null>(null)

  const reports = useQuery({ queryKey: ['ai', 'reports'], queryFn: api.aiReports })
  const overview = useQuery({ queryKey: ['ai'], queryFn: api.ai })

  const generate = useMutation({
    mutationFn: (period: 'week' | 'month') => api.aiGenerateReport(period),
    onSuccess: (report) => {
      setSelected(report.id)
      queryClient.invalidateQueries({ queryKey: ['ai', 'reports'] })
    },
  })

  const list = reports.data?.reports ?? []
  const activeID = selected ?? list[0]?.id ?? null
  const detail = useQuery({
    queryKey: ['ai', 'report', activeID],
    queryFn: () => api.aiReport(activeID ?? ''),
    enabled: Boolean(activeID),
  })

  const enabled = overview.data?.enabled === true
  const configured = overview.data?.configured === true

  return (
    <>
      <PageHeader
        eyebrow="Reports"
        title="Training reports"
        subtitle="Deterministic metrics plus a written summary. Regenerating a period replaces the earlier report."
        actions={
          <div className="flex gap-2">
            <Button onClick={() => generate.mutate('week')} disabled={!configured || generate.isPending}>
              {generate.isPending && generate.variables === 'week' ? 'Writing…' : 'Weekly'}
            </Button>
            <Button
              variant="secondary"
              onClick={() => generate.mutate('month')}
              disabled={!configured || generate.isPending}
            >
              {generate.isPending && generate.variables === 'month' ? 'Writing…' : 'Monthly'}
            </Button>
          </div>
        }
      />

      {!enabled ? (
        <Card>
          <EmptyState
            title="The AI layer is switched off"
            body="An operator has to set AI_ENABLED=true and restart the API. The rest of FitOS works without it."
          />
        </Card>
      ) : !configured ? (
        <Card>
          <EmptyState
            title="No AI provider connected"
            body="Reports need a provider for the narrative. The metrics are ours; the words are the model's."
            action={
              <Link to="/settings">
                <Button>Open settings</Button>
              </Link>
            }
          />
        </Card>
      ) : (
        <>
          {generate.error ? (
            <div className="mb-5">
              <ErrorState error={generate.error} />
            </div>
          ) : null}

          <div className="grid gap-5 lg:grid-cols-[280px_minmax(0,1fr)]">
            <Card className="h-fit">
              <SectionTitle hint={String(reports.data?.count ?? 0)}>History</SectionTitle>
              {reports.isLoading ? (
                <LoadingBlock rows={3} label="Loading reports" />
              ) : reports.error ? (
                <ErrorState error={reports.error} onRetry={() => reports.refetch()} />
              ) : list.length === 0 ? (
                <EmptyState title="No reports yet" body="Generate the previous week or month above." />
              ) : (
                <ul className="flex flex-col gap-1">
                  {list.map((report) => (
                    <li key={report.id}>
                      <button
                        type="button"
                        onClick={() => setSelected(report.id)}
                        aria-current={report.id === activeID ? 'true' : undefined}
                        className={`w-full rounded-[var(--radius-control)] px-2.5 py-2 text-left text-sm ${
                          report.id === activeID ? 'bg-raised text-ink' : 'text-ink-2 hover:bg-raised/60'
                        }`}
                      >
                        <span className="capitalize">{report.period_kind}</span>
                        <span className="numeric mt-0.5 block text-[11px] text-ink-3">
                          {formatDate(report.period_start)} – {formatDate(report.period_end)}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </Card>

            {detail.isLoading ? (
              <LoadingBlock rows={6} label="Loading report" />
            ) : detail.error ? (
              <ErrorState error={detail.error} onRetry={() => detail.refetch()} />
            ) : detail.data ? (
              <ReportView report={detail.data} />
            ) : (
              <Card>
                <EmptyState title="Nothing selected" body="Choose a report from the list." />
              </Card>
            )}
          </div>
        </>
      )}
    </>
  )
}

function ReportView({ report }: { report: AIReport }) {
  const metrics = report.metrics

  return (
    <Card>
      <SectionTitle
        hint={`${formatDate(report.period_start)} – ${formatDate(report.period_end)}`}
        badge={
          report.narrative_source === 'template' ? (
            <Pill tone="warn">template wording</Pill>
          ) : (
            <Pill tone="ok">model wording</Pill>
          )
        }
      >
        <span className="capitalize">{report.period_kind} report</span>
      </SectionTitle>

      <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <Metric label="Running" value={`${metrics.display.running_distance_km} km`} />
        <Metric label="Volume" value={`${metrics.display.strength_volume_kg} kg`} />
        <Metric
          label="Sleep"
          value={metrics.display.sleep_hours_avg ? formatHours(metrics.display.sleep_hours_avg) : '—'}
        />
        <Metric
          label="Pace"
          value={
            metrics.display.running_pace_s_per_km
              ? formatPace(metrics.display.running_pace_s_per_km, 'metric')
              : '—'
          }
        />
      </div>

      <div className="mt-5 whitespace-pre-line border-t border-line pt-4 text-sm leading-relaxed text-ink">
        {report.narrative ?? 'No narrative was produced.'}
      </div>

      {metrics.missing_data?.length ? (
        <p className="mt-4 rounded-[var(--radius-data)] border border-line px-3 py-2 text-xs text-ink-3">
          Missing for this period: {metrics.missing_data.join(', ')}. Missing data is not counted as zero.
        </p>
      ) : null}

      <p className="mt-4 text-[11px] text-ink-3">
        Numbers computed by FitOS in {metrics.timezone}. Model: {report.model ?? 'unknown'} via{' '}
        {report.provider ?? 'unknown'}. The narrative may only cite figures from those metrics — it is a
        description, not medical advice, and it does not establish cause.
      </p>
    </Card>
  )
}

function Metric({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">{label}</span>
      <span className="numeric text-xl font-semibold text-ink">{value}</span>
    </div>
  )
}
