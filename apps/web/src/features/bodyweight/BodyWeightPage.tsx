import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../lib/api'
import {
  formatDateShort,
  formatWeight,
  parseDecimal,
  todayISO,
  weightToKg,
} from '../../lib/format'
import { LineChart } from '../../components/charts'
import { EmptyState, ErrorState, LoadingBlock, Stat } from '../../components/feedback'
import { Button, Card, Field, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { useSession } from '../auth/session'

export function BodyWeightPage() {
  const { settings } = useSession()
  const units = settings?.unit_system ?? 'metric'
  const queryClient = useQueryClient()

  const [date, setDate] = useState(todayISO())
  const [weight, setWeight] = useState('')
  const [note, setNote] = useState('')
  const [error, setError] = useState<string | null>(null)

  const entries = useQuery({ queryKey: ['bodyweight'], queryFn: () => api.bodyweight() })

  const save = useMutation({
    mutationFn: () => {
      const value = parseDecimal(weight)
      if (value === null || value <= 0) throw new Error('Enter a weight in kilograms or pounds.')
      return api.saveBodyWeight({
        measured_on: date,
        weight_kg: Math.round(weightToKg(value, units) * 100) / 100,
        note: note.trim() === '' ? undefined : note.trim(),
      })
    },
    onSuccess: () => {
      setWeight('')
      setNote('')
      setError(null)
      queryClient.invalidateQueries({ queryKey: ['bodyweight'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
    },
    onError: (mutationError) => {
      setError(mutationError instanceof Error ? mutationError.message : 'Could not save that weigh-in.')
    },
  })

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteBodyWeight(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['bodyweight'] })
      queryClient.invalidateQueries({ queryKey: ['overview'] })
    },
  })

  const ordered = useMemo(
    () => [...(entries.data?.entries ?? [])].sort((a, b) => a.measured_on.localeCompare(b.measured_on)),
    [entries.data],
  )

  const latest = ordered[ordered.length - 1]
  const first = ordered[0]
  const change = latest && first ? latest.weight_kg - first.weight_kg : null

  return (
    <>
      <PageHeader
        eyebrow="Body"
        title="Body weight"
        subtitle="One entry per day. Recording again replaces that day's value."
      />

      <div className="flex flex-col gap-5">
        <Card>
          <SectionTitle>Log a weigh-in</SectionTitle>
          <form
            className="grid gap-3 sm:grid-cols-[1fr_1fr_2fr_auto] sm:items-end"
            onSubmit={(event) => {
              event.preventDefault()
              save.mutate()
            }}
          >
            <Field label="Date" type="date" value={date} onChange={(event) => setDate(event.target.value)} />
            <Field
              label={`Weight (${units === 'imperial' ? 'lb' : 'kg'})`}
              inputMode="decimal"
              value={weight}
              placeholder="0.0"
              onChange={(event) => setWeight(event.target.value)}
            />
            <Field
              label="Note"
              value={note}
              maxLength={500}
              placeholder="Morning, fasted…"
              onChange={(event) => setNote(event.target.value)}
            />
            <Button type="submit" disabled={save.isPending || weight === ''}>
              {save.isPending ? 'Saving…' : 'Save'}
            </Button>
          </form>
          {error ? (
            <p role="alert" className="mt-3 text-sm text-danger">
              {error}
            </p>
          ) : null}
          {save.error && !error ? <ErrorState error={save.error} /> : null}
        </Card>

        {entries.isLoading ? (
          <LoadingBlock rows={3} label="Loading weigh-ins" />
        ) : entries.error ? (
          <ErrorState error={entries.error} onRetry={() => entries.refetch()} />
        ) : ordered.length === 0 ? (
          <EmptyState
            title="No weigh-ins yet"
            body="Log your first weight above and the trend appears here."
          />
        ) : (
          <>
            <Card>
              <div className="grid grid-cols-3 gap-4">
                <Stat
                  label="Latest"
                  value={latest ? formatWeight(latest.weight_kg, units) : '—'}
                  hint={latest ? formatDateShort(latest.measured_on) : ''}
                  tone="recovery"
                />
                <Stat label="Entries" value={String(ordered.length)} hint="days recorded" />
                <Stat
                  label="Change"
                  value={
                    change === null
                      ? '—'
                      : `${change > 0 ? '+' : ''}${formatWeight(Math.abs(change), units).replace(/^/, change > 0 ? '' : '−')}`
                  }
                  hint={first ? `since ${formatDateShort(first.measured_on)}` : ''}
                />
              </div>
            </Card>

            <Card>
              <SectionTitle hint={`${ordered.length} entries`}>Trend</SectionTitle>
              <LineChart
                label="Body weight over time"
                valueLabel="Weight"
                color="var(--color-recovery)"
                points={ordered.map((entry) => ({ x: formatDateShort(entry.measured_on), y: entry.weight_kg }))}
                summary={
                  latest && first
                    ? `From ${formatWeight(first.weight_kg, units)} on ${formatDateShort(first.measured_on)} to ${formatWeight(latest.weight_kg, units)} on ${formatDateShort(latest.measured_on)}.`
                    : ''
                }
                formatValue={(value) => formatWeight(value, units)}
              />
            </Card>

            <Card>
              <SectionTitle>Entries</SectionTitle>
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-left text-sm">
                  <thead>
                    <tr className="border-b border-line text-[11px] uppercase tracking-[0.08em] text-ink-3">
                      <th scope="col" className="py-2 pr-3 font-medium">Date</th>
                      <th scope="col" className="py-2 pr-3 font-medium">Weight</th>
                      <th scope="col" className="py-2 pr-3 font-medium">Note</th>
                      <th scope="col" className="py-2 font-medium"><span className="sr-only">Actions</span></th>
                    </tr>
                  </thead>
                  <tbody>
                    {[...ordered].reverse().map((entry) => (
                      <tr key={entry.id} className="border-b border-line/60 last:border-0">
                        <td className="py-2 pr-3">{formatDateShort(entry.measured_on)}</td>
                        <td className="numeric py-2 pr-3">{formatWeight(entry.weight_kg, units)}</td>
                        <td className="py-2 pr-3 text-ink-3">{entry.note ?? '—'}</td>
                        <td className="py-2 text-right">
                          <button
                            type="button"
                            onClick={() => remove.mutate(entry.id)}
                            aria-label={`Delete weigh-in from ${entry.measured_on}`}
                            className="text-xs text-ink-3 hover:text-danger"
                          >
                            Delete
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {remove.error ? <div className="mt-3"><ErrorState error={remove.error} /></div> : null}
            </Card>
          </>
        )}
      </div>
    </>
  )
}
