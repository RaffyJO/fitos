import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { useEffect, useRef, useState } from 'react'
import { api } from '../../lib/api'
import { ApiError } from '../../lib/api'
import type { AIChatResult, AICitation, AIMessage, AIPlanProposal } from '../../lib/api'
import { formatDate, formatTargets } from '../../lib/format'
import { Markdown } from '../../components/markdown'
import { EmptyState, ErrorState, Pill } from '../../components/feedback'
import { Button, Card, SectionTitle, Textarea } from '../../components/ui'
import { PageHeader } from '../../components/Shell'

/**
 * The coach. Every number in an answer comes from a server-side tool; this page
 * renders what came back and lists the citations, so a reader can see which query
 * produced which claim. It cannot change a plan: it can only show drafts.
 */
export function CoachPage() {
  const queryClient = useQueryClient()
  const [activeID, setActiveID] = useState<string | null>(null)
  const [draft, setDraft] = useState('')
  const [pending, setPending] = useState<string | null>(null)
  const threadRef = useRef<HTMLDivElement>(null)

  const overview = useQuery({ queryKey: ['ai'], queryFn: api.ai })
  const conversations = useQuery({
    queryKey: ['ai', 'conversations'],
    queryFn: api.aiConversations,
    enabled: overview.data?.enabled === true,
  })
  const messages = useQuery({
    queryKey: ['ai', 'messages', activeID],
    queryFn: () => api.aiMessages(activeID ?? ''),
    enabled: Boolean(activeID),
  })
  const send = useMutation({
    mutationFn: async (text: string) => {
      const trimmed = text.trim()
      if (!trimmed) throw new Error('Write a question first.')
      return activeID ? api.aiSendMessage(activeID, trimmed) : api.aiStartConversation(trimmed)
    },
    onMutate: (text: string) => setPending(text.trim()),
    onSuccess: (result: AIChatResult) => {
      setDraft('')
      setPending(null)
      setActiveID(result.conversation_id)
      queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
      queryClient.invalidateQueries({ queryKey: ['ai', 'messages', result.conversation_id] })
      queryClient.invalidateQueries({ queryKey: ['ai'] })
    },
    onError: () => {
      setPending(null)
      // The question is already stored server-side, so refresh the thread list:
      // a provider failure must not hide the conversation from the athlete.
      queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
      queryClient.invalidateQueries({ queryKey: ['ai'] })
    },
  })

  // Scroll the thread, not the page: scrolling the window was what pushed the
  // composer off screen after every answer.
  useEffect(() => {
    const box = threadRef.current
    if (!box) return
    box.scrollTop = box.scrollHeight
  }, [messages.data, pending])

  const settings = overview.data?.settings
  const canChat =
    overview.data?.enabled === true &&
    overview.data?.configured === true &&
    settings?.capabilities.tool_calling === true

  const thread: AIMessage[] = messages.data?.messages ?? []

  return (
    <>
      <PageHeader
        eyebrow="Coach"
        title="Ask about your training"
        subtitle="Answers are built from your own records by read-only tools, and every figure is cited."
        actions={
          <Button
            variant="secondary"
            onClick={() => {
              setActiveID(null)
              setDraft('')
            }}
          >
            New chat
          </Button>
        }
      />

      <div className="grid gap-4 lg:h-[calc(100dvh-11rem)] lg:grid-cols-[260px_minmax(0,1fr)]">
        <Card className="hidden max-h-full overflow-y-auto lg:block">
          <SectionTitle hint={String(conversations.data?.count ?? 0)}>History</SectionTitle>
          {conversations.isLoading ? (
            <p className="text-xs text-ink-3">Loading…</p>
          ) : conversations.error ? (
            <ErrorState error={conversations.error} onRetry={() => conversations.refetch()} />
          ) : conversations.data?.conversations.length ? (
            <ul className="flex flex-col gap-1">
              {conversations.data.conversations.map((item) => (
                <li key={item.id}>
                  <button
                    type="button"
                    onClick={() => setActiveID(item.id)}
                    aria-current={item.id === activeID ? 'true' : undefined}
                    className={`w-full rounded-[var(--radius-control)] px-2.5 py-2 text-left text-sm transition-colors ${
                      item.id === activeID ? 'bg-raised text-ink' : 'text-ink-2 hover:bg-raised/60'
                    }`}
                  >
                    <span className="line-clamp-2 block">{item.title}</span>
                    <span className="numeric mt-0.5 block text-[11px] text-ink-3">
                      {item.message_count} messages
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <EmptyState title="No conversations" body="Ask your first question to start a thread." />
          )}
        </Card>

        <div className="flex min-h-0 min-w-0 flex-col gap-3">
          <ProviderBanner
            enabled={overview.data?.enabled ?? false}
            configured={overview.data?.configured ?? false}
            model={settings?.model ?? null}
            toolCalling={settings?.capabilities.tool_calling ?? false}
            status={settings?.status ?? null}
            lastError={settings?.last_error ?? null}
            used={overview.data?.tokens_used_today ?? 0}
            budget={overview.data?.daily_token_budget ?? 0}
          />

          {/*
            A chat layout, not a document: the thread scrolls inside its own box and
            the composer stays put. The conversation list only appears from lg up,
            where there is room for a column.
          */}
          <Card className="flex min-h-0 flex-1 flex-col p-0">
            <div className="flex items-center justify-between gap-3 border-b border-line px-5 py-3">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.14em] text-ink-3">
                Conversation
              </h2>
              <span className="numeric text-xs text-ink-3">
                {activeID ? 'this thread' : 'new thread'}
              </span>
            </div>

            <div
              ref={threadRef}
              className="min-h-0 flex-1 overflow-y-auto px-5 py-4 max-lg:max-h-[60vh]"
            >
              {messages.isLoading ? (
                <p className="text-xs text-ink-3">Loading messages…</p>
              ) : messages.error ? (
                <ErrorState error={messages.error} onRetry={() => messages.refetch()} />
              ) : thread.length === 0 && !pending ? (
                send.error ? (
                  <p className="text-xs text-ink-3">
                    No answer was produced for that question. It is saved in the thread list on the
                    left, so you can open it and try again.
                  </p>
                ) : (
                  <EmptyState
                    title="Nothing asked yet"
                    body="Try “How did the last 30 days go?” or “Is my squat progressing?” The answer is computed from your records, not guessed."
                  />
                )
              ) : (
                <ol className="flex flex-col gap-4">
                  {thread.map((message) => (
                    <MessageRow key={message.id} message={message} />
                  ))}
                  {pending ? (
                    <li className="flex flex-col gap-1">
                      <span className="text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">
                        You
                      </span>
                      <p className="whitespace-pre-line text-sm text-ink">{pending}</p>
                      <span className="mt-2 flex items-center gap-2 text-xs text-ink-3">
                        <span className="inline-block h-1.5 w-1.5 animate-pulse rounded-full bg-endurance" />
                        Reading your records…
                      </span>
                    </li>
                  ) : null}
                </ol>
              )}
            </div>

            <div className="shrink-0 border-t border-line">
              <ProposalsCard />
              {send.error ? (
                <div className="px-5 pt-4">
                  <ErrorState
                    error={send.error}
                    onRetry={
                      // A gateway timeout does not mean the turn failed: the API now
                      // finishes and stores the answer. Reloading the thread is the
                      // way to pick it up.
                      activeID ? () => messages.refetch() : () => conversations.refetch()
                    }
                  />
                  <p className="mt-2 text-[11px] text-ink-3">
                    {isGatewayError(send.error)
                      ? 'The server took too long to answer. The turn keeps running, so reloading this thread in a moment usually shows the answer — and any draft it saved.'
                      : 'Your question is saved. Reload the thread to see whether an answer arrived.'}
                  </p>
                </div>
              ) : null}
              <form
                className="flex flex-col gap-2 px-5 py-4"
                onSubmit={(event) => {
                  event.preventDefault()
                  send.mutate(draft)
                }}
              >
                <label className="sr-only" htmlFor="coach-message">
                  Your question
                </label>
                <Textarea
                  id="coach-message"
                  rows={2}
                  value={draft}
                  maxLength={4000}
                  placeholder={
                    canChat
                      ? 'e.g. Compare my running in October with September — Enter to send, Shift+Enter for a new line'
                      : 'Connect an AI provider in Settings first'
                  }
                  disabled={!canChat || send.isPending}
                  onChange={(event) => setDraft(event.target.value)}
                  onKeyDown={(event) => {
                    // Enter sends; Shift+Enter inserts a line break. isComposing
                    // keeps an IME candidate window from submitting the message.
                    if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
                    event.preventDefault()
                    if (!send.isPending && draft.trim() !== '') send.mutate(draft)
                  }}
                />
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <p className="text-[11px] text-ink-3">
                    Enter sends · Shift+Enter adds a line. The coach cannot change your plan — it can
                    only draft one for you to approve.
                  </p>
                  <Button type="submit" disabled={!canChat || send.isPending || draft.trim() === ''}>
                    {send.isPending ? 'Thinking…' : 'Send'}
                  </Button>
                </div>
              </form>
            </div>
          </Card>
        </div>
      </div>
    </>
  )
}

/** isGatewayError reports a proxy or upstream timeout, which is not a failed turn. */
function isGatewayError(error: unknown): boolean {
  return error instanceof ApiError && (error.status === 504 || error.status === 502 || error.status === 503)
}

function ProviderBanner({
  enabled,
  configured,
  model,
  toolCalling,
  status,
  lastError,
  used,
  budget,
}: {
  enabled: boolean
  configured: boolean
  model: string | null
  toolCalling: boolean
  status: string | null
  lastError: string | null
  used: number
  budget: number
}) {
  if (!enabled) {
    return (
      <Card>
        <EmptyState
          title="The AI layer is switched off"
          body="An operator has to set AI_ENABLED=true and restart the API. Everything else in FitOS keeps working without it."
        />
      </Card>
    )
  }

  if (!configured) {
    return (
      <Card>
        <EmptyState
          title="No AI provider connected"
          body="Add an OpenAI-compatible provider in Settings — OpenAI, Anthropic, Google, OpenRouter, OpenCode, or your own endpoint."
          action={
            <Link to="/settings">
              <Button>Open settings</Button>
            </Link>
          }
        />
      </Card>
    )
  }

  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Pill tone={status === 'ok' ? 'ok' : 'warn'}>{status === 'ok' ? 'Provider ready' : status ?? 'unverified'}</Pill>
          <span className="numeric text-xs text-ink-3">{model}</span>
          {!toolCalling ? <Pill tone="danger">no tool calling</Pill> : null}
        </div>
        <span className="numeric text-xs text-ink-3">
          {budget > 0
            ? `${used.toLocaleString('en-US')} / ${budget.toLocaleString('en-US')} tokens today`
            : `${used} tokens today`}
        </span>
      </div>
      {!toolCalling ? (
        <p className="mt-3 rounded-[var(--radius-data)] border border-danger/40 bg-danger/10 p-3 text-xs text-danger">
          This model answered without calling the tool it was given, so it cannot read your records. The coach
          is disabled rather than guessing. Pick a model with tool support, then run Check in Settings.
        </p>
      ) : null}
      {lastError && toolCalling ? <p className="mt-3 text-xs text-ink-3">{lastError}</p> : null}
    </Card>
  )
}

function MessageRow({ message }: { message: AIMessage }) {
  const citations = message.citations ?? []

  return (
    <li className="flex flex-col gap-1.5">
      <span className="text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">
        {message.role === 'user' ? 'You' : 'Coach'}
      </span>
      {message.role === 'user' ? (
        <p className="whitespace-pre-line text-sm leading-relaxed text-ink">{message.content}</p>
      ) : (
        <Markdown text={message.content} />
      )}

      {citations.length > 0 ? (
        <details className="text-xs text-ink-3">
          <summary className="cursor-pointer select-none hover:text-ink">
            {citations.length} {citations.length === 1 ? 'source' : 'sources'} used
          </summary>
          <ul className="mt-2 flex flex-col gap-1">
            {citations.map((citation, index) => (
              <CitationRow key={`${citation.tool}-${index}`} citation={citation} />
            ))}
          </ul>
        </details>
      ) : null}

      {message.model ? (
        <span className="numeric text-[11px] text-ink-3">
          {message.provider} · {message.model}
          {message.input_tokens !== null
            ? ` · ${message.input_tokens}+${message.output_tokens ?? 0} tokens`
            : ''}
        </span>
      ) : null}
    </li>
  )
}

function CitationRow({ citation }: { citation: AICitation }) {
  if (citation.error) {
    return (
      <li className="rounded-[var(--radius-data)] border border-danger/30 px-2 py-1 text-danger/90">
        {citation.tool}: refused — {citation.error}
      </li>
    )
  }
  return (
    <li className="rounded-[var(--radius-data)] border border-line px-2 py-1">
      <span className="numeric text-ink-2">{citation.tool}</span>
      {citation.range ? <span className="numeric"> · {citation.range}</span> : null}
      <span className="numeric"> · {citation.row_count} rows</span>
    </li>
  )
}

/** Drafts awaiting a decision. Approving is the only way a plan changes. */
function ProposalsCard() {
  const queryClient = useQueryClient()
  const [openID, setOpenID] = useState<string | null>(null)

  const drafts = useQuery({ queryKey: ['ai', 'proposals'], queryFn: () => api.aiProposals('draft') })
  const approve = useMutation({
    mutationFn: (id: string) => api.aiApproveProposal(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['ai', 'proposals'] })
      queryClient.invalidateQueries({ queryKey: ['routines'] })
      queryClient.invalidateQueries({ queryKey: ['calendar'] })
    },
  })
  const discard = useMutation({
    mutationFn: (id: string) => api.aiDiscardProposal(id),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ai', 'proposals'] }),
  })

  if (drafts.isLoading || drafts.error) return null
  const list: AIPlanProposal[] = drafts.data?.proposals ?? []
  if (list.length === 0) return null

  return (
    <div className="max-h-56 overflow-y-auto border-b border-line px-5 py-3">
      <div className="mb-2 flex items-center justify-between gap-2">
        <h2 className="text-[11px] font-semibold uppercase tracking-[0.14em] text-ink-3">
          Proposed plans
        </h2>
        <Pill tone="warn">needs approval</Pill>
      </div>
      <ul className="flex flex-col gap-3">
        {list.map((proposal) => (
          <li key={proposal.id} className="rounded-[var(--radius-data)] border border-line p-3">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div className="min-w-0">
                <p className="text-sm font-medium text-ink">{proposal.plan.name}</p>
                <p className="mt-0.5 text-xs text-ink-3">{proposal.rationale}</p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button
                  variant="secondary"
                  onClick={() => setOpenID(openID === proposal.id ? null : proposal.id)}
                >
                  {openID === proposal.id ? 'Hide' : 'Review'}
                </Button>
                <Button
                  onClick={() => approve.mutate(proposal.id)}
                  disabled={approve.isPending || discard.isPending}
                >
                  {approve.isPending && approve.variables === proposal.id ? 'Saving…' : 'Approve'}
                </Button>
                <Button
                  variant="ghost"
                  onClick={() => discard.mutate(proposal.id)}
                  disabled={approve.isPending || discard.isPending}
                >
                  Discard
                </Button>
              </div>
            </div>

            {openID === proposal.id ? (
              <div className="mt-3 flex flex-col gap-3">
                {proposal.plan.runs?.length ? (
                  <div>
                    <p className="text-xs font-medium uppercase tracking-[0.12em] text-ink-3">
                      Running days
                    </p>
                    <ul className="mt-1 flex flex-col divide-y divide-line">
                      {proposal.plan.runs.map((run) => (
                        <li
                          key={`${run.weekday}-${run.kind}`}
                          className="flex items-center justify-between gap-3 py-1.5 text-sm"
                        >
                          <span className="capitalize text-ink">{run.weekday}</span>
                          <span className="numeric text-xs text-ink-3">
                            {run.kind}
                            {run.distance_km ? ` · ${run.distance_km} km` : ''}
                            {run.duration_min ? ` · ${run.duration_min} min` : ''}
                            {run.note ? ` · ${run.note}` : ''}
                          </span>
                        </li>
                      ))}
                    </ul>
                  </div>
                ) : null}

                {proposal.plan.days.map((day) => (
                  <div key={day.name}>
                    <p className="text-xs font-medium uppercase tracking-[0.12em] text-ink-3">{day.name}</p>
                    <ul className="mt-1 flex flex-col divide-y divide-line">
                      {day.exercises.map((exercise) => (
                        <li
                          key={`${day.name}-${exercise.exercise_id}-${exercise.sets}`}
                          className="flex items-center justify-between gap-3 py-1.5 text-sm"
                        >
                          <span className="text-ink">{exercise.exercise_name}</span>
                          <span className="numeric text-xs text-ink-3">
                            {formatTargets(exercise.sets, exercise.reps_min, exercise.reps_max)}
                            {exercise.weight_kg ? ` · ${exercise.weight_kg} kg` : ''}
                          </span>
                        </li>
                      ))}
                    </ul>
                  </div>
                ))}
                <p className="text-[11px] text-ink-3">
                  Approving creates the gym routine and puts each running day on the calendar. Your
                  existing routines and schedule stay as they are until you switch to it.
                </p>
              </div>
            ) : null}

            {approve.error ? <ErrorState error={approve.error} /> : null}
            {discard.error ? <ErrorState error={discard.error} /> : null}
            {approve.isSuccess && approve.variables === proposal.id ? (
              <p className="mt-2 text-xs text-pr">
                Routed into “{approve.data?.routine.name}” on {formatDate(proposal.created_at.slice(0, 10))}.
              </p>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  )
}
