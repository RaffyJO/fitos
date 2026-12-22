import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import type { GoalKind } from '../../lib/api'
import { formatDate } from '../../lib/format'
import { EmptyState, ErrorState } from '../../components/feedback'
import { Button, Field, SectionTitle, SelectField } from '../../components/ui'

const KINDS: { value: GoalKind; label: string }[] = [
  { value: 'strength', label: 'Strength' },
  { value: 'endurance', label: 'Endurance' },
  { value: 'bodyweight', label: 'Body weight' },
  { value: 'consistency', label: 'Consistency' },
  { value: 'recovery', label: 'Recovery' },
]

/**
 * Goals are the athlete's own statement of intent. The coach reads them to review
 * a plan; it cannot create, edit or invent one.
 */
export function GoalsCard() {
  const queryClient = useQueryClient()
  const goals = useQuery({ queryKey: ['goals'], queryFn: api.goals })

  const [kind, setKind] = useState<GoalKind>('strength')
  const [title, setTitle] = useState('')
  const [targetValue, setTargetValue] = useState('')
  const [targetUnit, setTargetUnit] = useState('')
  const [targetDate, setTargetDate] = useState('')
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const create = useMutation({
    mutationFn: () =>
      api.createGoal({
        kind,
        title: title.trim(),
        target_value: targetValue.trim() === '' ? undefined : Number.parseFloat(targetValue),
        target_unit: targetUnit.trim() === '' ? undefined : targetUnit.trim(),
        target_date: targetDate === '' ? undefined : targetDate,
      }),
    onSuccess: () => {
      setTitle('')
      setTargetValue('')
      setTargetUnit('')
      setTargetDate('')
      setFieldErrors({})
      queryClient.invalidateQueries({ queryKey: ['goals'] })
    },
    onError: (error: unknown) => {
      if (error instanceof ApiError) setFieldErrors(error.fieldErrors())
    },
  })

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteGoal(id),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['goals'] }),
  })

  return (
    <>
      <SectionTitle hint={String(goals.data?.count ?? 0)}>Goals</SectionTitle>
      <p className="mb-4 text-xs text-ink-3">
        These are the only goals the coach may reason about. If the list is empty it will say so instead of
        inventing one.
      </p>

      {goals.isLoading ? (
        <p className="text-xs text-ink-3">Loading…</p>
      ) : goals.error ? (
        <ErrorState error={goals.error} onRetry={() => goals.refetch()} />
      ) : goals.data?.goals.length ? (
        <ul className="mb-4 flex flex-col divide-y divide-line">
          {goals.data.goals.map((goal) => (
            <li key={goal.id} className="flex items-center justify-between gap-3 py-2 first:pt-0">
              <div className="min-w-0">
                <p className="truncate text-sm text-ink">{goal.title}</p>
                <p className="numeric text-[11px] text-ink-3">
                  {goal.kind}
                  {goal.target_value !== null ? ` · ${goal.target_value}${goal.target_unit ?? ''}` : ''}
                  {goal.target_date ? ` · by ${formatDate(goal.target_date)}` : ''}
                </p>
              </div>
              <Button
                variant="ghost"
                onClick={() => remove.mutate(goal.id)}
                disabled={remove.isPending}
              >
                Remove
              </Button>
            </li>
          ))}
        </ul>
      ) : (
        <div className="mb-4">
          <EmptyState title="No goals recorded" body="Add one so the coach can review your plan against it." />
        </div>
      )}

      <form
        className="flex flex-col gap-3"
        onSubmit={(event) => {
          event.preventDefault()
          create.mutate()
        }}
      >
        <div className="grid gap-3 sm:grid-cols-[140px_minmax(0,1fr)]">
          <SelectField
            label="Kind"
            value={kind}
            options={KINDS.map((item) => ({ value: item.value, label: item.label }))}
            onChange={(event) => setKind(event.target.value as GoalKind)}
          />
          <Field
            label="Goal"
            value={title}
            placeholder="e.g. Squat 120 kg for 3 reps"
            onChange={(event) => setTitle(event.target.value)}
            error={fieldErrors.title}
            required
          />
        </div>
        <div className="grid gap-3 sm:grid-cols-3">
          <Field
            label="Target value"
            type="number"
            step="0.1"
            value={targetValue}
            onChange={(event) => setTargetValue(event.target.value)}
            error={fieldErrors.target_value}
          />
          <Field
            label="Unit"
            value={targetUnit}
            placeholder="kg, km, nights"
            onChange={(event) => setTargetUnit(event.target.value)}
            error={fieldErrors.target_unit}
          />
          <Field
            label="Target date"
            type="date"
            value={targetDate}
            onChange={(event) => setTargetDate(event.target.value)}
            error={fieldErrors.target_date}
          />
        </div>
        <div className="flex items-center gap-2">
          <Button type="submit" disabled={create.isPending || title.trim() === ''}>
            {create.isPending ? 'Saving…' : 'Add goal'}
          </Button>
        </div>
      </form>

      {create.error ? (
        <div className="mt-3">
          <ErrorState error={create.error} />
        </div>
      ) : null}
      {remove.error ? (
        <div className="mt-3">
          <ErrorState error={remove.error} />
        </div>
      ) : null}
    </>
  )
}
