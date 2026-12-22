import type { ReactNode } from 'react'

/**
 * The unauthenticated shell. Deliberately quiet: one column, one accent, no
 * illustration (PRD §6.2 — the product's personality is precision).
 */
export function AuthLayout({
  title,
  subtitle,
  children,
  footer,
}: {
  title: string
  subtitle: string
  children: ReactNode
  footer?: ReactNode
}) {
  return (
    <main className="mx-auto flex min-h-screen w-full max-w-md flex-col justify-center gap-8 px-5 py-12">
      <header className="flex flex-col gap-2">
        <span className="numeric text-xs uppercase tracking-[0.3em] text-ink-3">FitOS</span>
        <h1 className="text-2xl font-semibold text-ink">{title}</h1>
        <p className="text-sm text-ink-3">{subtitle}</p>
      </header>

      <div className="rounded-[var(--radius-data)] border border-line bg-panel p-6">{children}</div>

      {footer}

      <p className="text-center text-[11px] leading-relaxed text-ink-3">
        Self-hosted. No analytics, no third-party scripts. Your account, your data.
      </p>
    </main>
  )
}
