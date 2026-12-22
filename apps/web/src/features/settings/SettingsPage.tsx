import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import type { Me, Settings } from '../../lib/api'
import { EmptyState, ErrorState } from '../../components/feedback'
import { Button, Card, Field, ProblemSummary, SectionTitle, SelectField } from '../../components/ui'
import { PageHeader } from '../../components/Shell'
import { sessionKey } from '../auth/session'
import { GarminCard } from './GarminCard'
import { AICard } from './AICard'
import { GoalsCard } from './GoalsCard'
import { AgentAccessCard } from './AgentAccessCard'

const WEEKDAYS = [
  { value: '0', label: 'Sunday' },
  { value: '1', label: 'Monday' },
  { value: '2', label: 'Tuesday' },
  { value: '3', label: 'Wednesday' },
  { value: '4', label: 'Thursday' },
  { value: '5', label: 'Friday' },
  { value: '6', label: 'Saturday' },
]

interface Draft {
  unit_system: Settings['unit_system']
  timezone: string
  week_starts_on: number
  default_rest_seconds: string
  effort_scale: Settings['effort_scale']
}

function toDraft(settings: Settings): Draft {
  return {
    unit_system: settings.unit_system,
    timezone: settings.timezone,
    week_starts_on: settings.week_starts_on,
    default_rest_seconds: String(settings.default_rest_seconds),
    effort_scale: settings.effort_scale,
  }
}

export function SettingsPage({ settings }: { settings: Settings }) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()

  const [current, setCurrent] = useState(settings)
  const [draft, setDraft] = useState<Draft>(() => toDraft(settings))
  const [problem, setProblem] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [saved, setSaved] = useState(false)


  const save = useMutation({
    mutationFn: () =>
      api.updateSettings({
        unit_system: draft.unit_system,
        timezone: draft.timezone.trim(),
        week_starts_on: draft.week_starts_on,
        default_rest_seconds: Number.parseInt(draft.default_rest_seconds, 10),
        effort_scale: draft.effort_scale,
        version: current.version,
      }),
    onSuccess: (updated) => {
      setCurrent(updated)
      setDraft(toDraft(updated))
      setProblem(null)
      setFieldErrors({})
      setSaved(true)
      queryClient.setQueryData<Me>(sessionKey, (old) => (old ? { ...old, settings: updated } : old))
    },
    onError: (error: unknown) => {
      setSaved(false)
      if (error instanceof ApiError) {
        if (error.code === 'version_conflict') {
          setProblem('These settings changed elsewhere. Reload to see the current values.')
          return
        }
        setProblem(error.message)
        setFieldErrors(error.fieldErrors())
        return
      }
      setProblem('Could not reach the server.')
    },
  })

  const logoutAll = useMutation({
    mutationFn: () => api.logoutAll(),
    onSuccess: () => {
      queryClient.clear()
      navigate('/login', { replace: true })
    },
  })

  const dirty =
    draft.unit_system !== current.unit_system ||
    draft.timezone !== current.timezone ||
    draft.week_starts_on !== current.week_starts_on ||
    draft.default_rest_seconds !== String(current.default_rest_seconds) ||
    draft.effort_scale !== current.effort_scale

  return (
    <>
      <PageHeader eyebrow="Account" title="Settings" subtitle="Preferences apply to every device you sign in on." />

      <div className="flex flex-col gap-5">
        <Card>
          <SectionTitle hint={`v${current.version}`}>Training preferences</SectionTitle>

          <form
            className="grid gap-4 sm:grid-cols-2"
            onSubmit={(event) => {
              event.preventDefault()
              setSaved(false)
              save.mutate()
            }}
            noValidate
          >
            {problem ? (
              <div className="sm:col-span-2">
                <ProblemSummary message={problem} />
              </div>
            ) : null}

            <SelectField
              label="Units"
              value={draft.unit_system}
              error={fieldErrors.unit_system}
              options={[
                { value: 'metric', label: 'Metric (kg, km)' },
                { value: 'imperial', label: 'Imperial (lb, mi)' },
              ]}
              onChange={(event) =>
                setDraft({ ...draft, unit_system: event.target.value as Draft['unit_system'] })
              }
            />

            <Field
              label="Time zone"
              value={draft.timezone}
              error={fieldErrors.timezone}
              hint="IANA name, e.g. Asia/Jakarta. Decides what 'today' means."
              spellCheck={false}
              onChange={(event) => setDraft({ ...draft, timezone: event.target.value })}
            />

            <SelectField
              label="Week starts on"
              value={String(draft.week_starts_on)}
              error={fieldErrors.week_starts_on}
              options={WEEKDAYS}
              onChange={(event) =>
                setDraft({ ...draft, week_starts_on: Number.parseInt(event.target.value, 10) })
              }
            />

            <Field
              label="Default rest"
              type="number"
              min={0}
              max={1800}
              step={15}
              value={draft.default_rest_seconds}
              error={fieldErrors.default_rest_seconds}
              hint="Seconds between sets when a routine does not specify one."
              onChange={(event) => setDraft({ ...draft, default_rest_seconds: event.target.value })}
            />

            <SelectField
              label="Effort scale"
              value={draft.effort_scale}
              error={fieldErrors.effort_scale}
              options={[
                { value: 'none', label: 'Off' },
                { value: 'rir', label: 'RIR (reps in reserve)' },
                { value: 'rpe', label: 'RPE (rate of perceived exertion)' },
              ]}
              onChange={(event) =>
                setDraft({ ...draft, effort_scale: event.target.value as Draft['effort_scale'] })
              }
            />

            <div className="flex items-center gap-3 sm:col-span-2">
              <Button type="submit" disabled={!dirty || save.isPending || draft.default_rest_seconds === ''}>
                {save.isPending ? 'Saving…' : 'Save changes'}
              </Button>
              {saved && !dirty ? (
                <span role="status" className="text-xs text-pr">
                  Saved
                </span>
              ) : null}
              {dirty ? <span className="text-xs text-ink-3">Unsaved changes</span> : null}
            </div>
          </form>
        </Card>

        <Card>
          <GarminCard />
        </Card>

        <Card>
          <AICard />
        </Card>

        <Card>
          <GoalsCard />
        </Card>

        <Card>
          <AgentAccessCard />
        </Card>

        <Card>
          <SectionTitle>Data</SectionTitle>
          <EmptyState
            title="Export is not built yet"
            body="The schema supports a full export; the endpoint arrives with the reporting phase. Until then, a database dump is the complete record."
          />
        </Card>

        <Card>
          <SectionTitle>Sessions</SectionTitle>
          <div className="flex flex-wrap items-center gap-3">
            <Button variant="secondary" onClick={() => logoutAll.mutate()} disabled={logoutAll.isPending}>
              {logoutAll.isPending ? 'Signing out…' : 'Sign out everywhere'}
            </Button>
            <p className="text-xs text-ink-3">
              Revokes every browser session for this account, including this one.
            </p>
          </div>
          {logoutAll.error ? <div className="mt-3"><ErrorState error={logoutAll.error} /></div> : null}
        </Card>
      </div>
    </>
  )
}
