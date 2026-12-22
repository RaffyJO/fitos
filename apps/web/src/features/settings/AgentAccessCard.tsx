import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import type { APIToken } from '../../lib/api'
import { EmptyState, ErrorState, Pill } from '../../components/feedback'
import { Button, Field, SectionTitle, SelectField } from '../../components/ui'

const ORIGIN = typeof window === 'undefined' ? '' : window.location.origin

/**
 * Personal access tokens for an external agent. The clear token is shown exactly
 * once, in this component, right after creation.
 */
export function AgentAccessCard() {
  const queryClient = useQueryClient()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: api.tokens })

  const [name, setName] = useState('')
  const [scope, setScope] = useState<'read' | 'write'>('read')
  const [expiry, setExpiry] = useState('')
  const [created, setCreated] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [reveal, setReveal] = useState(true)

  const create = useMutation({
    mutationFn: () =>
      api.createToken({
        name: name.trim(),
        scopes: [scope],
        expires_in_days: expiry === '' ? undefined : Number.parseInt(expiry, 10),
      }),
    onSuccess: (token: APIToken & { token: string }) => {
      setCreated(token.token)
      setReveal(true)
      setName('')
      setFieldErrors({})
      queryClient.invalidateQueries({ queryKey: ['tokens'] })
    },
    onError: (error: unknown) => {
      if (error instanceof ApiError) setFieldErrors(error.fieldErrors())
    },
  })

  const revoke = useMutation({
    mutationFn: (id: string) => api.revokeToken(id),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['tokens'] }),
  })

  return (
    <>
      <SectionTitle hint={String(tokens.data?.count ?? 0)}>Agent access</SectionTitle>
      <p className="mb-4 text-xs text-ink-3">
        Tokens let a server-side agent (Hermes, a script, a phone shortcut) read your own data over
        the same API the app uses — no database credential, no browser session. A read token can only
        fetch; a write token can also log things. The endpoint list and examples are in
        <code className="mx-1 font-mono">docs/agent-api.md</code> in the repository.
      </p>

      {tokens.isLoading ? (
        <p className="text-xs text-ink-3">Loading…</p>
      ) : tokens.error ? (
        <ErrorState error={tokens.error} onRetry={() => tokens.refetch()} />
      ) : tokens.data?.tokens.length ? (
        <ul className="mb-4 flex flex-col divide-y divide-line">
          {tokens.data.tokens.map((token) => {
            const active = token.revoked_at === null && (token.expires_at === null || new Date(token.expires_at) > new Date())
            return (
              <li key={token.id} className="flex flex-wrap items-center justify-between gap-2 py-2 first:pt-0">
                <div className="min-w-0">
                  <p className="truncate text-sm text-ink">{token.name}</p>
                  <p className="numeric text-[11px] text-ink-3">
                    ••••{token.token_last4} · {token.scopes.join('+')}
                    {token.last_used_at ? ` · last used ${token.last_used_at.slice(0, 10)}` : ' · never used'}
                    {token.expires_at ? ` · expires ${token.expires_at.slice(0, 10)}` : ''}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <Pill tone={token.revoked_at ? 'danger' : active ? 'ok' : 'neutral'}>
                    {token.revoked_at ? 'revoked' : active ? 'active' : 'expired'}
                  </Pill>
                  {token.revoked_at === null ? (
                    <Button variant="ghost" onClick={() => revoke.mutate(token.id)} disabled={revoke.isPending}>
                      Revoke
                    </Button>
                  ) : null}
                </div>
              </li>
            )
          })}
        </ul>
      ) : (
        <div className="mb-4">
          <EmptyState title="No tokens" body="Create one per agent, so revoking it does not disturb the others." />
        </div>
      )}

      {created ? (
        <div className="mb-4 rounded-[var(--radius-data)] border border-pr/40 bg-pr/10 p-3">
          <p className="text-xs font-medium text-pr">Copy this now — it is never shown again.</p>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <code className="min-w-0 flex-1 truncate rounded bg-canvas px-2 py-1 font-mono text-xs text-ink">
              {reveal ? created : '•'.repeat(created.length)}
            </code>
            <Button variant="secondary" onClick={() => setReveal((value) => !value)}>
              {reveal ? 'Hide' : 'Show'}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                void navigator.clipboard?.writeText(created)
              }}
            >
              Copy
            </Button>
            <Button variant="ghost" onClick={() => setCreated(null)}>
              Done
            </Button>
          </div>
        </div>
      ) : null}

      <form
        className="flex flex-col gap-3"
        onSubmit={(event) => {
          event.preventDefault()
          create.mutate()
        }}
      >
        <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_140px_140px]">
          <Field
            label="Token name"
            value={name}
            placeholder="e.g. hermes"
            onChange={(event) => setName(event.target.value)}
            error={fieldErrors.name}
            required
          />
          <SelectField
            label="Scope"
            value={scope}
            options={[
              { value: 'read', label: 'Read only' },
              { value: 'write', label: 'Read + write' },
            ]}
            onChange={(event) => setScope(event.target.value as 'read' | 'write')}
            error={fieldErrors.scopes}
          />
          <Field
            label="Expires in (days)"
            type="number"
            min={1}
            max={365}
            value={expiry}
            placeholder="never"
            onChange={(event) => setExpiry(event.target.value)}
            error={fieldErrors.expires_in_days}
          />
        </div>
        <div className="flex items-center gap-2">
          <Button type="submit" disabled={create.isPending || name.trim() === ''}>
            {create.isPending ? 'Creating…' : 'Create token'}
          </Button>
        </div>
      </form>

      {create.error ? (
        <div className="mt-3">
          <ErrorState error={create.error} />
        </div>
      ) : null}
      {revoke.error ? (
        <div className="mt-3">
          <ErrorState error={revoke.error} />
        </div>
      ) : null}

      <p className="mt-4 text-[11px] text-ink-3">
        Then from the agent: <code className="font-mono">curl -H &quot;Authorization: Bearer
        fitos_…&quot; {ORIGIN}/api/v1/stats/analytics?weeks=4</code>
      </p>
    </>
  )
}
