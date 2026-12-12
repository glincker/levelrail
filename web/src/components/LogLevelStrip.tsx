import { useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { formatNumber } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import type { LogLine } from '../hooks/useLogStream'
import { bucketLogLevels, type LevelBucket } from '../lib/logLevelBuckets'

const MAX_BUCKETS = 60
const HEIGHTS = ['h-2', 'h-3', 'h-4', 'h-5'] as const

// Relative to the busiest bucket; a single hit still gets a visible bar.
function heightClass(hits: number, peak: number): string {
  const step = Math.ceil((hits / peak) * HEIGHTS.length) - 1
  return HEIGHTS[Math.max(step, 0)] ?? 'h-5'
}

const hitsOf = (b: LevelBucket) => b.errors + b.warnings

/** Errors and warnings over the shown lines; a bar jumps to its first hit. */
export function LogLevelStrip({
  lines,
  onJump,
}: {
  lines: LogLine[]
  onJump: (lineId: number) => void
}) {
  const { t } = useTranslation('uiShared')
  const buckets = useMemo(() => bucketLogLevels(lines, MAX_BUCKETS), [lines])
  const [focused, setFocused] = useState(0)
  const ref = useRef<HTMLDivElement>(null)
  const peak = Math.max(0, ...buckets.map(hitsOf))
  if (peak === 0) return null

  const errors = buckets.reduce((n, b) => n + b.errors, 0)
  const warnings = buckets.reduce((n, b) => n + b.warnings, 0)
  const hitCount = buckets.filter((b) => b.targetId !== null).length
  const active = Math.min(focused, hitCount - 1)

  // One tab stop; arrows move between bars.
  const onKeyDown = (e: KeyboardEvent) => {
    const delta = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
    if (delta === 0) return
    e.preventDefault()
    const next = Math.min(Math.max(active + delta, 0), hitCount - 1)
    setFocused(next)
    ref.current?.querySelectorAll('button')[next]?.focus()
  }

  let hitIndex = -1
  return (
    <div className="flex items-center gap-2 text-xs tabular-nums">
      <div
        ref={ref}
        role="group"
        aria-label={t('logToolbar.strip.label')}
        className="flex h-5 min-w-0 flex-1 items-end gap-px border-b border-border"
      >
        {buckets.map((b) => {
          if (b.targetId === null) {
            return <span key={b.from} aria-hidden="true" className="flex-1" />
          }
          const index = ++hitIndex
          const target = b.targetId
          const label = t('logToolbar.strip.bar', {
            from: b.from,
            to: b.to,
            errors: b.errors,
            warnings: b.warnings,
          })
          return (
            <button
              key={b.from}
              type="button"
              tabIndex={index === active ? 0 : -1}
              aria-label={label}
              title={label}
              onKeyDown={onKeyDown}
              onClick={() => {
                setFocused(index)
                onJump(target)
              }}
              className="flex h-full flex-1 items-end rounded-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none hover:bg-muted"
            >
              <span
                className={`w-full rounded-t-sm ${heightClass(hitsOf(b), peak)} ${b.errors > 0 ? 'bg-tone-danger-solid' : 'bg-tone-warning-solid'}`}
              />
            </button>
          )
        })}
      </div>
      <span className="text-tone-danger">
        {t('logToolbar.strip.errors', { n: formatNumber(errors) })}
      </span>
      <span className="text-tone-warning">
        {t('logToolbar.strip.warnings', { n: formatNumber(warnings) })}
      </span>
    </div>
  )
}
