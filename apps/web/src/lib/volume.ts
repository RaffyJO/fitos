/**
 * Volume rules, mirrored on the client for the live preview only.
 *
 * The server recomputes every set on save and its numbers are authoritative
 * (docs/product-requirements.md §7.1). This module exists so the header total
 * updates while you type, not to be a second source of truth. Both sides are
 * tested against the same cases.
 */

import type { SetKind, UnitSystem } from './api'
import { parseDecimal, weightToKg } from './format'

export function isWorkingSet(kind: SetKind): boolean {
  return kind === 'working' || kind === 'drop' || kind === 'amrap'
}

export interface PreviewSet {
  kind: SetKind
  /** Weight as typed, in the user's display unit. */
  weight: string
  reps: string
}

export interface PreviewExercise {
  usesBodyweight: boolean
  sets: PreviewSet[]
}

export interface VolumePreview {
  volumeKg: number
  workingSets: number
}

export function previewVolume(
  exercises: PreviewExercise[],
  units: UnitSystem,
  bodyweightKg: number | null,
): VolumePreview {
  let volume = 0
  let workingSets = 0

  for (const exercise of exercises) {
    for (const set of exercise.sets) {
      if (!isWorkingSet(set.kind)) continue
      const reps = parseDecimal(set.reps) ?? 0
      if (reps <= 0) continue

      const typed = parseDecimal(set.weight) ?? 0
      const external = weightToKg(typed, units)
      const load = exercise.usesBodyweight ? (bodyweightKg ?? 0) + external : external
      if (load <= 0) {
        // A working set with no load and no bodyweight still counts as a set,
        // matching the server: sets are counted, volume is zero.
        workingSets++
        continue
      }
      workingSets++
      volume += load * reps
    }
  }

  return { volumeKg: Math.round(volume * 100) / 100, workingSets }
}
