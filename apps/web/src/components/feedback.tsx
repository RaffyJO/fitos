import type { ReactNode } from 'react'
import { useEffect, useRef } from 'react'

export function Skeleton({ className = '' }: { className?: string }) {
  return (
    <div
      className={`animate-pulse rounded-[var(--radius-data)] bg-raised ${className}`}
      aria-hidden="true"
    />
  )
}

/** A polite loading block: screen readers hear the label, sighted users see shape. */
export function LoadingBlock({ label = 'Loading', rows = 3 }: { label?: string; rows?: number }) {
  return (
    <div role="status" aria-live="polite" className="flex flex-col gap-2">
      <span className="sr-only">{label}</span>
      {Array.from({ length: rows }).map((_, index) => (
        <Skeleton key={index} className="h-9 w-full" />
      ))}
    </div>
  )
}

export function ErrorState({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const message = error instanceof Error ? error.message : 'Something went wrong.'
  return (
    <div
      role="alert"
      className="flex flex-col items-start gap-3 rounded-[var(--radius-data)] border border-danger/40 bg-danger/10 p-4"
    >
      <div>
        <p className="text-sm font-medium text-danger">Could not load this</p>
        <p className="mt-1 text-xs text-danger/90">{message}</p>
      </div>
      {onRetry ? (
        <button
          type="button"
          onClick={onRetry}
          className="rounded-[var(--radius-control)] border border-danger/40 px-3 py-1.5 text-xs font-medium text-danger hover:bg-danger/10"
        >
          Try again
        </button>
      ) : null}
    </div>
  )
}

export function EmptyState({
  title,
  body,
  action,
}: {
  title: string
  body: string
  action?: ReactNode
}) {
  return (
    <div className="flex flex-col items-start gap-2 rounded-[var(--radius-data)] border border-dashed border-line px-5 py-8">
      <p className="text-sm font-medium text-ink">{title}</p>
      <p className="max-w-prose text-sm text-ink-3">{body}</p>
      {action ? <div className="mt-2">{action}</div> : null}
    </div>
  )
}

const statTones = {
  default: 'text-ink',
  load: 'text-load',
  endurance: 'text-endurance',
  recovery: 'text-recovery',
  pr: 'text-pr',
}

export function Stat({
  label,
  value,
  unit,
  hint,
  tone = 'default',
}: {
  label: string
  value: string
  unit?: string
  hint?: string
  tone?: keyof typeof statTones
}) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium uppercase tracking-[0.12em] text-ink-3">{label}</span>
      <span className={`numeric text-2xl font-semibold leading-none ${statTones[tone]}`}>
        {value}
        {unit ? <span className="ml-1 text-sm font-medium text-ink-3">{unit}</span> : null}
      </span>
      {hint ? <span className="text-xs text-ink-3">{hint}</span> : null}
    </div>
  )
}

const pillTones = {
  neutral: 'border-line text-ink-2',
  ok: 'border-pr/40 text-pr bg-pr/10',
  warn: 'border-warn/40 text-warn bg-warn/10',
  danger: 'border-danger/40 text-danger bg-danger/10',
  info: 'border-endurance/40 text-endurance bg-endurance/10',
  load: 'border-load/40 text-load bg-load/10',
  pr: 'border-pr/40 text-pr bg-pr/10',
  recovery: 'border-recovery/40 text-recovery bg-recovery/10',
}

export function Pill({
  children,
  tone = 'neutral',
}: {
  children: ReactNode
  tone?: keyof typeof pillTones
}) {
  return (
    <span
      className={`inline-flex items-center gap-1 whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] font-medium ${pillTones[tone]}`}
    >
      {children}
    </span>
  )
}

export function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: T
  options: { value: T; label: string }[]
  onChange: (value: T) => void
  label: string
}) {
  return (
    <div role="group" aria-label={label} className="inline-flex rounded-[var(--radius-control)] border border-line p-0.5">
      {options.map((option) => {
        const active = option.value === value
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.value)}
            className={`rounded-[8px] px-3 py-1.5 text-xs font-medium transition-colors ${
              active ? 'bg-ink text-canvas' : 'text-ink-2 hover:text-ink'
            }`}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}

export function Modal({
  open,
  title,
  onClose,
  children,
  wide = false,
}: {
  open: boolean
  title: string
  onClose: () => void
  children: ReactNode
  wide?: boolean
}) {
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    const previous = document.activeElement
    ref.current?.focus()
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = ''
      if (previous instanceof HTMLElement) previous.focus()
    }
  }, [open, onClose])

  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center bg-black/70 p-0 sm:items-center sm:p-6">
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        className={`max-h-[92vh] w-full overflow-y-auto rounded-t-[12px] border border-line bg-panel p-5 shadow-2xl sm:rounded-[var(--radius-control)] ${
          wide ? 'sm:max-w-2xl' : 'sm:max-w-md'
        }`}
      >
        <div className="mb-4 flex items-start justify-between gap-4">
          <h2 className="text-sm font-semibold uppercase tracking-[0.12em] text-ink-2">{title}</h2>
          <button
            type="button"
            onClick={onClose}
            className="rounded-[var(--radius-control)] px-2 py-1 text-xs text-ink-3 hover:text-ink"
          >
            Close
          </button>
        </div>
        {children}
      </div>
    </div>
  )
}
