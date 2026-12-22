import type { ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../lib/api'
import type { User } from '../lib/api'
import { formatClock } from '../lib/format'
import { useSessionClock } from '../features/workouts/WorkoutSessionTimer'

interface NavItem {
  to: string
  label: string
  icon: ReactNode
  end?: boolean
}

const stroke = {
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.6,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
}

const NAV: NavItem[] = [
  {
    to: '/',
    label: 'Dashboard',
    end: true,
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <rect x="3" y="3" width="7" height="7" rx="1.5" {...stroke} />
        <rect x="14" y="3" width="7" height="7" rx="1.5" {...stroke} />
        <rect x="3" y="14" width="7" height="7" rx="1.5" {...stroke} />
        <rect x="14" y="14" width="7" height="7" rx="1.5" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/calendar',
    label: 'Calendar',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <rect x="3" y="5" width="18" height="16" rx="2" {...stroke} />
        <path d="M3 10h18M8 3v4M16 3v4" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/routines',
    label: 'Routines',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M4 7h16M4 12h16M4 17h10" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/library',
    label: 'Library',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v15H6.5A2.5 2.5 0 0 0 4 20.5z" {...stroke} />
        <path d="M4 20.5A2.5 2.5 0 0 1 6.5 18H20v3H6.5A2.5 2.5 0 0 1 4 20.5z" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/history',
    label: 'History',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <circle cx="12" cy="12" r="9" {...stroke} />
        <path d="M12 7v5l3.5 2" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/progress',
    label: 'Progress',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M3 17l5-5 4 3 5-7 4 4" {...stroke} />
        <path d="M3 21h18" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/bodyweight',
    label: 'Body',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <rect x="3" y="4" width="18" height="16" rx="3" {...stroke} />
        <path d="M8 11a4 4 0 0 1 8 0" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/coach',
    label: 'Coach',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M4 6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H9l-5 4z" {...stroke} />
        <path d="M8 9h8M8 13h5" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/reports',
    label: 'Reports',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M6 3h9l4 4v14H6z" {...stroke} />
        <path d="M14 3v5h5M9 13h6M9 17h6" {...stroke} />
      </svg>
    ),
  },
  {
    to: '/settings',
    label: 'Settings',
    icon: (
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M4 7h9M17 7h3M4 17h3M11 17h9" {...stroke} />
        <circle cx="15" cy="7" r="2.2" {...stroke} />
        <circle cx="9" cy="17" r="2.2" {...stroke} />
      </svg>
    ),
  },
]

export function Shell({ user, children }: { user: User; children?: ReactNode }) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()

  const logout = useMutation({
    mutationFn: () => api.logout(),
    onSuccess: () => {
      queryClient.clear()
      navigate('/login', { replace: true })
    },
  })

  const initials = user.display_name
    .split(/\s+/)
    .slice(0, 2)
    .map((part: string) => part[0]?.toUpperCase() ?? '')
    .join('')

  return (
    <div className="min-h-screen md:grid md:grid-cols-[232px_1fr]">
      {/* Desktop rail */}
      <aside className="sticky top-0 hidden h-screen flex-col justify-between border-r border-line bg-panel px-3 py-5 md:flex">
        <div className="flex flex-col gap-6">
          <NavLink to="/" className="px-3">
            <span className="numeric text-[11px] uppercase tracking-[0.32em] text-ink-3">FitOS</span>
            <span className="mt-1 block text-sm font-semibold text-ink">{user.display_name}</span>
          </NavLink>

          <nav aria-label="Main">
            <ul className="flex flex-col gap-0.5">
              {NAV.map((item) => (
                <li key={item.to}>
                  <NavLink
                    to={item.to}
                    end={item.end}
                    className={({ isActive }) =>
                      `flex items-center gap-2.5 rounded-[var(--radius-control)] px-3 py-2 text-sm transition-colors ${
                        isActive
                          ? 'bg-raised text-ink'
                          : 'text-ink-2 hover:bg-raised/60 hover:text-ink'
                      }`
                    }
                  >
                    {item.icon}
                    {item.label}
                  </NavLink>
                </li>
              ))}
            </ul>
          </nav>
        </div>

        <div className="flex flex-col gap-2 px-3">
          <div className="flex items-center gap-2">
            <span
              aria-hidden="true"
              className="numeric flex h-8 w-8 items-center justify-center rounded-full border border-line text-[11px] text-ink-2"
            >
              {initials || '?'}
            </span>
            <div className="min-w-0">
              <p className="truncate text-xs text-ink-2">{user.email}</p>
              <p className="text-[11px] text-ink-3">{user.role === 'owner' ? 'Owner' : 'Member'}</p>
            </div>
          </div>
          <button
            type="button"
            onClick={() => logout.mutate()}
            disabled={logout.isPending}
            className="rounded-[var(--radius-control)] border border-line px-3 py-1.5 text-xs text-ink-2 hover:text-ink"
          >
            {logout.isPending ? 'Signing out…' : 'Sign out'}
          </button>
        </div>
      </aside>

      <div className="flex min-h-screen flex-col">
        {/* Mobile header + nav */}
        <header className="sticky top-0 z-30 border-b border-line bg-canvas/95 backdrop-blur md:hidden">
          <div className="flex items-center justify-between px-4 py-3">
            <span className="numeric text-[11px] uppercase tracking-[0.3em] text-ink-3">FitOS</span>
            <button
              type="button"
              onClick={() => logout.mutate()}
              className="text-xs text-ink-3 hover:text-ink"
            >
              Sign out
            </button>
          </div>
          <nav aria-label="Main" className="overflow-x-auto pb-2">
            <ul className="flex gap-1 px-2">
              {NAV.map((item) => (
                <li key={item.to}>
                  <NavLink
                    to={item.to}
                    end={item.end}
                    className={({ isActive }) =>
                      `flex items-center gap-1.5 whitespace-nowrap rounded-full px-3 py-1.5 text-xs ${
                        isActive ? 'bg-raised text-ink' : 'text-ink-3'
                      }`
                    }
                  >
                    {item.icon}
                    {item.label}
                  </NavLink>
                </li>
              ))}
            </ul>
          </nav>
        </header>

        <main className="flex-1 px-4 py-6 sm:px-6 lg:px-8">
          <ActiveWorkoutBanner />
          <div className="mx-auto w-full max-w-5xl">{children ?? <Outlet />}</div>
        </main>
      </div>
    </div>
  )
}

/**
 * A live session follows the athlete across pages. It reads the server on mount
 * and ticks locally, so it reappears after a reload or a fresh login.
 */
function ActiveWorkoutBanner() {
  const location = useLocation()
  const active = useQuery({
    queryKey: ['active-workout'],
    queryFn: api.activeWorkout,
    // The session page shows its own, larger timer.
    enabled: !location.pathname.startsWith('/sessions/'),
    refetchInterval: 60_000,
  })

  const workout = active.data?.workout
  const elapsed = useSessionClock(workout ?? undefined)
  if (!workout) return null

  return (
    <div className="mx-auto mb-4 flex w-full max-w-5xl flex-wrap items-center justify-between gap-3 rounded-[var(--radius-data)] border border-warn/40 bg-warn/10 px-4 py-2.5">
      <div className="flex items-center gap-3">
        <span className="inline-block h-1.5 w-1.5 animate-pulse rounded-full bg-warn" />
        <span className="text-xs font-medium text-ink">
          Workout in progress — <span className="numeric">{formatClock(elapsed)}</span>
        </span>
        <span className="text-[11px] text-ink-3">{workout.name}</span>
      </div>
      <Link
        to={`/sessions/${workout.id}`}
        className="rounded-[var(--radius-control)] border border-warn/50 px-3 py-1.5 text-xs font-medium text-ink hover:bg-warn/10"
      >
        {workout.status === 'paused' ? 'Resume workout' : 'Continue workout'}
      </Link>
    </div>
  )
}

export function PageHeader({
  eyebrow,
  title,
  actions,
  subtitle,
}: {
  eyebrow?: string
  title: string
  subtitle?: string
  actions?: ReactNode
}) {
  return (
    <header className="mb-6 flex flex-wrap items-end justify-between gap-3 border-b border-line pb-4">
      <div className="min-w-0">
        {eyebrow ? (
          <p className="numeric text-[11px] uppercase tracking-[0.28em] text-ink-3">{eyebrow}</p>
        ) : null}
        <h1 className="mt-1 text-xl font-semibold text-ink sm:text-2xl">{title}</h1>
        {subtitle ? <p className="mt-1 text-sm text-ink-3">{subtitle}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </header>
  )
}
