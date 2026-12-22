import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import type { AIProviderKind, AISettings } from '../../lib/api'
import { EmptyState, ErrorState, Pill } from '../../components/feedback'
import { Button, Field, SectionTitle, SelectField } from '../../components/ui'

/**
 * Provider configuration. The key is write-only: the API returns only its last
 * four characters, so the field is never filled from the server.
 */
export function AICard() {
  const queryClient = useQueryClient()
  const overview = useQuery({ queryKey: ['ai'], queryFn: api.ai })

  const [provider, setProvider] = useState<AIProviderKind>('openai')
  const [baseURL, setBaseURL] = useState('')
  const [model, setModel] = useState('')
  const [apiKey, setAPIKey] = useState('')
  const [maxTokens, setMaxTokens] = useState('1024')
  const [timeoutMS, setTimeoutMS] = useState('20000')
  const [temperature, setTemperature] = useState('0.3')
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const saved: AISettings | null = overview.data?.settings ?? null

  // Seed the form from the stored settings once they arrive.
  useEffect(() => {
    if (!saved) return
    setProvider(saved.provider)
    setBaseURL(saved.base_url)
    setModel(saved.model)
    setMaxTokens(String(saved.max_output_tokens))
    setTimeoutMS(String(saved.request_timeout_ms))
    setTemperature(String(saved.temperature))
  }, [saved])

  const presets = overview.data?.presets ?? []
  const preset = presets.find((item) => item.kind === provider)

  const save = useMutation({
    mutationFn: () =>
      api.aiConfigure({
        provider,
        base_url: baseURL.trim(),
        model: model.trim(),
        api_key: apiKey.trim() === '' ? undefined : apiKey.trim(),
        max_output_tokens: Number.parseInt(maxTokens, 10),
        request_timeout_ms: Number.parseInt(timeoutMS, 10),
        temperature: Number.parseFloat(temperature),
      }),
    onSuccess: () => {
      setAPIKey('')
      setFieldErrors({})
      queryClient.invalidateQueries({ queryKey: ['ai'] })
    },
    onError: (error: unknown) => {
      if (error instanceof ApiError) setFieldErrors(error.fieldErrors())
    },
  })

  const check = useMutation({
    mutationFn: () => api.aiRecheck(),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ai'] }),
  })

  const disconnect = useMutation({
    mutationFn: () => api.aiDisconnect(),
    onSuccess: () => {
      setAPIKey('')
      setBaseURL('')
      setModel('')
      queryClient.invalidateQueries({ queryKey: ['ai'] })
    },
  })

  if (overview.isLoading) {
    return <p className="text-xs text-ink-3">Loading AI settings…</p>
  }
  if (overview.error) {
    return <ErrorState error={overview.error} onRetry={() => overview.refetch()} />
  }
  if (!overview.data?.enabled) {
    return (
      <>
        <SectionTitle badge={<Pill tone="neutral">disabled</Pill>}>AI coach</SectionTitle>
        <EmptyState
          title="AI is switched off on this instance"
          body="Set AI_ENABLED=true and restart the API to configure a provider. Nothing leaves this server until then."
        />
      </>
    )
  }

  return (
    <>
      <SectionTitle
        hint={`${overview.data.tokens_used_today} / ${overview.data.daily_token_budget} tokens today`}
        badge={
          saved ? (
            <Pill tone={saved.status === 'ok' ? 'ok' : saved.status === 'needs_key' ? 'danger' : 'warn'}>
              {saved.status}
            </Pill>
          ) : (
            <Pill tone="neutral">not configured</Pill>
          )
        }
      >
        AI coach
      </SectionTitle>

      <p className="mb-4 text-xs text-ink-3">
        The coach needs a model that supports tool calling: it reads your records through allowlisted tools
        and never sees SQL. The key is stored encrypted and never returned.
      </p>

      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          save.mutate()
        }}
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            label="Provider"
            value={provider}
            options={presets.map((item) => ({ value: item.kind, label: item.label }))}
            onChange={(event) => {
              const kind = event.target.value as AIProviderKind
              setProvider(kind)
              const next = presets.find((item) => item.kind === kind)
              if (next && next.base_url !== '') setBaseURL(next.base_url)
            }}
          />

          <Field
            label="Model"
            value={model}
            placeholder={preset?.example_model || 'the model id your provider lists'}
            onChange={(event) => setModel(event.target.value)}
            error={fieldErrors.model}
            hint={preset?.docs_hint}
            required
          />
        </div>

        <Field
          label="API base URL"
          value={baseURL}
          placeholder="https://api.openai.com/v1"
          onChange={(event) => setBaseURL(event.target.value)}
          error={fieldErrors.base_url}
          hint="Everything is called as POST {base_url}/chat/completions."
          required
        />

        <Field
          label={saved ? `API key (stored: ••••${saved.key_last4})` : 'API key'}
          type="password"
          value={apiKey}
          autoComplete="off"
          placeholder={saved ? 'leave blank to keep the stored key' : 'sk-…'}
          onChange={(event) => setAPIKey(event.target.value)}
          error={fieldErrors.api_key}
        />

        <div className="grid gap-4 sm:grid-cols-3">
          <Field
            label="Max output tokens"
            type="number"
            min={64}
            max={8192}
            value={maxTokens}
            onChange={(event) => setMaxTokens(event.target.value)}
            error={fieldErrors.max_output_tokens}
          />
          <Field
            label="Timeout (ms)"
            type="number"
            min={1000}
            max={120000}
            value={timeoutMS}
            onChange={(event) => setTimeoutMS(event.target.value)}
            error={fieldErrors.request_timeout_ms}
          />
          <Field
            label="Temperature"
            type="number"
            step="0.1"
            min={0}
            max={2}
            value={temperature}
            onChange={(event) => setTemperature(event.target.value)}
            error={fieldErrors.temperature}
          />
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" disabled={save.isPending}>
            {save.isPending ? 'Checking model…' : saved ? 'Save and re-check' : 'Connect provider'}
          </Button>
          {saved ? (
            <Button
              type="button"
              variant="secondary"
              onClick={() => check.mutate()}
              disabled={check.isPending}
            >
              {check.isPending ? 'Checking…' : 'Check capabilities'}
            </Button>
          ) : null}
          {saved ? (
            <Button
              type="button"
              variant="ghost"
              onClick={() => disconnect.mutate()}
              disabled={disconnect.isPending}
            >
              Disconnect
            </Button>
          ) : null}
        </div>
      </form>

      {save.error ? (
        <div className="mt-4">
          <ErrorState error={save.error} />
        </div>
      ) : null}
      {check.error ? (
        <div className="mt-4">
          <ErrorState error={check.error} />
        </div>
      ) : null}
      {disconnect.error ? (
        <div className="mt-4">
          <ErrorState error={disconnect.error} />
        </div>
      ) : null}

      {saved ? (
        <dl className="mt-4 grid grid-cols-2 gap-3 rounded-[var(--radius-data)] border border-line bg-canvas p-3 text-xs sm:grid-cols-4">
          <Capability label="Tool calling" ok={saved.capabilities.tool_calling} />
          <Capability label="Streaming" ok={saved.capabilities.streaming} optional />
          <Capability label="Structured output" ok={saved.capabilities.structured_output} optional />
          <div>
            <dt className="text-ink-3">Last checked</dt>
            <dd className="numeric text-ink">{saved.last_checked_at ? saved.last_checked_at.slice(0, 19) : 'never'}</dd>
          </div>
          {saved.last_error ? (
            <div className="col-span-2 sm:col-span-4">
              <dt className="text-ink-3">Last error</dt>
              <dd className="text-danger/90">{saved.last_error}</dd>
            </div>
          ) : null}
        </dl>
      ) : null}
    </>
  )
}

function Capability({ label, ok, optional = false }: { label: string; ok: boolean; optional?: boolean }) {
  return (
    <div>
      <dt className="text-ink-3">{label}</dt>
      <dd className={ok ? 'text-pr' : optional ? 'text-ink-3' : 'text-danger'}>
        {ok ? 'yes' : optional ? 'not used' : 'no — the coach needs this'}
      </dd>
    </div>
  )
}
