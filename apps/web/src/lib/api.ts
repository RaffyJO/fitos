/**
 * The only module that talks to the API.
 *
 * Responsibilities kept here, so pages never repeat them:
 *  - cookies are sent (`credentials: "include"`)
 *  - the CSRF token is echoed from the readable cookie on unsafe methods
 *  - RFC 9457 problem documents become a typed ApiError
 */

export type Role = 'owner' | 'member'
export type UserStatus = 'active' | 'disabled'
export type UnitSystem = 'metric' | 'imperial'

export interface User {
  id: string
  email: string
  display_name: string
  role: Role
  status: UserStatus
  created_at: string
}

export interface Settings {
  unit_system: UnitSystem
  timezone: string
  week_starts_on: number
  locale: string
  default_rest_seconds: number
  effort_scale: 'none' | 'rir' | 'rpe'
  sex_for_load_model: 'male' | 'female' | 'neutral' | null
  version: number
}

export interface Me {
  user: User
  settings: Settings
}

export interface PublicConfig {
  registration_mode: 'open' | 'invite' | 'closed'
  garmin_enabled: boolean
  ai_enabled: boolean
  version: string
}

export interface FieldIssue {
  field: string
  message: string
}

interface Problem {
  type: string
  title: string
  status: number
  detail?: string
  code?: string
  errors?: FieldIssue[]
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly issues: FieldIssue[]

  constructor(status: number, code: string, message: string, issues: FieldIssue[] = []) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.issues = issues
  }

  /** Field errors keyed by field name, for rendering next to inputs. */
  fieldErrors(): Record<string, string> {
    const out: Record<string, string> = {}
    for (const issue of this.issues) out[issue.field] = issue.message
    return out
  }

  isUnauthenticated(): boolean {
    return this.status === 401
  }
}

const CSRF_COOKIES = ['__Host-fitos_csrf', 'fitos_csrf']
const SAFE_METHODS = new Set(['GET', 'HEAD', 'OPTIONS'])

function readCookie(name: string): string | null {
  const prefix = `${name}=`
  for (const part of document.cookie.split(';')) {
    const trimmed = part.trim()
    if (trimmed.startsWith(prefix)) {
      return decodeURIComponent(trimmed.slice(prefix.length))
    }
  }
  return null
}

function csrfToken(): string | null {
  for (const name of CSRF_COOKIES) {
    const value = readCookie(name)
    if (value) return value
  }
  return null
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }

  if (body !== undefined) headers['Content-Type'] = 'application/json'

  if (!SAFE_METHODS.has(method)) {
    const token = csrfToken()
    if (token) headers['X-CSRF-Token'] = token
  }

  const response = await fetch(path, {
    method,
    headers,
    credentials: 'include',
    body: body === undefined ? undefined : JSON.stringify(body),
  })

  if (response.status === 204) return undefined as T

  const text = await response.text()
  let parsed: unknown = null
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = null
    }
  }

  if (!response.ok) {
    const problem = (parsed ?? {}) as Partial<Problem>
    throw new ApiError(
      response.status,
      problem.code ?? 'http_error',
      problem.detail ?? problem.title ?? `Request failed with status ${response.status}`,
      problem.errors ?? [],
    )
  }

  return parsed as T
}

// ------------------------------------------------------------------ types

export interface Exercise {
  id: string
  slug: string
  name: string
  category: string
  movement_pattern: string | null
  mechanic: string | null
  difficulty: string | null
  is_unilateral: boolean
  is_timed: boolean
  uses_bodyweight: boolean
  instructions_md: string
  source: string
  license: string
  primary_muscles: string[]
  secondary_muscles: string[]
  equipment: string[]
  is_custom: boolean
}

export interface RoutineExercise {
  id: string
  exercise_id: string
  exercise_name: string
  position: number
  superset_group: number | null
  rest_seconds: number | null
  target_sets: number | null
  target_reps_min: number | null
  target_reps_max: number | null
  target_weight_kg: number | null
  target_rpe: number | null
  notes: string | null
}

export interface RoutineDay {
  id: string
  position: number
  name: string
  is_deload: boolean
  exercises: RoutineExercise[]
}

export interface Routine {
  id: string
  name: string
  goal: string | null
  version_no: number
  day_count: number
  exercise_count: number
  updated_at: string
  days: RoutineDay[]
}

export interface RoutineExerciseInput {
  exercise_id: string
  superset_group?: number | null
  rest_seconds?: number | null
  target_sets?: number | null
  target_reps_min?: number | null
  target_reps_max?: number | null
  target_weight_kg?: number | null
  target_rpe?: number | null
  notes?: string | null
}

export interface RoutineDayInput {
  name: string
  is_deload?: boolean
  exercises: RoutineExerciseInput[]
}

export interface RoutineInput {
  name: string
  goal?: string | null
  days: RoutineDayInput[]
}

export type SetKind = 'warmup' | 'working' | 'drop' | 'amrap' | 'timed'

export interface WorkoutSet {
  id: string
  position: number
  kind: SetKind
  weight_kg: number | null
  added_load_kg: number | null
  reps: number | null
  reps_per_side: boolean
  duration_s: number | null
  distance_m: number | null
  rir: number | null
  rpe: number | null
  is_completed: boolean
  e1rm_kg: number | null
  volume_kg: number | null
}

export interface PreviousPerformance {
  date: string
  sets: WorkoutSet[]
}

export interface WorkoutExercise {
  id: string
  exercise_id: string
  exercise_name: string
  uses_bodyweight: boolean
  is_timed: boolean
  position: number
  rest_seconds: number | null
  target_sets: number | null
  target_reps_min: number | null
  target_reps_max: number | null
  target_weight_kg: number | null
  notes: string | null
  sets: WorkoutSet[]
  previous: PreviousPerformance | null
}

export type WorkoutStatus = 'planned' | 'in_progress' | 'paused' | 'completed' | 'skipped' | 'discarded'

export interface Workout {
  id: string
  name: string
  local_date: string
  status: WorkoutStatus
  started_at: string | null
  ended_at: string | null
  routine_id: string | null
  routine_name: string | null
  routine_day_position: number | null
  notes: string | null
  session_rpe: number | null
  bodyweight_kg: number | null
  volume_kg: number
  working_sets: number
  version: number
  created_at: string
  updated_at: string
  exercises: WorkoutExercise[]

  /** Timer projection: server timestamp plus accumulated active seconds. */
  paused_at: string | null
  duration_seconds: number | null
  elapsed_seconds: number
  server_now: string
  accumulated_active_seconds: number
}

export interface WorkoutSummary {
  id: string
  name: string
  local_date: string
  status: WorkoutStatus
  started_at: string | null
  ended_at: string | null
  routine_id: string | null
  routine_name: string | null
  volume_kg: number
  working_sets: number
  exercise_count: number
  version: number
  duration_seconds: number | null
  elapsed_seconds: number
  server_now: string
}

export interface MuscleVolume {
  muscle: string
  sets: number
  volume_kg: number
  share: number
}

export interface WorkoutStats {
  workout_id: string
  name: string
  local_date: string
  status: WorkoutStatus
  started_at: string | null
  ended_at: string | null
  duration_seconds: number | null
  exercise_count: number
  set_count: number
  working_sets: number
  rep_count: number
  volume_kg: number
  muscles: MuscleVolume[]
}

export interface MonthlyStats {
  month: string
  workouts: number
  active_days: number
  duration_seconds: number
  volume_kg: number
  working_sets: number
  days: string[]
  top_muscles: MuscleVolume[]
}

export interface SetInput {
  kind: SetKind
  weight_kg?: number | null
  added_load_kg?: number | null
  reps?: number | null
  reps_per_side?: boolean
  duration_s?: number | null
  distance_m?: number | null
  rir?: number | null
  rpe?: number | null
  is_completed: boolean
}

export interface ExerciseInput {
  exercise_id: string
  rest_seconds?: number | null
  notes?: string | null
  sets: SetInput[]
}

export interface WorkoutInput {
  version: number
  name: string
  local_date: string
  status: WorkoutStatus
  started_at?: string | null
  ended_at?: string | null
  session_rpe?: number | null
  notes?: string | null
  bodyweight_kg?: number | null
  exercises: ExerciseInput[]
}

export interface ScheduleEntry {
  weekday?: number
  position?: number
  routine_id: string
  day_position: number
}

export interface Schedule {
  mode: 'weekly' | 'rotation'
  week: ScheduleEntry[]
  rotation: ScheduleEntry[]
}

export interface PlanRef {
  routine_id: string
  day_position: number
  routine_name: string
  day_name: string
}

export interface WorkoutRef {
  id: string
  name: string
  status: string
  volume_kg: number
  working_sets: number
}

export type CalendarKind = 'completed' | 'in_progress' | 'planned' | 'missed' | 'rest' | 'run'

export interface CalendarDay {
  date: string
  kind: CalendarKind
  /** Set on a running day, e.g. an easy run. Empty for routine and rest days. */
  label: string
  planned: PlanRef | null
  workouts: WorkoutRef[]
}

export interface BodyWeightEntry {
  id: string
  measured_on: string
  weight_kg: number
  note: string | null
  source: 'manual' | 'garmin'
  version: number
}

export interface ExerciseRecord {
  exercise_id: string
  exercise_name: string
  e1rm_kg: number
  achieved_on: string
  previous_e1rm_kg: number | null
  previous_on: string | null
}

export interface ProgressionPoint {
  date: string
  best_e1rm_kg: number | null
  volume_kg: number
  sets: number
  top_weight_kg: number | null
  top_reps: number | null
}

export interface WeekPoint {
  week_start: string
  sessions: number
  volume_kg: number
  sets: number
}

export interface Overview {
  week_start: string
  sessions_this_week: number
  volume_this_week: number
  sets_this_week: number
  total_sessions: number
  last_workout_on: string | null
  latest_weight_kg: number | null
  weight_change_kg: number | null
  top_records: ExerciseRecord[]
  weekly: WeekPoint[]
}

/** Where a figure came from. Locally estimated values are never labelled `garmin`. */
export type MetricSource = 'garmin' | 'local' | 'calculated' | 'mixed'

export interface AnalyticsPeriod {
  kind: 'week' | 'month'
  start: string
  end: string
  /** True when the window is not fully elapsed; compare using days_covered. */
  partial: boolean
  days_covered: number
  days_total: number
  running_distance_m: number
  running_duration_s: number
  running_sessions: number
  running_elevation_m: number
  running_pace_s_per_km: number | null
  running_avg_hr: number | null
  running_hr_sessions: number
  strength_volume_kg: number
  strength_sets: number
  strength_sessions: number
  active_days: number
  sleep_hours_avg: number | null
  sleep_nights: number
  hrv_avg: number | null
  hrv_nights: number
  weight_kg_avg: number | null
  weight_entries: number
}

export interface AnalyticsSnapshot {
  timezone: string
  today: string
  week_starts_on: number
  current_week: AnalyticsPeriod
  current_month: AnalyticsPeriod
  weeks: AnalyticsPeriod[]
  months: AnalyticsPeriod[]
  sources: Record<string, MetricSource>
}

export interface GarminConnection {
  id: string
  provider: string
  key_id: string
  key_last4: string
  status: 'connected' | 'needs_rekey' | 'error' | 'disconnected'
  last_error: string | null
  last_synced_at: string | null
  activities_synced_at: string | null
  health_synced_through: string | null
  token_expires_at: string | null
  created_at: string
  updated_at: string
}

export interface GarminSyncRun {
  id: string
  kind: 'incremental' | 'backfill'
  status: 'running' | 'succeeded' | 'partial' | 'failed' | 'skipped'
  started_at: string
  finished_at: string | null
  stats: Record<string, unknown>
  error_code: string | null
  error_detail: string | null
}

export interface GarminOverview {
  enabled: boolean
  allowed: boolean
  reason?: string
  connection: GarminConnection | null
  runs: GarminSyncRun[]
}

// ------------------------------------------------------------------ AI

export type AIProviderKind =
  | 'openai'
  | 'anthropic'
  | 'google'
  | 'openrouter'
  | 'opencode'
  | 'custom'

export type AIStatus = 'unverified' | 'ok' | 'needs_key' | 'error'

export interface AICapabilities {
  tool_calling: boolean
  structured_output: boolean
  streaming: boolean
  max_context_tokens?: number
  max_output_tokens?: number
}

export interface AISettings {
  provider: AIProviderKind
  base_url: string
  model: string
  key_id: string
  key_last4: string
  max_output_tokens: number
  request_timeout_ms: number
  temperature: number
  capabilities: AICapabilities
  status: AIStatus
  last_error: string | null
  last_checked_at: string | null
}

export interface AIPreset {
  kind: AIProviderKind
  label: string
  base_url: string
  example_model: string
  docs_hint: string
}

export interface AIOverview {
  enabled: boolean
  configured: boolean
  settings: AISettings | null
  tokens_used_today: number
  daily_token_budget: number
  requires_tool_calling: boolean
  presets: AIPreset[]
}

export interface AICitation {
  tool: string
  arguments: Record<string, unknown>
  row_count: number
  range?: string
  proposal_id?: string
  error?: string
}

export interface AIMessage {
  id: string
  conversation_id: string
  role: 'user' | 'assistant'
  content: string
  citations: AICitation[] | null
  provider: string | null
  model: string | null
  input_tokens: number | null
  output_tokens: number | null
  created_at: string
}

export interface AIConversation {
  id: string
  title: string
  message_count: number
  created_at: string
  updated_at: string
}

export interface PlanExercise {
  exercise_id: string
  exercise_name: string
  sets: number
  reps_min: number
  reps_max: number
  weight_kg?: number
  rest_seconds?: number
  notes?: string
}

export interface PlanDay {
  name: string
  exercises: PlanExercise[]
}

export interface PlanRun {
  weekday: string
  kind: string
  distance_km?: number
  duration_min?: number
  note?: string
}

export interface PlanDraft {
  name: string
  goal?: string
  rationale: string
  days: PlanDay[]
  runs?: PlanRun[]
}

export interface AIPlanProposal {
  id: string
  conversation_id: string | null
  status: 'draft' | 'approved' | 'discarded'
  rationale: string
  plan: PlanDraft
  routine_id: string | null
  created_at: string
  decided_at: string | null
}

export interface AIChatUsage {
  input_tokens: number
  output_tokens: number
}

export interface AIChatResult {
  conversation_id: string
  message: AIMessage
  proposals: AIPlanProposal[] | null
  usage: AIChatUsage
  provider: string
  model: string
}

export interface AIReportDisplay {
  running_distance_km: number
  running_duration_minutes: number
  running_pace_s_per_km?: number
  strength_volume_kg: number
  sleep_hours_avg?: number
  hrv_avg?: number
  weight_kg_avg?: number
}

export interface AIReportMetrics {
  period_kind: 'week' | 'month'
  period_start: string
  period_end: string
  timezone: string
  display: AIReportDisplay
  missing_data: string[]
  goals: Goal[]
}

export interface AIReport {
  id: string
  period_kind: 'week' | 'month'
  period_start: string
  period_end: string
  status: 'succeeded' | 'failed'
  metrics: AIReportMetrics
  narrative: string | null
  narrative_source: 'model' | 'template' | null
  provider: string | null
  model: string | null
  error_code: string | null
  created_at: string
}

export type GoalKind = 'strength' | 'endurance' | 'bodyweight' | 'consistency' | 'recovery'

export interface Goal {
  id: string
  kind: GoalKind
  title: string
  target_value: number | null
  target_unit: string | null
  target_date: string | null
  notes: string | null
  status: 'active' | 'achieved' | 'dropped'
  created_at: string
}

export interface AIConfigInput {
  provider: AIProviderKind
  base_url: string
  model: string
  api_key?: string
  max_output_tokens?: number
  request_timeout_ms?: number
  temperature?: number
}

export interface GoalInput {
  kind: GoalKind
  title: string
  target_value?: number
  target_unit?: string
  target_date?: string
  notes?: string
}

export interface APIToken {
  id: string
  name: string
  token_last4: string
  scopes: ('read' | 'write')[]
  created_at: string
  last_used_at: string | null
  expires_at: string | null
  revoked_at: string | null
}

export interface APITokenInput {
  name: string
  scopes?: ('read' | 'write')[]
  expires_in_days?: number
}

// ------------------------------------------------------------------ endpoints

export interface RegisterInput {
  email: string
  display_name: string
  password: string
  invite_code?: string
}

export interface SettingsPatch {
  unit_system?: UnitSystem
  timezone?: string
  week_starts_on?: number
  locale?: string
  default_rest_seconds?: number
  effort_scale?: Settings['effort_scale']
  sex_for_load_model?: Settings['sex_for_load_model'] | ''
  version: number
}

function query(params: Record<string, string | number | undefined>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') search.set(key, String(value))
  }
  const encoded = search.toString()
  return encoded ? `?${encoded}` : ''
}

export const api = {
  publicConfig: () => request<PublicConfig>('GET', '/api/v1/config'),
  me: () => request<Me>('GET', '/api/v1/auth/me'),
  login: (email: string, password: string) =>
    request<{ user: User }>('POST', '/api/v1/auth/login', { email, password }),
  register: (input: RegisterInput) => request<{ user: User }>('POST', '/api/v1/auth/register', input),
  logout: () => request<void>('POST', '/api/v1/auth/logout'),
  logoutAll: () => request<void>('POST', '/api/v1/auth/logout-all'),
  updateSettings: (patch: SettingsPatch) => request<Settings>('PATCH', '/api/v1/me/settings', patch),

  exercises: (q = '', limit = 100) =>
    request<{ exercises: Exercise[]; count: number }>('GET', `/api/v1/exercises${query({ q, limit })}`),
  exercise: (id: string) => request<Exercise>('GET', `/api/v1/exercises/${id}`),

  routines: () => request<{ routines: Routine[] }>('GET', '/api/v1/routines'),
  routine: (id: string) => request<Routine>('GET', `/api/v1/routines/${id}`),
  createRoutine: (input: RoutineInput) => request<Routine>('POST', '/api/v1/routines', input),
  updateRoutine: (id: string, input: RoutineInput) =>
    request<Routine>('PUT', `/api/v1/routines/${id}`, input),
  deleteRoutine: (id: string) => request<void>('DELETE', `/api/v1/routines/${id}`),

  schedule: () => request<Schedule>('GET', '/api/v1/schedule'),
  saveSchedule: (input: Schedule) => request<Schedule>('PUT', '/api/v1/schedule', input),
  calendar: (from?: string, to?: string) =>
    request<{ today: string; from: string; to: string; days: CalendarDay[] }>(
      'GET',
      `/api/v1/calendar${query({ from, to })}`,
    ),
  setCalendarDay: (
    date: string,
    body: { kind: 'workout' | 'rest' | 'run'; routine_id?: string; day_position?: number; label?: string },
  ) => request<void>('PUT', `/api/v1/calendar/${date}`, body),
  clearCalendarDay: (date: string) => request<void>('DELETE', `/api/v1/calendar/${date}`),

  workouts: (params: { from?: string; to?: string; limit?: number } = {}) =>
    request<{ workouts: WorkoutSummary[]; count: number }>('GET', `/api/v1/workouts${query(params)}`),
  workout: (id: string) => request<Workout>('GET', `/api/v1/workouts/${id}`),
  startWorkout: (body: {
    name?: string
    local_date?: string
    routine_id?: string
    routine_day_position?: number
    bodyweight_kg?: number
  }) => request<Workout>('POST', '/api/v1/workouts', body),
  saveWorkout: (id: string, input: WorkoutInput) =>
    request<Workout>('PUT', `/api/v1/workouts/${id}`, input),
  deleteWorkout: (id: string) => request<void>('DELETE', `/api/v1/workouts/${id}`),

  activeWorkout: () => request<{ workout: Workout | null }>('GET', '/api/v1/workouts/active'),
  pauseWorkout: (id: string) => request<Workout>('POST', `/api/v1/workouts/${id}/pause`),
  resumeWorkout: (id: string) => request<Workout>('POST', `/api/v1/workouts/${id}/resume`),
  finishWorkout: (id: string) => request<Workout>('POST', `/api/v1/workouts/${id}/finish`),
  discardWorkout: (id: string) => request<Workout>('POST', `/api/v1/workouts/${id}/discard`),
  workoutSummary: (id: string) =>
    request<{ summary: WorkoutStats; records: ExerciseRecord[] }>(
      'GET',
      `/api/v1/workouts/${id}/summary`,
    ),
  monthlyStats: (month?: string) =>
    request<MonthlyStats>('GET', `/api/v1/workouts/stats/monthly${query({ month })}`),

  bodyweight: (params: { from?: string; to?: string } = {}) =>
    request<{ entries: BodyWeightEntry[]; count: number }>(
      'GET',
      `/api/v1/bodyweight${query(params)}`,
    ),
  saveBodyWeight: (body: { measured_on?: string; weight_kg: number; note?: string }) =>
    request<BodyWeightEntry>('POST', '/api/v1/bodyweight', body),
  deleteBodyWeight: (id: string) => request<void>('DELETE', `/api/v1/bodyweight/${id}`),

  overview: () => request<Overview>('GET', '/api/v1/stats/overview'),
  records: () => request<{ records: ExerciseRecord[] }>('GET', '/api/v1/stats/records'),
  progression: (exerciseID: string, params: { from?: string; to?: string } = {}) =>
    request<{ exercise_id: string; points: ProgressionPoint[] }>(
      'GET',
      `/api/v1/stats/progression${query({ exercise_id: exerciseID, ...params })}`,
    ),
  consistency: (weeks = 12) =>
    request<{ weeks: WeekPoint[] }>('GET', `/api/v1/stats/consistency${query({ weeks })}`),
  analytics: (params: { weeks?: number; months?: number } = {}) =>
    request<AnalyticsSnapshot>('GET', `/api/v1/stats/analytics${query(params)}`),

  garmin: () => request<GarminOverview>('GET', '/api/v1/garmin'),
  garminConnect: (apiKey: string) =>
    request<GarminConnection>('PUT', '/api/v1/garmin/key', { api_key: apiKey }),
  garminDisconnect: () => request<void>('DELETE', '/api/v1/garmin'),
  garminSync: () => request<{ job_id: string; status: string }>('POST', '/api/v1/garmin/sync'),
  garminBackfill: (days: number) =>
    request<{ job_id: string; status: string; days: number }>('POST', '/api/v1/garmin/backfill', {
      days,
    }),

  ai: () => request<AIOverview>('GET', '/api/v1/ai'),
  aiConfigure: (input: AIConfigInput) => request<AISettings>('PUT', '/api/v1/ai/provider', input),
  aiRecheck: () => request<AISettings>('POST', '/api/v1/ai/provider/check'),
  aiDisconnect: () => request<void>('DELETE', '/api/v1/ai/provider'),

  aiConversations: () =>
    request<{ conversations: AIConversation[]; count: number }>('GET', '/api/v1/ai/conversations'),
  aiStartConversation: (message: string) =>
    request<AIChatResult>('POST', '/api/v1/ai/conversations', { message }),
  aiMessages: (id: string) =>
    request<{ messages: AIMessage[]; count: number }>(
      'GET',
      `/api/v1/ai/conversations/${id}/messages`,
    ),
  aiSendMessage: (id: string, message: string) =>
    request<AIChatResult>('POST', `/api/v1/ai/conversations/${id}/messages`, { message }),
  aiDeleteConversation: (id: string) =>
    request<void>('DELETE', `/api/v1/ai/conversations/${id}`),

  aiReports: () => request<{ reports: AIReport[]; count: number }>('GET', '/api/v1/ai/reports'),
  aiReport: (id: string) => request<AIReport>('GET', `/api/v1/ai/reports/${id}`),
  aiGenerateReport: (period: 'week' | 'month') =>
    request<AIReport>('POST', '/api/v1/ai/reports', { period }),

  aiProposals: (status?: 'draft' | 'approved' | 'discarded') =>
    request<{ proposals: AIPlanProposal[]; count: number }>(
      'GET',
      `/api/v1/ai/proposals${query({ status })}`,
    ),
  aiApproveProposal: (id: string) =>
    request<{ proposal: AIPlanProposal; routine: Routine }>(
      'POST',
      `/api/v1/ai/proposals/${id}/approve`,
    ),
  aiDiscardProposal: (id: string) =>
    request<AIPlanProposal>('POST', `/api/v1/ai/proposals/${id}/discard`),

  goals: () => request<{ goals: Goal[]; count: number }>('GET', '/api/v1/goals'),
  createGoal: (input: GoalInput) => request<Goal>('POST', '/api/v1/goals', input),
  deleteGoal: (id: string) => request<void>('DELETE', `/api/v1/goals/${id}`),

  tokens: () => request<{ tokens: APIToken[]; count: number }>('GET', '/api/v1/tokens'),
  createToken: (input: APITokenInput) =>
    request<APIToken & { token: string }>('POST', '/api/v1/tokens', input),
  revokeToken: (id: string) => request<void>('DELETE', `/api/v1/tokens/${id}`),
}
