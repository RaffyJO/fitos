/**
 * Share card rendering.
 *
 * One export canvas per card, drawn entirely in 2D context calls: no DOM capture
 * and no clone of the application, so the PNG contains only the designed card at
 * full export resolution regardless of the browser window.
 *
 * The palette mirrors the CSS tokens; it is duplicated here because a canvas
 * export must not depend on the current stylesheet or on the surrounding theme.
 */

export type CardTemplate = 'summary' | 'milestone' | 'recap'
export type CardTheme = 'dark' | 'light'
export type CardRatio = 'story' | 'square' | 'landscape'

export const CARD_TEMPLATES: { value: CardTemplate; label: string }[] = [
  { value: 'summary', label: 'Workout summary' },
  { value: 'milestone', label: 'Volume milestone' },
  { value: 'recap', label: 'Monthly recap' },
]

export const CARD_RATIOS: { value: CardRatio; label: string; width: number; height: number }[] = [
  { value: 'story', label: 'Story 1080×1920', width: 1080, height: 1920 },
  { value: 'square', label: 'Square 1080×1080', width: 1080, height: 1080 },
  { value: 'landscape', label: 'Landscape 1200×630', width: 1200, height: 630 },
]

export interface CardThemeColors {
  background: string
  surface: string
  ink: string
  inkSoft: string
  accent: string
  line: string
}

const THEMES: Record<CardTheme, CardThemeColors> = {
  // Dark Performance
  dark: {
    background: '#0a0b0d',
    surface: '#141619',
    ink: '#f4f6f8',
    inkSoft: '#8b929b',
    accent: '#6ee7b7',
    line: '#23272c',
  },
  // Light Minimal
  light: {
    background: '#ffffff',
    surface: '#eef0f2',
    ink: '#0d0f12',
    inkSoft: '#5c636c',
    accent: '#12876a',
    line: '#e3e6e9',
  },
}

export interface CardStats {
  title: string
  date: string | null
  durationSeconds: number | null
  volumeKg: number
  sets: number
  exercises: number
  records: number
  unit: 'metric' | 'imperial'
  muscles: { muscle: string; share: number }[]
  // Monthly recap numbers, unused by the workout templates.
  month?: string
  workouts?: number
  activeDays?: number
  monthVolumeKg?: number
  monthSets?: number
}

export interface CardOptions {
  template: CardTemplate
  theme: CardTheme
  ratio: CardRatio
  showName: boolean
  showDate: boolean
  showStats: boolean
  displayName?: string
}

/** Approximate masses in kilograms, used for the milestone comparison. */
const COMPARISONS: { kg: number; label: string }[] = [
  { kg: 150, label: 'a grand piano' },
  { kg: 400, label: 'a large motorcycle' },
  { kg: 1000, label: 'a small car' },
  { kg: 2500, label: 'a large pickup truck' },
  { kg: 5000, label: 'an elephant' },
  { kg: 12000, label: 'a city bus' },
  { kg: 40000, label: 'a loaded semi-trailer' },
]

/**
 * volumeComparison picks the closest comparison at or below the total. It never
 * implies the athlete lifted the object in one repetition: the card says the
 * total is accumulated across working sets.
 */
export function volumeComparison(volumeKg: number): string | null {
  if (!Number.isFinite(volumeKg) || volumeKg < 100) return null
  let best: { kg: number; label: string } | null = null
  for (const item of COMPARISONS) {
    if (volumeKg >= item.kg) best = item
  }
  return best ? best.label : null
}

export function ratioSize(ratio: CardRatio): { width: number; height: number } {
  const found = CARD_RATIOS.find((item) => item.value === ratio)
  return { width: found?.width ?? 1080, height: found?.height ?? 1080 }
}

export function clockText(seconds: number | null): string {
  if (seconds === null || seconds < 0) return '—'
  const total = Math.floor(seconds)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const pad = (value: number) => String(value).padStart(2, '0')
  return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`
}

function weight(kg: number, unit: 'metric' | 'imperial'): { value: string; suffix: string } {
  const value = unit === 'imperial' ? kg * 2.20462262 : kg
  return {
    value: Math.round(value).toLocaleString('en-US'),
    suffix: unit === 'imperial' ? 'lb' : 'kg',
  }
}

const SANS = 'system-ui, -apple-system, "Segoe UI", sans-serif'
const MONO = 'ui-monospace, "SF Mono", Menlo, monospace'

/** drawCard paints one card. Exported so the modal preview and tests share it. */
export function drawCard(
  ctx: CanvasRenderingContext2D,
  stats: CardStats,
  options: CardOptions,
): void {
  const { width, height } = ratioSize(options.ratio)
  const colors = THEMES[options.theme]
  const pad = Math.round(width * 0.08)
  const bottom = height - pad

  ctx.save()
  ctx.fillStyle = colors.background
  ctx.fillRect(0, 0, width, height)

  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = colors.inkSoft
  ctx.font = `600 ${Math.round(width * 0.022)}px ${SANS}`
  ctx.fillText('FITOS', pad, pad)
  ctx.textAlign = 'right'
  ctx.fillText('TRAINING LOG', width - pad, pad)
  ctx.textAlign = 'left'
  ctx.textBaseline = 'alphabetic'

  const top = pad + Math.round(height * 0.08)

  switch (options.template) {
    case 'recap':
      drawRecap(ctx, stats, options, colors, width, pad, top, bottom)
      break
    case 'milestone':
      drawMilestone(ctx, stats, options, colors, width, pad, top, bottom)
      break
    default:
      drawSummary(ctx, stats, options, colors, width, pad, top, bottom)
  }

  ctx.restore()
}

function headingFont(width: number): string {
  return `700 ${Math.round(width * 0.07)}px ${SANS}`
}

function metricFont(width: number): string {
  return `700 ${Math.round(width * 0.095)}px ${MONO}`
}

function labelFont(width: number): string {
  return `500 ${Math.round(width * 0.021)}px ${SANS}`
}

/** metric prints a big number with a caption underneath, returning its width. */
function metric(
  ctx: CanvasRenderingContext2D,
  width: number,
  x: number,
  y: number,
  value: string,
  caption: string,
  colors: CardThemeColors,
): number {
  ctx.fillStyle = colors.ink
  ctx.font = metricFont(width)
  ctx.fillText(value, x, y)
  const measured = ctx.measureText(value).width
  ctx.fillStyle = colors.inkSoft
  ctx.font = labelFont(width)
  // Far enough below the baseline that the caption clears the big number's
  // descenders; closer and the two collide on the square card.
  ctx.fillText(caption.toUpperCase(), x, y + Math.round(width * 0.058))
  return measured
}

function drawSummary(
  ctx: CanvasRenderingContext2D,
  stats: CardStats,
  options: CardOptions,
  colors: CardThemeColors,
  width: number,
  pad: number,
  top: number,
  bottom: number,
): void {
  const volume = weight(stats.volumeKg, stats.unit)
  let y = top

  if (options.showName) {
    ctx.fillStyle = colors.ink
    ctx.font = headingFont(width)
    const lines = wrapLines(ctx, stats.title, width - pad * 2, 3)
    lines.forEach((line, index) => {
      ctx.fillText(line, pad, y + index * Math.round(width * 0.08))
    })
    y += lines.length * Math.round(width * 0.08)
  }
  if (options.showDate && stats.date) {
    y += Math.round(width * 0.02)
    ctx.fillStyle = colors.inkSoft
    ctx.font = labelFont(width)
    ctx.fillText(stats.date.toUpperCase(), pad, y)
  }

  y += Math.round(width * 0.1)

  if (options.showStats) {
    metric(ctx, width, pad, y + Math.round(width * 0.1), clockText(stats.durationSeconds), 'duration', colors)
    y += Math.round(width * 0.24)

    metric(ctx, width, pad, y + Math.round(width * 0.09), volume.value, `${volume.suffix} volume`, colors)
    y += Math.round(width * 0.24)

    const half = Math.round((width - pad * 2) / 2)
    metric(ctx, width, pad, y, String(stats.exercises), 'exercises', colors)
    metric(ctx, width, pad + half, y, String(stats.sets), 'sets', colors)
    y += Math.round(width * 0.16)

    if (stats.records > 0) {
      ctx.fillStyle = colors.accent
      ctx.font = labelFont(width)
      ctx.fillText(
        `${stats.records} PERSONAL RECORD${stats.records === 1 ? '' : 'S'}`,
        pad,
        y,
      )
    }
  }

  drawFooter(ctx, options, colors, width, pad, bottom)
}

function drawMilestone(
  ctx: CanvasRenderingContext2D,
  stats: CardStats,
  options: CardOptions,
  colors: CardThemeColors,
  width: number,
  pad: number,
  top: number,
  bottom: number,
): void {
  const volume = weight(stats.volumeKg, stats.unit)
  const comparison = volumeComparison(stats.volumeKg)

  let y = top + Math.round(width * 0.04)
  ctx.fillStyle = colors.inkSoft
  ctx.font = labelFont(width)
  ctx.fillText('TOTAL VOLUME LIFTED', pad, y)
  y += Math.round(width * 0.12)

  ctx.fillStyle = colors.accent
  ctx.font = metricFont(width)
  ctx.fillText(volume.value, pad, y)
  const measured = ctx.measureText(volume.value).width
  ctx.fillStyle = colors.inkSoft
  ctx.font = labelFont(width)
  ctx.fillText(volume.suffix, pad + measured + 14, y)

  y += Math.round(width * 0.1)
  if (comparison) {
    ctx.fillStyle = colors.ink
    ctx.font = `600 ${Math.round(width * 0.034)}px ${SANS}`
    const lines = wrapLines(ctx, `Roughly the mass of ${comparison}.`, width - pad * 2, 3)
    lines.forEach((line, index) => {
      ctx.fillText(line, pad, y + index * Math.round(width * 0.042))
    })
    y += lines.length * Math.round(width * 0.042) + Math.round(width * 0.03)
  }

  ctx.fillStyle = colors.inkSoft
  ctx.font = labelFont(width)
  wrapLines(
    ctx,
    'Accumulated across all working sets — not lifted in a single repetition.',
    width - pad * 2,
    3,
  ).forEach((line, index) => {
    ctx.fillText(line, pad, y + index * Math.round(width * 0.032))
  })

  if (options.showName) {
    ctx.fillStyle = colors.ink
    ctx.font = labelFont(width)
    ctx.fillText(
      `${stats.title.toUpperCase()}${stats.date ? ` · ${stats.date}` : ''}`,
      pad,
      bottom - Math.round(width * 0.06),
    )
  }
  drawFooter(ctx, options, colors, width, pad, bottom)
}

function drawRecap(
  ctx: CanvasRenderingContext2D,
  stats: CardStats,
  options: CardOptions,
  colors: CardThemeColors,
  width: number,
  pad: number,
  top: number,
  bottom: number,
): void {
  const volume = weight(stats.monthVolumeKg ?? stats.volumeKg, stats.unit)

  let y = top
  ctx.fillStyle = colors.ink
  ctx.font = headingFont(width)
  ctx.fillText(stats.month ?? '', pad, y)
  y += Math.round(width * 0.1)

  ctx.fillStyle = colors.accent
  ctx.font = metricFont(width)
  ctx.fillText(String(stats.workouts ?? 0), pad, y)
  const measured = ctx.measureText(String(stats.workouts ?? 0)).width
  ctx.fillStyle = colors.inkSoft
  ctx.font = labelFont(width)
  ctx.fillText('WORKOUTS', pad + measured + 18, y)
  y += Math.round(width * 0.1)

  metric(ctx, width, pad, y, clockText(stats.durationSeconds), 'time trained', colors)
  y += Math.round(width * 0.16)
  metric(ctx, width, pad, y, volume.value, `${volume.suffix} volume`, colors)
  y += Math.round(width * 0.16)
  metric(ctx, width, pad, y, String(stats.activeDays ?? 0), 'active days', colors)
  y += Math.round(width * 0.17)

  const top3 = stats.muscles.slice(0, 3)
  if (top3.length > 0) {
    ctx.fillStyle = colors.inkSoft
    ctx.font = labelFont(width)
    ctx.fillText('MOST TRAINED', pad, y)
    y += Math.round(width * 0.045)

    const barWidth = width - pad * 2
    top3.forEach((muscle) => {
      const share = Math.max(0, Math.min(1, muscle.share))
      ctx.fillStyle = colors.ink
      ctx.font = `600 ${Math.round(width * 0.028)}px ${SANS}`
      ctx.fillText(muscle.muscle, pad, y)
      ctx.textAlign = 'right'
      ctx.fillStyle = colors.inkSoft
      ctx.font = labelFont(width)
      ctx.fillText(`${Math.round(share * 100)}%`, width - pad, y)
      ctx.textAlign = 'left'

      ctx.fillStyle = colors.surface
      ctx.fillRect(pad, y + 10, barWidth, 8)
      ctx.fillStyle = colors.accent
      ctx.fillRect(pad, y + 10, Math.max(8, Math.round(barWidth * share)), 8)
      y += Math.round(width * 0.062)
    })
  }

  drawFooter(ctx, options, colors, width, pad, bottom)
}

function drawFooter(
  ctx: CanvasRenderingContext2D,
  options: CardOptions,
  colors: CardThemeColors,
  width: number,
  pad: number,
  bottom: number,
): void {
  if (!options.displayName) return
  ctx.fillStyle = colors.inkSoft
  ctx.font = labelFont(width)
  ctx.textBaseline = 'bottom'
  ctx.fillText(options.displayName, pad, bottom)
  ctx.textBaseline = 'alphabetic'
}

/** wrapLines splits text to fit a width, limited to maxLines. */
export function wrapLines(
  ctx: CanvasRenderingContext2D,
  text: string,
  maxWidth: number,
  maxLines: number,
): string[] {
  const words = text.split(/\s+/)
  const lines: string[] = []
  let line = ''
  for (const word of words) {
    const candidate = line === '' ? word : `${line} ${word}`
    if (ctx.measureText(candidate).width > maxWidth && line !== '') {
      lines.push(line)
      line = word
      if (lines.length === maxLines) return lines
    } else {
      line = candidate
    }
  }
  if (line !== '' && lines.length < maxLines) lines.push(line)
  return lines
}

function renderCanvas(stats: CardStats, options: CardOptions): HTMLCanvasElement {
  const { width, height } = ratioSize(options.ratio)
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('This browser cannot render the share card.')
  drawCard(ctx, stats, options)
  return canvas
}

/** cardToBlob encodes a PNG at the export size. */
export async function cardToBlob(stats: CardStats, options: CardOptions): Promise<Blob> {
  const canvas = renderCanvas(stats, options)
  return new Promise<Blob>((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob)
      else reject(new Error('The image could not be encoded.'))
    }, 'image/png')
  })
}

/** downloadCard triggers a PNG download. */
export async function downloadCard(stats: CardStats, options: CardOptions): Promise<void> {
  const blob = await cardToBlob(stats, options)
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `fitos-${options.template}-${options.ratio}.png`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

/**
 * shareCard uses the Web Share API when the browser can share files, and returns
 * false so the caller can fall back to a download. Not every browser or target
 * app accepts a shared image.
 */
export async function shareCard(stats: CardStats, options: CardOptions): Promise<boolean> {
  const blob = await cardToBlob(stats, options)
  const file = new File([blob], `fitos-${options.template}.png`, { type: 'image/png' })
  const nav = navigator as Navigator & {
    canShare?: (data?: ShareData) => boolean
    share?: (data: ShareData) => Promise<void>
  }
  if (typeof nav.share !== 'function' || typeof nav.canShare !== 'function') return false
  if (!nav.canShare({ files: [file] })) return false
  await nav.share({ files: [file], title: stats.title, text: 'My training, from FitOS' })
  return true
}
