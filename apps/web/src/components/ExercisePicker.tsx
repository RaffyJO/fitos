import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../lib/api'
import type { Exercise } from '../lib/api'
import { EmptyState, ErrorState, LoadingBlock, Modal } from './feedback'
import { Pill } from './feedback'

/**
 * Search-and-pick over the catalogue. Debounced so typing does not fire a
 * request per keystroke, and the last response wins.
 */
export function ExercisePicker({
  open,
  onClose,
  onPick,
}: {
  open: boolean
  onClose: () => void
  onPick: (exercise: Exercise) => void
}) {
  const [term, setTerm] = useState('')
  const [debounced, setDebounced] = useState('')

  useEffect(() => {
    const timer = setTimeout(() => setDebounced(term.trim()), 220)
    return () => clearTimeout(timer)
  }, [term])

  const search = useQuery({
    queryKey: ['exercises', debounced],
    queryFn: () => api.exercises(debounced, 40),
    enabled: open,
    staleTime: 60_000,
  })

  const results = useMemo(() => search.data?.exercises ?? [], [search.data])

  return (
    <Modal open={open} title="Add an exercise" onClose={onClose} wide>
      <div className="flex flex-col gap-3">
        <label className="flex flex-col gap-1.5">
          <span className="text-xs font-medium text-ink-2">Search</span>
          <input
            autoFocus
            value={term}
            onChange={(event) => setTerm(event.target.value)}
            placeholder="Squat, RDL, overhead press…"
            className="rounded-[var(--radius-data)] border border-line bg-canvas px-3 py-2 text-sm text-ink placeholder:text-ink-3 focus:border-endurance focus:outline-none"
          />
        </label>

        {search.isLoading ? (
          <LoadingBlock rows={4} label="Searching the catalogue" />
        ) : search.error ? (
          <ErrorState error={search.error} onRetry={() => search.refetch()} />
        ) : results.length === 0 ? (
          <EmptyState
            title="No match"
            body="Try a shorter term, or a different name for the movement."
          />
        ) : (
          <ul className="max-h-[52vh] divide-y divide-line overflow-y-auto rounded-[var(--radius-data)] border border-line">
            {results.map((exercise) => (
              <li key={exercise.id}>
                <button
                  type="button"
                  onClick={() => {
                    onPick(exercise)
                    onClose()
                  }}
                  className="flex w-full items-start justify-between gap-3 px-3 py-2.5 text-left hover:bg-raised"
                >
                  <span className="min-w-0">
                    <span className="block truncate text-sm text-ink">{exercise.name}</span>
                    <span className="block truncate text-[11px] text-ink-3">
                      {exercise.primary_muscles.join(', ') || exercise.category}
                      {exercise.equipment.length ? ` · ${exercise.equipment.join(', ')}` : ''}
                    </span>
                  </span>
                  <span className="flex shrink-0 gap-1">
                    {exercise.is_custom ? <Pill tone="info">Custom</Pill> : null}
                    {exercise.uses_bodyweight ? <Pill>Bodyweight</Pill> : null}
                    {exercise.is_timed ? <Pill>Timed</Pill> : null}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Modal>
  )
}
