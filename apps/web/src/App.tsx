import { Navigate, Route, Routes } from 'react-router-dom'
import { Shell } from './components/Shell'
import { LoginPage } from './features/auth/LoginPage'
import { RegisterPage } from './features/auth/RegisterPage'
import { useSession } from './features/auth/session'
import { DashboardPage } from './features/dashboard/DashboardPage'
import { CalendarPage } from './features/calendar/CalendarPage'
import { RoutinesPage } from './features/routines/RoutinesPage'
import { RoutineEditorPage } from './features/routines/RoutineEditorPage'
import { LibraryPage } from './features/library/LibraryPage'
import { HistoryPage } from './features/history/HistoryPage'
import { SessionPage } from './features/workouts/SessionPage'
import { ProgressionPage } from './features/progression/ProgressionPage'
import { BodyWeightPage } from './features/bodyweight/BodyWeightPage'
import { SettingsPage } from './features/settings/SettingsPage'
import { CoachPage } from './features/coach/CoachPage'
import { ReportsPage } from './features/coach/ReportsPage'
import { WorkoutSummaryPage } from './features/summary/WorkoutSummaryPage'

function Splash() {
  return (
    <div className="flex min-h-screen items-center justify-center">
      <span className="numeric text-xs uppercase tracking-[0.3em] text-ink-3">FitOS</span>
    </div>
  )
}

function ProtectedLayout() {
  const { user, settings, isLoading, signedOut, error } = useSession()

  if (isLoading) return <Splash />

  if (error) {
    return (
      <div className="mx-auto flex min-h-screen max-w-md flex-col justify-center gap-3 px-5">
        <h1 className="text-lg font-semibold">Cannot reach the server</h1>
        <p className="text-sm text-ink-3">{error.message}</p>
        <button
          className="w-fit rounded-[var(--radius-control)] border border-line px-4 py-2 text-sm"
          onClick={() => window.location.reload()}
        >
          Try again
        </button>
      </div>
    )
  }

  if (signedOut || !user || !settings) return <Navigate to="/login" replace />

  return (
    <Shell user={user}>
      <Routes>
        <Route index element={<DashboardPage />} />
        <Route path="calendar" element={<CalendarPage />} />
        <Route path="routines" element={<RoutinesPage />} />
        <Route path="routines/:id" element={<RoutineEditorPage />} />
        <Route path="library" element={<LibraryPage />} />
        <Route path="history" element={<HistoryPage />} />
        <Route path="sessions/:id" element={<SessionPage />} />
        <Route path="workouts/:id/summary" element={<WorkoutSummaryPage />} />
        <Route path="progress" element={<ProgressionPage />} />
        <Route path="bodyweight" element={<BodyWeightPage />} />
        <Route path="coach" element={<CoachPage />} />
        <Route path="reports" element={<ReportsPage />} />
        <Route path="settings" element={<SettingsPage settings={settings} />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Shell>
  )
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/register" element={<RegisterPage />} />
      <Route path="/*" element={<ProtectedLayout />} />
    </Routes>
  )
}
