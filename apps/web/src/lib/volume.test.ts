import { describe, expect, it } from 'vitest'
import { previewVolume } from './volume'
import type { PreviewExercise } from './volume'

const set = (kind: 'working' | 'warmup' | 'drop' | 'amrap' | 'timed', weight: string, reps: string) => ({
  kind,
  weight,
  reps,
})

describe('previewVolume', () => {
  it('counts working sets and ignores warm-ups', () => {
    const exercises: PreviewExercise[] = [
      {
        usesBodyweight: false,
        sets: [set('warmup', '60', '8'), set('working', '100', '5'), set('working', '100', '5')],
      },
    ]

    expect(previewVolume(exercises, 'metric', null)).toEqual({ volumeKg: 1000, workingSets: 2 })
  })

  it('includes bodyweight for bodyweight exercises', () => {
    const exercises: PreviewExercise[] = [
      { usesBodyweight: true, sets: [set('working', '', '20')] },
    ]

    expect(previewVolume(exercises, 'metric', 80)).toEqual({ volumeKg: 1600, workingSets: 1 })
  })

  it('converts display pounds back to kilograms', () => {
    const exercises: PreviewExercise[] = [
      { usesBodyweight: false, sets: [set('working', '220.462', '5')] },
    ]

    const result = previewVolume(exercises, 'imperial', null)
    expect(result.volumeKg).toBeCloseTo(500, 1)
  })

  it('counts a timed set as nothing', () => {
    const exercises: PreviewExercise[] = [
      { usesBodyweight: false, sets: [set('timed', '0', '90')] },
    ]

    expect(previewVolume(exercises, 'metric', null)).toEqual({ volumeKg: 0, workingSets: 0 })
  })

  it('counts a working set with zero load as a set but no volume', () => {
    const exercises: PreviewExercise[] = [
      { usesBodyweight: false, sets: [set('working', '', '0')] },
    ]

    expect(previewVolume(exercises, 'metric', null)).toEqual({ volumeKg: 0, workingSets: 0 })
  })

  it('tolerates empty input', () => {
    expect(previewVolume([], 'metric', null)).toEqual({ volumeKg: 0, workingSets: 0 })
  })
})
