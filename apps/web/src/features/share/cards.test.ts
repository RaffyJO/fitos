import { describe, expect, it } from 'vitest'
import { clockText, ratioSize, volumeComparison, wrapLines } from './cards'

describe('share card data', () => {
  it('formats a duration as a clock, past 24 hours', () => {
    expect(clockText(null)).toBe('—')
    expect(clockText(0)).toBe('00:00')
    expect(clockText(59)).toBe('00:59')
    expect(clockText(125)).toBe('02:05')
    expect(clockText(3725)).toBe('01:02:05')
    // A 30 hour event must not wrap to 06:00:00.
    expect(clockText(108_000)).toBe('30:00:00')
  })

  it('uses the export size for each ratio', () => {
    expect(ratioSize('story')).toEqual({ width: 1080, height: 1920 })
    expect(ratioSize('square')).toEqual({ width: 1080, height: 1080 })
    expect(ratioSize('landscape')).toEqual({ width: 1200, height: 630 })
  })

  it('picks a milestone comparison at or below the volume', () => {
    expect(volumeComparison(50)).toBeNull()
    expect(volumeComparison(120)).toBeNull()
    expect(volumeComparison(150)).toBe('a grand piano')
    expect(volumeComparison(2400)).toBe('a small car')
    expect(volumeComparison(3096)).toBe('a large pickup truck')
    expect(volumeComparison(100_000)).toBe('a loaded semi-trailer')
  })

  it('never compares a volume it has no comparison for', () => {
    // NaN must not produce a claim about a truck.
    expect(volumeComparison(Number.NaN)).toBeNull()
    expect(volumeComparison(-500)).toBeNull()
  })
})

describe('card text wrapping', () => {
  // A stub context: every character is 10px wide, so widths are predictable.
  const ctx = {
    measureText: (text: string) => ({ width: text.length * 10 }),
  } as unknown as CanvasRenderingContext2D

  it('wraps on word boundaries', () => {
    const lines = wrapLines(ctx, 'upper body and core', 120, 3)
    expect(lines).toEqual(['upper body', 'and core'])
  })

  it('stops at the line limit instead of overflowing the card', () => {
    const lines = wrapLines(ctx, 'one two three four five six seven eight', 60, 2)
    expect(lines).toHaveLength(2)
  })

  it('keeps a short title on one line', () => {
    expect(wrapLines(ctx, 'Push A', 400, 3)).toEqual(['Push A'])
  })
})
