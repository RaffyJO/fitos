import { useEffect, useRef, useState } from 'react'
import { CARD_RATIOS, CARD_TEMPLATES, downloadCard, drawCard, ratioSize, shareCard } from './cards'
import type { CardOptions, CardRatio, CardStats, CardTemplate, CardTheme } from './cards'
import { Button, Field, SelectField } from '../../components/ui'
import { ErrorState } from '../../components/feedback'

/**
 * The share dialog: choose a card, a theme and a size, preview it, then download
 * or hand it to the OS share sheet. The preview is the export canvas itself,
 * scaled down with CSS, so what is previewed is what is exported.
 */
export function WorkoutShareModal({
  stats,
  open,
  onClose,
  defaultDisplayName,
}: {
  stats: CardStats
  open: boolean
  onClose: () => void
  defaultDisplayName?: string
}) {
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const [template, setTemplate] = useState<CardTemplate>('summary')
  const [theme, setTheme] = useState<CardTheme>('dark')
  const [ratio, setRatio] = useState<CardRatio>('square')
  const [showName, setShowName] = useState(true)
  const [showDate, setShowDate] = useState(true)
  const [showStats, setShowStats] = useState(true)
  const [displayName, setDisplayName] = useState(defaultDisplayName ?? '')
  const [busy, setBusy] = useState<'download' | 'share' | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const options: CardOptions = {
    template,
    theme,
    ratio,
    showName,
    showDate,
    showStats,
    // The athlete's own name is opt-in; the field starts empty unless they ask.
    displayName: displayName.trim() === '' ? undefined : displayName.trim(),
  }

  // Redraw whenever anything the card depends on changes.
  useEffect(() => {
    if (!open) return
    const canvas = canvasRef.current
    if (!canvas) return
    const { width, height } = ratioSize(ratio)
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      setError(new Error('This browser cannot render the share card.'))
      return
    }
    drawCard(ctx, stats, options)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, stats, template, theme, ratio, showName, showDate, showStats, displayName])

  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const run = async (kind: 'download' | 'share') => {
    setBusy(kind)
    setError(null)
    setNotice(null)
    try {
      if (kind === 'download') {
        await downloadCard(stats, options)
        setNotice('Image downloaded.')
      } else {
        const shared = await shareCard(stats, options)
        if (!shared) {
          await downloadCard(stats, options)
          setNotice('This browser cannot share files, so the image was downloaded instead.')
        } else {
          setNotice('Shared.')
        }
      }
    } catch (cause) {
      setError(cause)
    } finally {
      setBusy(null)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-canvas/80 p-4 backdrop-blur-sm"
      role="dialog"
      aria-modal="true"
      aria-label="Share workout"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div className="mt-6 w-full max-w-3xl rounded-[var(--radius-data)] border border-line bg-panel p-5">
        <div className="mb-4 flex items-start justify-between gap-4">
          <div>
            <h2 className="text-sm font-semibold text-ink">Share your training</h2>
            <p className="mt-1 text-xs text-ink-3">
              The image is drawn here in your browser. Nothing is uploaded.
            </p>
          </div>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
        </div>

        <div className="grid gap-5 md:grid-cols-[minmax(0,1fr)_240px]">
          <div className="flex items-start justify-center rounded-[var(--radius-data)] border border-line bg-canvas p-3">
            <canvas
              ref={canvasRef}
              className="h-auto max-h-[46vh] w-auto max-w-full rounded-[var(--radius-control)] shadow-lg"
              aria-label="Share card preview"
            />
          </div>

          <div className="flex flex-col gap-3">
            <SelectField
              label="Card"
              value={template}
              options={CARD_TEMPLATES}
              onChange={(event) => setTemplate(event.target.value as CardTemplate)}
            />
            <SelectField
              label="Theme"
              value={theme}
              options={[
                { value: 'dark', label: 'Dark performance' },
                { value: 'light', label: 'Light minimal' },
              ]}
              onChange={(event) => setTheme(event.target.value as CardTheme)}
            />
            <SelectField
              label="Size"
              value={ratio}
              options={CARD_RATIOS.map((item) => ({ value: item.value, label: item.label }))}
              onChange={(event) => setRatio(event.target.value as CardRatio)}
            />
            <Field
              label="Show name (optional)"
              value={displayName}
              maxLength={40}
              placeholder="leave empty to stay anonymous"
              onChange={(event) => setDisplayName(event.target.value)}
            />

            <fieldset className="flex flex-col gap-1.5">
              <legend className="mb-1 text-xs font-medium text-ink-2">What to show</legend>
              <Toggle label="Workout name" checked={showName} onChange={setShowName} />
              <Toggle label="Date" checked={showDate} onChange={setShowDate} />
              <Toggle label="Statistics" checked={showStats} onChange={setShowStats} />
            </fieldset>

            <div className="mt-1 flex flex-wrap gap-2">
              <Button onClick={() => void run('download')} disabled={busy !== null}>
                {busy === 'download' ? 'Rendering…' : 'Download PNG'}
              </Button>
              <Button variant="secondary" onClick={() => void run('share')} disabled={busy !== null}>
                {busy === 'share' ? 'Sharing…' : 'Share'}
              </Button>
            </div>
            {notice ? <p className="text-xs text-pr">{notice}</p> : null}
            {error ? <ErrorState error={error} /> : null}
            <p className="text-[11px] text-ink-3">
              Exported cards never include your email, notes, credentials or anything else you did not
              choose to show.
            </p>
          </div>
        </div>
      </div>
    </div>
  )
}

function Toggle({
  label,
  checked,
  onChange,
}: {
  label: string
  checked: boolean
  onChange: (value: boolean) => void
}) {
  return (
    <label className="flex items-center gap-2 text-xs text-ink-2">
      <input
        type="checkbox"
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
        className="h-3.5 w-3.5 accent-[var(--color-endurance,#6ee7b7)]"
      />
      {label}
    </label>
  )
}
