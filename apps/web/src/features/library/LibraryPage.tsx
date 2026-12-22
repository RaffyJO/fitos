import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../../lib/api'
import { EmptyState, ErrorState, LoadingBlock, Pill } from '../../components/feedback'
import { Card, SectionTitle } from '../../components/ui'
import { PageHeader } from '../../components/Shell'

export function LibraryPage() {
  const [term, setTerm] = useState('')
  const [debounced, setDebounced] = useState('')
  const [selected, setSelected] = useState<string | null>(null)

  useEffect(() => {
    const timer = setTimeout(() => setDebounced(term.trim()), 220)
    return () => clearTimeout(timer)
  }, [term])

  const list = useQuery({
    queryKey: ['exercises', debounced],
    queryFn: () => api.exercises(debounced, 60),
    staleTime: 60_000,
  })

  const detail = useQuery({
    queryKey: ['exercise', selected],
    queryFn: () => api.exercise(selected!),
    enabled: Boolean(selected),
  })

  const exercises = list.data?.exercises ?? []

  return (
    <>
      <PageHeader
        eyebrow="Catalogue"
        title="Exercise library"
        subtitle="Every exercise is described in FitOS's own words. No third-party media is bundled."
      />

      <div className="grid gap-4 lg:grid-cols-[1.2fr_1fr]">
        <Card>
          <div className="mb-3">
            <label className="flex flex-col gap-1.5">
              <span className="text-xs font-medium text-ink-2">Search</span>
              <input
                value={term}
                onChange={(event) => setTerm(event.target.value)}
                placeholder="Search by name, alias or slug"
                className="rounded-[var(--radius-data)] border border-line bg-canvas px-3 py-2 text-sm text-ink placeholder:text-ink-3 focus:border-endurance focus:outline-none"
              />
            </label>
          </div>

          {list.isLoading ? (
            <LoadingBlock rows={6} label="Loading the catalogue" />
          ) : list.error ? (
            <ErrorState error={list.error} onRetry={() => list.refetch()} />
          ) : exercises.length === 0 ? (
            <EmptyState title="Nothing matched" body="Try a shorter or more general term." />
          ) : (
            <ul className="max-h-[65vh] divide-y divide-line overflow-y-auto">
              {exercises.map((exercise) => (
                <li key={exercise.id}>
                  <button
                    type="button"
                    onClick={() => setSelected(exercise.id)}
                    aria-current={selected === exercise.id}
                    className={`flex w-full items-start justify-between gap-3 px-2 py-2.5 text-left hover:bg-raised ${
                      selected === exercise.id ? 'bg-raised' : ''
                    }`}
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
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card>
          <SectionTitle hint={detail.data?.category ?? ''}>Details</SectionTitle>
          {!selected ? (
            <EmptyState title="Pick an exercise" body="Select a movement to read how it is performed." />
          ) : detail.isLoading ? (
            <LoadingBlock rows={4} label="Loading the exercise" />
          ) : detail.error ? (
            <ErrorState error={detail.error} onRetry={() => detail.refetch()} />
          ) : detail.data ? (
            <div className="flex flex-col gap-3">
              <div>
                <h2 className="text-lg font-semibold text-ink">{detail.data.name}</h2>
                <p className="numeric text-[11px] text-ink-3">{detail.data.slug}</p>
              </div>

              <div className="flex flex-wrap gap-1.5">
                {detail.data.mechanic ? <Pill>{detail.data.mechanic}</Pill> : null}
                {detail.data.difficulty ? <Pill>{detail.data.difficulty}</Pill> : null}
                {detail.data.uses_bodyweight ? <Pill tone="info">Bodyweight</Pill> : null}
                {detail.data.is_timed ? <Pill tone="recovery">Timed</Pill> : null}
                {detail.data.is_unilateral ? <Pill>Per side</Pill> : null}
              </div>

              <dl className="grid grid-cols-2 gap-3 text-xs">
                <div>
                  <dt className="text-ink-3">Primary</dt>
                  <dd className="text-ink-2">{detail.data.primary_muscles.join(', ') || '—'}</dd>
                </div>
                <div>
                  <dt className="text-ink-3">Secondary</dt>
                  <dd className="text-ink-2">{detail.data.secondary_muscles.join(', ') || '—'}</dd>
                </div>
                <div>
                  <dt className="text-ink-3">Equipment</dt>
                  <dd className="text-ink-2">{detail.data.equipment.join(', ') || '—'}</dd>
                </div>
                <div>
                  <dt className="text-ink-3">Licence</dt>
                  <dd className="text-ink-2">{detail.data.license}</dd>
                </div>
              </dl>

              <div>
                <h3 className="mb-1 text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">
                  How to perform it
                </h3>
                <p className="text-sm leading-relaxed text-ink-2">{detail.data.instructions_md}</p>
              </div>
            </div>
          ) : null}
        </Card>
      </div>
    </>
  )
}
