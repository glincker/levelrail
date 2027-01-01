import { useRef, useState } from 'react'
import {
  useLogVolume,
  type AllLogSearchParams,
  type LogVolumeBucket,
} from '../../queries/logSearchAll'
import { LoadError } from '../LoadError'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '@/lib/formatDate'

const SERIES = [
  {
    key: 'errors',
    fill: 'fill-tone-danger-solid',
    dot: 'bg-tone-danger-solid',
  },
  {
    key: 'warnings',
    fill: 'fill-tone-warning-solid',
    dot: 'bg-tone-warning-solid',
  },
  {
    key: 'other',
    fill: 'fill-muted-foreground/50',
    dot: 'bg-muted-foreground/50',
  },
] as const

function counts(b: LogVolumeBucket) {
  const errors = (b.levels.error ?? 0) + (b.levels.fatal ?? 0)
  const warnings = b.levels.warn ?? 0
  return { errors, warnings, other: b.total - errors - warnings }
}

export function LogVolumeChart({
  params,
  onSelect,
}: {
  params: AllLogSearchParams
  onSelect: (fromIso: string, toIso: string) => void
}) {
  const t = useUntypedNamespaceT('logVolume')
  const { data, error, refetch } = useLogVolume(params)
  const [drag, setDrag] = useState<{ start: number; end: number } | null>(null)
  const [focused, setFocused] = useState(0)
  const bars = useRef<(HTMLButtonElement | null)[]>([])

  if (error) {
    return (
      <div className="px-(--card-spacing) py-2">
        <LoadError error={error} onRetry={() => void refetch()} />
      </div>
    )
  }
  const buckets = Array.isArray(data?.buckets) ? data.buckets : []
  if (!data || data.total === 0 || buckets.length === 0) return null

  const max = Math.max(...buckets.map((b) => b.total), 1)
  const active = Math.min(focused, buckets.length - 1)

  const select = (a: number, b: number) => {
    const first = buckets[Math.min(a, b)]
    const last = buckets[Math.max(a, b)]
    if (!first || !last) return
    const end = Math.min(
      Date.parse(last.start) + data.bucket_seconds * 1000,
      Date.parse(data.to),
    )
    onSelect(first.start, new Date(end).toISOString())
  }

  const label = (b: LogVolumeBucket) =>
    t('bucketLabel', {
      time: formatDateTime(b.start),
      total: b.total,
      errors: counts(b).errors,
      warnings: counts(b).warnings,
    })

  return (
    <figure className="flex flex-col gap-1 border-b border-border/50 px-(--card-spacing) py-2">
      <figcaption className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
        <span className="font-medium text-foreground">{t('title')}</span>
        {SERIES.map((s) => (
          <span key={s.key} className="inline-flex items-center gap-1">
            <span aria-hidden="true" className={`size-2 rounded-sm ${s.dot}`} />
            {t(s.key)}
          </span>
        ))}
        <span className="ms-auto">{t('hint')}</span>
      </figcaption>
      <div className="relative h-20" dir="ltr">
        <svg
          aria-hidden="true"
          className="size-full"
          viewBox={`0 0 ${buckets.length} ${max}`}
          preserveAspectRatio="none"
        >
          {buckets.map((b, i) => {
            const c = counts(b)
            let y = max
            return SERIES.map((s) => {
              const height = c[s.key]
              if (height <= 0) return null
              y -= height
              return (
                <rect
                  key={`${b.start}-${s.key}`}
                  className={s.fill}
                  x={i + 0.1}
                  y={y}
                  width={0.8}
                  height={height}
                />
              )
            })
          })}
        </svg>
        <div
          role="group"
          aria-label={t('title')}
          className="absolute inset-0 flex"
          onPointerLeave={() => setDrag(null)}
        >
          {buckets.map((b, i) => {
            const inDrag =
              drag !== null &&
              i >= Math.min(drag.start, drag.end) &&
              i <= Math.max(drag.start, drag.end)
            return (
              <button
                key={b.start}
                ref={(el) => {
                  bars.current[i] = el
                }}
                type="button"
                tabIndex={i === active ? 0 : -1}
                aria-label={label(b)}
                title={label(b)}
                className={`h-full min-w-0 flex-1 cursor-crosshair select-none hover:bg-foreground/10 focus-visible:outline-2 focus-visible:outline-ring ${inDrag ? 'bg-foreground/15' : ''}`}
                onFocus={() => setFocused(i)}
                onPointerDown={() => setDrag({ start: i, end: i })}
                onPointerEnter={() =>
                  setDrag((d) => (d ? { start: d.start, end: i } : d))
                }
                onPointerUp={() => {
                  if (drag) select(drag.start, i)
                  setDrag(null)
                }}
                onClick={(e) => {
                  // Pointer clicks are handled on pointer up; this is the keyboard path.
                  if (e.detail === 0) select(i, i)
                }}
                onKeyDown={(e) => {
                  const step =
                    e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
                  if (step === 0) return
                  e.preventDefault()
                  bars.current[i + step]?.focus()
                }}
              />
            )
          })}
        </div>
      </div>
      <table className="sr-only">
        <caption>{t('tableCaption')}</caption>
        <thead>
          <tr>
            <th scope="col">{t('time')}</th>
            <th scope="col">{t('total')}</th>
            {SERIES.map((s) => (
              <th key={s.key} scope="col">
                {t(s.key)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {buckets
            .filter((b) => b.total > 0)
            .map((b) => (
              <tr key={b.start}>
                <th scope="row">{formatDateTime(b.start)}</th>
                <td>{b.total}</td>
                {SERIES.map((s) => (
                  <td key={s.key}>{counts(b)[s.key]}</td>
                ))}
              </tr>
            ))}
        </tbody>
      </table>
    </figure>
  )
}

// ref: a1f202d2d283
