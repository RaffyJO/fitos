import { describe, expect, it } from 'vitest'
import {
  addDays,
  distanceValue,
  formatDistance,
  formatHours,
  formatPace,
  formatTargets,
  formatWeight,
  formatVolume,
  parseDecimal,
  relativeDay,
  weightFromKg,
  weightToKg,
} from './format'

describe('weight conversion', () => {
  it('is identity in metric', () => {
    expect(weightFromKg(100, 'metric')).toBe(100)
    expect(weightToKg(100, 'metric')).toBe(100)
  })

  it('converts kg to lb and back without drift', () => {
    const lb = weightFromKg(100, 'imperial')
    expect(lb).toBeCloseTo(220.462, 2)
    expect(weightToKg(lb, 'imperial')).toBeCloseTo(100, 6)
  })

  it('formats with the right unit and precision', () => {
    expect(formatWeight(100, 'metric')).toBe('100 kg')
    expect(formatWeight(80.5, 'metric')).toBe('80.5 kg')
    expect(formatWeight(null, 'metric')).toBe('—')
    // 220.462 lb rounds to a whole number above 100.
    expect(formatWeight(100, 'imperial')).toBe('220 lb')
  })

  it('formats volume with thousands separators', () => {
    expect(formatVolume(1400, 'metric')).toBe('1,400 kg')
    expect(formatVolume(0, 'metric')).toBe('0 kg')
  })
})

describe('date helpers', () => {
  it('adds days across a month boundary', () => {
    expect(addDays('2026-10-31', 1)).toBe('2026-11-01')
    expect(addDays('2026-03-01', -1)).toBe('2026-02-28')
  })

  it('describes near dates relatively', () => {
    expect(relativeDay('2026-10-27', '2026-10-27')).toBe('Today')
    expect(relativeDay('2026-10-26', '2026-10-27')).toBe('Yesterday')
    expect(relativeDay('2026-10-24', '2026-10-27')).toBe('3 days ago')
    expect(relativeDay('2026-08-01', '2026-10-27')).toBe('1 Aug')
  })
})

describe('endurance formatting', () => {
  it('formats distance in the athlete unit, one decimal below ten', () => {
    expect(formatDistance(15000, 'metric')).toBe('15 km')
    expect(formatDistance(5400, 'metric')).toBe('5.4 km')
    expect(formatDistance(1609.344, 'imperial')).toBe('1 mi')
    // Zero distance is measured, not missing: a week with no run reads "0 km".
    expect(formatDistance(0, 'metric')).toBe('0 km')
    expect(formatDistance(null, 'metric')).toBe('—')
  })

  it('exposes chart values in display units', () => {
    expect(distanceValue(15000, 'metric')).toBe(15)
    expect(distanceValue(1609.344, 'imperial')).toBe(1)
    expect(distanceValue(null, 'metric')).toBeNull()
  })

  it('formats pace from seconds per kilometre, converting per mile', () => {
    expect(formatPace(320, 'metric')).toBe('5:20 /km')
    expect(formatPace(65, 'metric')).toBe('1:05 /km')
    expect(formatPace(320, 'imperial')).toBe('8:35 /mi')
    expect(formatPace(null, 'metric')).toBe('—')
    expect(formatPace(300, 'metric', false)).toBe('5:00')
  })

  it('formats hour fractions as durations without rounding seconds', () => {
    expect(formatHours(7.5)).toBe('7h 30m')
    expect(formatHours(7)).toBe('7h')
    expect(formatHours(0.5)).toBe('30m')
    expect(formatHours(null)).toBe('—')
  })
})

describe('parsing and formatting helpers', () => {
  it('parses decimal input with a comma', () => {
    expect(parseDecimal('82,5')).toBe(82.5)
    expect(parseDecimal('')).toBeNull()
    expect(parseDecimal('abc')).toBeNull()
  })

  it('formats targets', () => {
    expect(formatTargets(3, 5, 5)).toBe('3 × 5')
    expect(formatTargets(4, 5, 8)).toBe('4 × 5–8')
    expect(formatTargets(null, 10, null)).toBe('10 reps')
    expect(formatTargets(3, null, null)).toBe('3 sets')
    expect(formatTargets(null, null, null)).toBe('')
  })
})
