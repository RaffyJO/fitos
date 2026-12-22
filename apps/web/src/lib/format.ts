/**
 * Units, dates and numbers.
 *
 * The API and the database are SI only (docs/architecture.md ADR-007). Every
 * conversion for display happens here and nowhere else.
 */

import type { UnitSystem } from './api'

export const KG_PER_LB = 0.45359237
const LB_PER_KG = 1 / KG_PER_LB

export function weightFromKg(kg: number, unit: UnitSystem): number {
  return unit === 'imperial' ? kg * LB_PER_KG : kg
}

export function weightToKg(value: number, unit: UnitSystem): number {
  return unit === 'imperial' ? value * KG_PER_LB : value
}

export function weightUnit(unit: UnitSystem): string {
  return unit === 'imperial' ? 'lb' : 'kg'
}

/** Rounds for display: one decimal below 100, none above, which is how plates read. */
function tidy(value: number): string {
  const rounded = value >= 100 ? Math.round(value) : Math.round(value * 10) / 10
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1)
}

export function formatWeight(kg: number | null | undefined, unit: UnitSystem): string {
  if (kg === null || kg === undefined) return '—'
  return `${tidy(weightFromKg(kg, unit))} ${weightUnit(unit)}`
}

export function formatWeightValue(kg: number | null | undefined, unit: UnitSystem): string {
  if (kg === null || kg === undefined) return ''
  return tidy(weightFromKg(kg, unit))
}

export function formatVolume(kg: number | null | undefined, unit: UnitSystem): string {
  if (kg === null || kg === undefined) return '—'
  const value = weightFromKg(kg, unit)
  return `${Math.round(value).toLocaleString('en-US')} ${weightUnit(unit)}`
}

export function formatNumber(value: number, digits = 0): string {
  return value.toLocaleString('en-US', {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  })
}

// ------------------------------------------------------------------ endurance

const METRES_PER_MILE = 1609.344

/** Kilometres or miles from metres, one decimal below 10 and whole above. */
export function formatDistance(metres: number | null | undefined, unit: UnitSystem): string {
  if (metres === null || metres === undefined) return '—'
  const value = unit === 'imperial' ? metres / METRES_PER_MILE : metres / 1000
  const rounded = value >= 10 ? Math.round(value) : Math.round(value * 10) / 10
  return `${Number.isInteger(rounded) ? rounded : rounded.toFixed(1)} ${unit === 'imperial' ? 'mi' : 'km'}`
}

export function distanceValue(metres: number | null | undefined, unit: UnitSystem): number | null {
  if (metres === null || metres === undefined) return null
  const value = unit === 'imperial' ? metres / METRES_PER_MILE : metres / 1000
  return Math.round(value * 10) / 10
}

export function distanceUnit(unit: UnitSystem): string {
  return unit === 'imperial' ? 'mi' : 'km'
}

/** "5:20 /km" from seconds per kilometre; null in, null out. */
export function formatPace(
  secondsPerKm: number | null | undefined,
  unit: UnitSystem,
  withUnit = true,
): string {
  if (secondsPerKm === null || secondsPerKm === undefined || secondsPerKm <= 0) return '—'
  const seconds = unit === 'imperial' ? secondsPerKm * (METRES_PER_MILE / 1000) : secondsPerKm
  const total = Math.round(seconds)
  const m = Math.floor(total / 60)
  const s = String(total % 60).padStart(2, '0')
  return withUnit ? `${m}:${s} /${distanceUnit(unit)}` : `${m}:${s}`
}

/** "7h 30m" from a decimal hour count. */
export function formatHours(hours: number | null | undefined): string {
  if (hours === null || hours === undefined || hours <= 0) return '—'
  const total = Math.round(hours * 60)
  const h = Math.floor(total / 60)
  const m = total % 60
  if (h === 0) return `${m}m`
  return m === 0 ? `${h}h` : `${h}h ${m}m`
}

export function parseDecimal(raw: string): number | null {
  const trimmed = raw.trim().replace(',', '.')
  if (trimmed === '') return null
  const value = Number(trimmed)
  return Number.isFinite(value) ? value : null
}

// ------------------------------------------------------------------ dates

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']

/** Parses an ISO date (YYYY-MM-DD) as a local calendar day, not UTC midnight. */
export function parseISODate(iso: string): Date {
  const [y, m, d] = iso.split('-').map(Number)
  return new Date(y ?? 1970, (m ?? 1) - 1, d ?? 1)
}

export function toISODate(date: Date): string {
  const y = date.getFullYear()
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export function todayISO(): string {
  return toISODate(new Date())
}

export function addDays(iso: string, days: number): string {
  const date = parseISODate(iso)
  date.setDate(date.getDate() + days)
  return toISODate(date)
}

export function formatDate(iso: string): string {
  const date = parseISODate(iso)
  return `${date.getDate()} ${MONTHS[date.getMonth()]} ${date.getFullYear()}`
}

export function formatDateShort(iso: string): string {
  const date = parseISODate(iso)
  return `${date.getDate()} ${MONTHS[date.getMonth()]}`
}

export function weekdayShort(iso: string): string {
  return WEEKDAYS[parseISODate(iso).getDay()] ?? ''
}

export function monthLabel(iso: string): string {
  const date = parseISODate(iso)
  return `${MONTHS[date.getMonth()]} ${date.getFullYear()}`
}

export function isSameMonth(iso: string, reference: string): boolean {
  return iso.slice(0, 7) === reference.slice(0, 7)
}

/** "Today", "Yesterday", "3 days ago", or a date. */
export function relativeDay(iso: string, today = todayISO()): string {
  if (iso === today) return 'Today'
  if (iso === addDays(today, -1)) return 'Yesterday'
  if (iso === addDays(today, 1)) return 'Tomorrow'

  const diff = Math.round(
    (parseISODate(iso).getTime() - parseISODate(today).getTime()) / 86_400_000,
  )
  if (diff < 0 && diff >= -6) return `${Math.abs(diff)} days ago`
  return formatDateShort(iso)
}

export function formatDuration(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || seconds <= 0) return '—'
  const m = Math.floor(seconds / 60)
  const s = Math.round(seconds % 60)
  if (m === 0) return `${s}s`
  return s === 0 ? `${m}m` : `${m}m ${s}s`
}

/**
 * formatClock renders a session length as a clock.
 *
 * MM:SS under an hour, HH:MM:SS above it, and hours keep counting past 24 rather
 * than wrapping at a day, because a long event should not read as 00:10:00. A
 * missing value is a dash: an unknown duration is not zero.
 */
export function formatClock(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds) || seconds < 0) {
    return '—'
  }
  const total = Math.floor(seconds)
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const secs = total % 60
  const pad = (value: number) => String(value).padStart(2, '0')
  return hours > 0 ? `${pad(hours)}:${pad(minutes)}:${pad(secs)}` : `${pad(minutes)}:${pad(secs)}`
}

/** "3 × 5" or "3 × 5–8" from planned targets. */
export function formatTargets(
  sets: number | null,
  repsMin: number | null,
  repsMax: number | null,
): string {
  const reps = repsMin === null ? (repsMax === null ? null : `${repsMax}`) : repsMin === repsMax || repsMax === null ? `${repsMin}` : `${repsMin}–${repsMax}`
  if (sets === null && reps === null) return ''
  if (sets === null) return `${reps} reps`
  if (reps === null) return `${sets} sets`
  return `${sets} × ${reps}`
}
