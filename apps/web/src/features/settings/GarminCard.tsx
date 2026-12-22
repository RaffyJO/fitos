import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import type { GarminSyncRun } from '../../lib/api'
import { formatDateShort, relativeDay } from '../../lib/format'
import { EmptyState, ErrorState, LoadingBlock, Pill } from '../../components/feedback'
import { Button, Field, SectionTitle } from '../../components/ui'

/** Garmin status pill derived from the connection state. */
function connectionTone(status: string): 'ok' | 'warn' | 'danger' | 'neutral' {
  if (status === 'connected') return 'ok'
  if (status === 'needs_rekey') return 'warn'
  if (status === 'error') return 'danger'
  return 'neutral'
}

function runTone(status: GarminSyncRun['status']): 'ok' | 'warn' | 'danger' | 'neutral' {
  if (status === 'succeeded') return 'ok'
  if (status === 'partial' || status === 'running') return 'warn'
  if (status === 'failed') return 'danger'
  return 'neutral'
}

function statNumber(run: GarminSyncRun, key: string): number {
  const value = run.stats?.[key]
  return typeof value === 'number' ? value : 0
}

export function GarminCard() {
  const queryClient = useQueryClient()
  const [apiKey, setApiKey] = useState('')
  const [fieldError, setFieldError] = useState<string | null>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)

  const overview = useQuery({
    queryKey: ['garmin'],
    queryFn: api.garmin,
    // The worker runs asynchronously; poll while a run is live.
    refetchInterval: (query) =>
      query.state.data?.runs.some((run) => run.status === 'running') ? 3000 : false,
  })

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['garmin'] })

  const connect = useMutation({
    mutationFn: () => api.garminConnect(apiKey.trim()),
    onSuccess: () => {
      setApiKey('')
      setFieldError(null)
      setProblem(null)
      setNotice('Connected. Run a sync to pull your data.')
      invalidate()
    },
    onError: (error: unknown) => {
      if (error instanceof ApiError) {
        setProblem(error.message)
        setFieldError(error.fieldErrors().api_key ?? null)
        return
      }
      setProblem('Could not reach the server.')
    },
  })

  const disconnect = useMutation({
    mutationFn: () => api.garminDisconnect(),
    onSuccess: () => {
      setConfirming(false)
      setNotice('Disconnected. The stored key was deleted.')
      invalidate()
    },
    onError: (error: unknown) => setProblem(error instanceof Error ? error.message : 'Failed'),
  })

  const sync = useMutation({
    mutationFn: () => api.garminSync(),
    onSuccess: () => {
      setNotice('Sync queued. The worker will pick it up shortly.')
      invalidate()
    },
    onError: (error: unknown) => setProblem(error instanceof Error ? error.message : 'Failed'),
  })

  const backfill = useMutation({
    mutationFn: () => api.garminBackfill(90),
    onSuccess: () => {
      setNotice('Backfill queued for the last 90 days.')
      invalidate()
    },
    onError: (error: unknown) => setProblem(error instanceof Error ? error.message : 'Failed'),
  })

  const data = overview.data
  const connection = data?.connection ?? null

  return (
    <div className="flex flex-col gap-3">
      <SectionTitle hint={data?.enabled ? 'personal api' : 'disabled'}>Garmin Connect</SectionTitle>

      {overview.isLoading ? (
        <LoadingBlock rows={2} label="Loading Garmin status" />
      ) : overview.error ? (
        <ErrorState error={overview.error} onRetry={() => overview.refetch()} />
      ) : !data?.enabled ? (
        <p className="text-sm text-ink-3">
          The integration is switched off on this instance. An operator can set{' '}
          <code className="numeric text-xs text-ink-2">GARMIN_ENABLED=true</code> and provide{' '}
          <code className="numeric text-xs text-ink-2">ENCRYPTION_KEY</code> to turn it on.
        </p>
      ) : (
        <>
          {!data.allowed ? (
            <p className="text-sm text-ink-3">
              Only the instance owner may connect a Garmin account here. Garmin's Personal API is
              intended for an individual's own data, so multi-account use requires an explicit
              opt-in.
            </p>
          ) : null}

          {data.allowed && !connection ? (
            <form
              className="flex flex-col gap-3"
              onSubmit={(event) => {
                event.preventDefault()
                setProblem(null)
                connect.mutate()
              }}
            >
              <p className="text-xs leading-relaxed text-ink-3">
                Create a key at Garmin Connect → Settings → Personal API Key. It is shown once.
                FitOS verifies it with a real token exchange, then stores it encrypted; it is never
                returned to this page.
              </p>
              <Field
                label="Personal API key"
                type="password"
                autoComplete="off"
                spellCheck={false}
                value={apiKey}
                error={fieldError ?? undefined}
                onChange={(event) => setApiKey(event.target.value)}
              />
              <div>
                <Button type="submit" disabled={connect.isPending || apiKey.trim() === ''}>
                  {connect.isPending ? 'Verifying…' : 'Connect Garmin'}
                </Button>
              </div>
            </form>
          ) : null}

          {connection ? (
            <div className="flex flex-col gap-3">
              <div className="flex flex-wrap items-center gap-2">
                <Pill tone={connectionTone(connection.status)}>{connection.status}</Pill>
                <span className="numeric text-xs text-ink-3">key …{connection.key_last4}</span>
                {connection.last_synced_at ? (
                  <span className="numeric text-xs text-ink-3">
                    last sync {relativeDay(connection.last_synced_at.slice(0, 10))}
                  </span>
                ) : (
                  <span className="text-xs text-ink-3">never synced</span>
                )}
              </div>

              {connection.last_error ? (
                <p className="rounded-[var(--radius-data)] border border-warn/40 bg-warn/10 px-3 py-2 text-xs text-warn">
                  {connection.last_error}
                </p>
              ) : null}

              {connection.status === 'needs_rekey' ? (
                <form
                  className="flex flex-col gap-2"
                  onSubmit={(event) => {
                    event.preventDefault()
                    setProblem(null)
                    connect.mutate()
                  }}
                >
                  <p className="text-xs text-ink-3">
                    Garmin rejected the stored key. Paste a new one to resume; nothing already
                    synced is affected.
                  </p>
                  <Field
                    label="New API key"
                    type="password"
                    autoComplete="off"
                    value={apiKey}
                    error={fieldError ?? undefined}
                    onChange={(event) => setApiKey(event.target.value)}
                  />
                  <div>
                    <Button type="submit" disabled={connect.isPending || apiKey.trim() === ''}>
                      {connect.isPending ? 'Verifying…' : 'Replace key'}
                    </Button>
                  </div>
                </form>
              ) : (
                <div className="flex flex-wrap items-center gap-2">
                  <Button onClick={() => sync.mutate()} disabled={sync.isPending}>
                    {sync.isPending ? 'Queueing…' : 'Sync now'}
                  </Button>
                  <Button
                    variant="secondary"
                    onClick={() => backfill.mutate()}
                    disabled={backfill.isPending}
                  >
                    {backfill.isPending ? 'Queueing…' : 'Backfill 90 days'}
                  </Button>
                  {confirming ? (
                    <>
                      <Button
                        variant="danger"
                        onClick={() => disconnect.mutate()}
                        disabled={disconnect.isPending}
                      >
                        {disconnect.isPending ? 'Removing…' : 'Confirm disconnect'}
                      </Button>
                      <Button variant="ghost" onClick={() => setConfirming(false)}>
                        Cancel
                      </Button>
                    </>
                  ) : (
                    <Button variant="ghost" onClick={() => setConfirming(true)}>
                      Disconnect
                    </Button>
                  )}
                </div>
              )}

              <dl className="grid grid-cols-2 gap-2 text-xs text-ink-3 sm:grid-cols-3">
                <div>
                  <dt>Activities synced</dt>
                  <dd className="numeric text-ink-2">
                    {connection.activities_synced_at
                      ? formatDateShort(connection.activities_synced_at.slice(0, 10))
                      : '—'}
                  </dd>
                </div>
                <div>
                  <dt>Health through</dt>
                  <dd className="numeric text-ink-2">{connection.health_synced_through ?? '—'}</dd>
                </div>
                <div>
                  <dt>Token expires</dt>
                  <dd className="numeric text-ink-2">
                    {connection.token_expires_at
                      ? `${formatDateShort(connection.token_expires_at.slice(0, 10))}`
                      : '—'}
                  </dd>
                </div>
              </dl>
            </div>
          ) : null}

          {connection && data.runs.length > 0 ? (
            <div>
              <h3 className="mb-2 text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">
                Sync history
              </h3>
              <div className="overflow-x-auto rounded-[var(--radius-data)] border border-line">
                <table className="w-full border-collapse text-left text-xs">
                  <thead className="bg-raised text-ink-3">
                    <tr>
                      <th scope="col" className="px-2 py-1.5 font-medium">Started</th>
                      <th scope="col" className="px-2 py-1.5 font-medium">Kind</th>
                      <th scope="col" className="px-2 py-1.5 font-medium">Status</th>
                      <th scope="col" className="px-2 py-1.5 font-medium">Activities</th>
                      <th scope="col" className="px-2 py-1.5 font-medium">Days</th>
                      <th scope="col" className="px-2 py-1.5 font-medium">Failed</th>
                      <th scope="col" className="px-2 py-1.5 font-medium">Skipped</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.runs.map((run) => (
                      <tr key={run.id} className="border-t border-line">
                        <td className="numeric px-2 py-1.5">{relativeDay(run.started_at.slice(0, 10))}</td>
                        <td className="px-2 py-1.5 text-ink-2">{run.kind}</td>
                        <td className="px-2 py-1.5">
                          <Pill tone={runTone(run.status)}>{run.status}</Pill>
                        </td>
                        <td className="numeric px-2 py-1.5">{statNumber(run, 'activities')}</td>
                        <td className="numeric px-2 py-1.5">{statNumber(run, 'daily')}</td>
                        <td className="numeric px-2 py-1.5">{statNumber(run, 'days_failed')}</td>
                        <td className="numeric px-2 py-1.5">{statNumber(run, 'skipped')}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {data.runs.some((run) => run.status === 'partial') ? (
                <p className="mt-2 text-[11px] text-ink-3">
                  A partial run means some resources failed and were recorded; the data that did
                  arrive was stored. The next sync retries the rest.
                </p>
              ) : null}
            </div>
          ) : connection ? (
            <EmptyState title="No syncs yet" body="Run a sync to pull activities and health data." />
          ) : null}
        </>
      )}

      {notice ? (
        <p role="status" className="text-xs text-pr">
          {notice}
        </p>
      ) : null}
      {problem ? (
        <p role="alert" className="text-xs text-danger">
          {problem}
        </p>
      ) : null}
    </div>
  )
}
