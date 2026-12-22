import { useId } from 'react'
import type { ReactNode } from 'react'

/**
 * Charts are hand-written SVG rather than a charting library: three chart types
 * do not justify ~100 kB, and this way the exact markup is under our control for
 * CSP and accessibility.
 *
 * Every chart requires a `summary` and renders its data as a table, so the
 * information is never only available visually (PRD AC-E6.5).
 */

export interface SeriesPoint {
  x: string
  y: number | null
}

const WIDTH = 640
const HEIGHT = 220
const PAD = { top: 16, right: 12, bottom: 26, left: 12 }

function useChartIds() {
  const id = useId().replace(/[:]/g, '')
  return { gradient: `grad-${id}`, titleId: `title-${id}` }
}

function scale(values: number[]): { min: number; max: number } {
  if (values.length === 0) return { min: 0, max: 1 }
  const min = Math.min(...values)
  const max = Math.max(...values)
  if (min === max) {
    const pad = Math.max(1, Math.abs(min) * 0.05)
    return { min: min - pad, max: max + pad }
  }
  const pad = (max - min) * 0.12
  return { min: min - pad, max: max + pad }
}

function ChartFrame({
  children,
  summary,
  table,
  label,
}: {
  children: ReactNode
  summary: string
  table: ReactNode
  label: string
}) {
  return (
    <figure className="m-0 flex flex-col gap-2">
      <div role="img" aria-label={label} className="w-full">
        {children}
      </div>
      <p className="text-xs leading-relaxed text-ink-3">{summary}</p>
      <details className="text-xs text-ink-3">
        <summary className="cursor-pointer select-none text-ink-3 hover:text-ink">
          Show the numbers
        </summary>
        <div className="mt-2 max-h-56 overflow-auto rounded-[var(--radius-data)] border border-line">
          {table}
        </div>
      </details>
    </figure>
  )
}

export function LineChart({
  points,
  color = 'var(--color-endurance)',
  label,
  summary,
  valueLabel,
  formatValue = (v) => String(v),
}: {
  points: SeriesPoint[]
  color?: string
  label: string
  summary: string
  valueLabel: string
  formatValue?: (value: number) => string
}) {
  const ids = useChartIds()
  const usable = points.filter((p): p is { x: string; y: number } => p.y !== null)

  if (usable.length === 0) {
    return (
      <p className="rounded-[var(--radius-data)] border border-dashed border-line px-4 py-8 text-center text-sm text-ink-3">
        No data for this range yet.
      </p>
    )
  }

  const { min, max } = scale(usable.map((p) => p.y))
  const innerW = WIDTH - PAD.left - PAD.right
  const innerH = HEIGHT - PAD.top - PAD.bottom
  const xAt = (index: number) =>
    usable.length === 1
      ? PAD.left + innerW / 2
      : PAD.left + (index / (usable.length - 1)) * innerW
  const yAt = (value: number) =>
    PAD.top + (1 - (value - min) / (max - min)) * innerH

  const line = usable.map((p, i) => `${i === 0 ? 'M' : 'L'}${xAt(i).toFixed(1)},${yAt(p.y).toFixed(1)}`).join(' ')
  const area = `${line} L${xAt(usable.length - 1).toFixed(1)},${(PAD.top + innerH).toFixed(1)} L${xAt(0).toFixed(1)},${(PAD.top + innerH).toFixed(1)} Z`

  const gridValues = [0, 0.25, 0.5, 0.75, 1].map((t) => min + (max - min) * t)

  return (
    <ChartFrame
      label={label}
      summary={summary}
      table={
        <table className="w-full border-collapse text-left">
          <thead className="sticky top-0 bg-raised">
            <tr>
              <th scope="col" className="px-3 py-1.5 font-medium">Date</th>
              <th scope="col" className="px-3 py-1.5 font-medium">{valueLabel}</th>
            </tr>
          </thead>
          <tbody>
            {usable.map((p) => (
              <tr key={p.x} className="border-t border-line">
                <td className="px-3 py-1.5">{p.x}</td>
                <td className="numeric px-3 py-1.5">{formatValue(p.y)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      }
    >
      <svg
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        className="h-auto w-full"
        role="presentation"
        preserveAspectRatio="none"
      >
        <defs>
          <linearGradient id={ids.gradient} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={color} stopOpacity="0.28" />
            <stop offset="100%" stopColor={color} stopOpacity="0" />
          </linearGradient>
        </defs>

        {gridValues.map((value) => (
          <line
            key={value}
            x1={PAD.left}
            x2={WIDTH - PAD.right}
            y1={yAt(value)}
            y2={yAt(value)}
            stroke="var(--color-line)"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
          />
        ))}

        <path d={area} fill={`url(#${ids.gradient})`} />
        <path
          d={line}
          fill="none"
          stroke={color}
          strokeWidth="2"
          strokeLinejoin="round"
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
        />

        {usable.map((p, i) => (
          <circle
            key={p.x}
            cx={xAt(i)}
            cy={yAt(p.y)}
            r={usable.length > 40 ? 1.6 : 3}
            fill="var(--color-canvas)"
            stroke={color}
            strokeWidth="2"
            vectorEffect="non-scaling-stroke"
          >
            <title>{`${p.x}: ${formatValue(p.y)}`}</title>
          </circle>
        ))}

        <text x={PAD.left} y={HEIGHT - 8} fill="var(--color-ink-3)" fontSize="11">
          {usable[0]?.x}
        </text>
        {usable.length > 1 ? (
          <text x={WIDTH - PAD.right} y={HEIGHT - 8} fill="var(--color-ink-3)" fontSize="11" textAnchor="end">
            {usable[usable.length - 1]?.x}
          </text>
        ) : null}
        {usable.length > 1 ? (
          // With a single point the padded scale max is not a value in the data,
          // so showing it as a tick would read as a measurement.
          <text x={PAD.left} y={PAD.top - 4} fill="var(--color-ink-3)" fontSize="11">
            {formatValue(max)}
          </text>
        ) : null}
      </svg>
    </ChartFrame>
  )
}

export function BarChart({
  points,
  color = 'var(--color-load)',
  label,
  summary,
  valueLabel,
  formatValue = (v) => String(v),
}: {
  points: SeriesPoint[]
  color?: string
  label: string
  summary: string
  valueLabel: string
  formatValue?: (value: number) => string
}) {
  const usable = points.filter((p): p is { x: string; y: number } => p.y !== null)
  if (usable.length === 0) {
    return (
      <p className="rounded-[var(--radius-data)] border border-dashed border-line px-4 py-8 text-center text-sm text-ink-3">
        No data yet.
      </p>
    )
  }

  const max = Math.max(...usable.map((p) => p.y), 1)
  const innerW = WIDTH - PAD.left - PAD.right
  const innerH = HEIGHT - PAD.top - PAD.bottom
  const slot = innerW / usable.length
  const barWidth = Math.max(4, Math.min(36, slot * 0.62))

  return (
    <ChartFrame
      label={label}
      summary={summary}
      table={
        <table className="w-full border-collapse text-left">
          <thead className="sticky top-0 bg-raised">
            <tr>
              <th scope="col" className="px-3 py-1.5 font-medium">Period</th>
              <th scope="col" className="px-3 py-1.5 font-medium">{valueLabel}</th>
            </tr>
          </thead>
          <tbody>
            {usable.map((p) => (
              <tr key={p.x} className="border-t border-line">
                <td className="px-3 py-1.5">{p.x}</td>
                <td className="numeric px-3 py-1.5">{formatValue(p.y)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      }
    >
      <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} className="h-auto w-full" role="presentation" preserveAspectRatio="none">
        <line
          x1={PAD.left}
          x2={WIDTH - PAD.right}
          y1={PAD.top + innerH}
          y2={PAD.top + innerH}
          stroke="var(--color-line)"
          strokeWidth="1"
          vectorEffect="non-scaling-stroke"
        />
        {usable.map((p, i) => {
          const height = Math.max(2, (p.y / max) * innerH)
          const x = PAD.left + i * slot + (slot - barWidth) / 2
          const y = PAD.top + innerH - height
          return (
            <rect key={p.x} x={x} y={y} width={barWidth} height={height} rx="2" fill={color} opacity={p.y === 0 ? 0.25 : 0.85}>
              <title>{`${p.x}: ${formatValue(p.y)}`}</title>
            </rect>
          )
        })}
        <text x={PAD.left} y={HEIGHT - 8} fill="var(--color-ink-3)" fontSize="11">
          {usable[0]?.x}
        </text>
        {usable.length > 1 ? (
          <text x={WIDTH - PAD.right} y={HEIGHT - 8} fill="var(--color-ink-3)" fontSize="11" textAnchor="end">
            {usable[usable.length - 1]?.x}
          </text>
        ) : null}
      </svg>
    </ChartFrame>
  )
}
