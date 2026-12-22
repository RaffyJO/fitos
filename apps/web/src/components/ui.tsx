import type { ButtonHTMLAttributes, InputHTMLAttributes, ReactNode, SelectHTMLAttributes, TextareaHTMLAttributes } from 'react'
import { useId } from 'react'
import type { FieldIssue } from '../lib/api'

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger'

const buttonStyles: Record<ButtonVariant, string> = {
  primary:
    'bg-ink text-canvas hover:bg-ink-2 disabled:bg-ink-3 disabled:text-canvas/70 border border-transparent',
  secondary: 'bg-raised text-ink hover:bg-line border border-line',
  ghost: 'bg-transparent text-ink-2 hover:text-ink hover:bg-raised border border-transparent',
  danger: 'bg-transparent text-danger hover:bg-danger/10 border border-danger/40',
}

export function Button({
  variant = 'primary',
  className = '',
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: ButtonVariant }) {
  return (
    <button
      {...props}
      className={[
        'inline-flex items-center justify-center gap-2 rounded-[var(--radius-control)]',
        'px-4 py-2 text-sm font-medium transition-colors',
        'disabled:cursor-not-allowed disabled:opacity-70',
        buttonStyles[variant],
        className,
      ].join(' ')}
    />
  )
}

export function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <section
      className={`rounded-[var(--radius-data)] border border-line bg-panel p-5 ${className}`}
    >
      {children}
    </section>
  )
}

export function SectionTitle({
  children,
  hint,
  badge,
}: {
  children: ReactNode
  hint?: string
  badge?: ReactNode
}) {
  return (
    <div className="mb-4 flex items-baseline justify-between gap-4">
      <h2 className="text-[11px] font-semibold uppercase tracking-[0.14em] text-ink-3">
        {children}
      </h2>
      <div className="flex items-center gap-2">
        {badge}
        {hint ? <span className="numeric text-xs text-ink-3">{hint}</span> : null}
      </div>
    </div>
  )
}

interface FieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string
  error?: string
  hint?: string
}export function Field({ label, error, hint, className = '', ...props }: FieldProps) {
  const id = useId()
  const describedBy = error ? `${id}-error` : hint ? `${id}-hint` : undefined

  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-xs font-medium text-ink-2">
        {label}
      </label>
      <input
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        {...props}
        className={[
          'rounded-[var(--radius-data)] border bg-canvas px-3 py-2 text-sm text-ink',
          'placeholder:text-ink-3 focus:border-endurance focus:outline-none',
          error ? 'border-danger' : 'border-line',
          className,
        ].join(' ')}
      />
      {error ? (
        <p id={`${id}-error`} className="text-xs text-danger">
          {error}
        </p>
      ) : hint ? (
        <p id={`${id}-hint`} className="text-xs text-ink-3">
          {hint}
        </p>
      ) : null}
    </div>
  )
}

interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string
  error?: string
  options: { value: string; label: string }[]
}

export function SelectField({ label, error, options, className = '', ...props }: SelectFieldProps) {
  const id = useId()
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-xs font-medium text-ink-2">
        {label}
      </label>
      <select
        id={id}
        aria-invalid={error ? true : undefined}
        {...props}
        className={[
          'rounded-[var(--radius-data)] border bg-canvas px-3 py-2 text-sm text-ink',
          'focus:border-endurance focus:outline-none',
          error ? 'border-danger' : 'border-line',
          className,
        ].join(' ')}
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
      {error ? <p className="text-xs text-danger">{error}</p> : null}
    </div>
  )
}

export function ProblemSummary({ message, issues }: { message: string; issues?: FieldIssue[] }) {
  return (
    <div
      role="alert"
      className="rounded-[var(--radius-data)] border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger"
    >
      <p>{message}</p>
      {issues && issues.length > 0 ? (
        <ul className="mt-1 list-disc pl-5 text-xs">
          {issues.map((issue) => (
            <li key={issue.field}>
              {issue.field}: {issue.message}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

export function StatusPill({
  tone,
  children,
}: {
  tone: 'on' | 'off' | 'info'
  children: ReactNode
}) {
  const tones = {
    on: 'border-pr/40 text-pr bg-pr/10',
    off: 'border-line text-ink-3 bg-raised',
    info: 'border-endurance/40 text-endurance bg-endurance/10',
  }
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium ${tones[tone]}`}
    >
      {children}
    </span>
  )
}

/** A multi-line input matching the Field styling. */
export function Textarea({
  className = '',
  ...props
}: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      {...props}
      className={[
        'w-full resize-y rounded-[var(--radius-data)] border border-line bg-canvas px-3 py-2 text-sm text-ink',
        'placeholder:text-ink-3 focus:border-endurance focus:outline-none disabled:opacity-60',
        className,
      ].join(' ')}
    />
  )
}