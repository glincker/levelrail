import { useMemo, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  HEALTH_STATES,
  HEALTH_STATE_CLASS,
  buildBuckets,
  summarize,
} from '../../hooks/healthBuckets'
import type { HealthBucket } from '../../hooks/healthBuckets'
import { formatTime } from '../../lib/formatDate'
import { useAppProbes } from '../../queries/selfHeal'
import { useAppTimeline } from '../../queries/appTimeline'

export function HealthTimeline({ name }: { name: string }) {
  const t = useUntypedNamespaceT('canvas')
  const probes = useAppProbes(name)
  const timeline = useAppTimeline(name)
  const [active, setActive] = useState(0)
  const [shown, setShown] = useState<number | null>(null)
  const refs = useRef<Array<HTMLButtonElement | null>>([])
  const results = probes.data?.results
  const entries = timeline.data

  const buckets = useMemo(
    () => buildBuckets(results ?? [], entries ?? [], probes.dataUpdatedAt),
    [results, entries, probes.dataUpdatedAt],
  )
  const { counts, incidents, uptime } = summarize(buckets)

  if (probes.isError || !results) return null

  const move = (e: KeyboardEvent, i: number) => {
    const last = buckets.length - 1
    const next =
      e.key === 'ArrowRight'
        ? Math.min(i + 1, last)
        : e.key === 'ArrowLeft'
          ? Math.max(i - 1, 0)
          : e.key === 'Home'
            ? 0
            : e.key === 'End'
              ? last
              : -1
    if (next < 0) return
    e.preventDefault()
    setActive(next)
    setShown(next)
    refs.current[next]?.focus()
  }

  const label = (b: HealthBucket) =>
    t('health.bucket', {
      time: formatTime(b.start, { hour: '2-digit', minute: '2-digit' }),
      state: t(`health.state.${b.state}`),
    })

  const summary =
    uptime === null
      ? t('health.summaryNone')
      : t('health.summary', { percent: uptime, count: incidents })

  return (
    <section
      aria-label={t('health.title')}
      className="flex flex-col gap-1.5 rounded-lg border border-border bg-card px-3 py-2"
    >
      <div className="flex items-baseline justify-between gap-2 text-xs">
        <span className="font-medium text-foreground">{t('health.title')}</span>
        <span className="text-muted-foreground">
          {shown === null
            ? uptime === null
              ? t('health.noData')
              : t('health.uptime', { percent: uptime })
            : buckets[shown]
              ? label(buckets[shown])
              : null}
        </span>
      </div>
      <p className="sr-only" id={`health-${name}`}>
        {summary}
      </p>
      <div
        role="group"
        aria-label={t('health.title')}
        aria-describedby={`health-${name}`}
        className="flex h-4 gap-px"
        onMouseLeave={() => setShown(null)}
      >
        {buckets.map((b, i) => (
          <button
            key={b.start}
            ref={(el) => {
              refs.current[i] = el
            }}
            type="button"
            tabIndex={i === active ? 0 : -1}
            aria-label={label(b)}
            title={label(b)}
            onKeyDown={(e) => move(e, i)}
            onFocus={() => {
              setActive(i)
              setShown(i)
            }}
            onBlur={() => setShown(null)}
            onMouseEnter={() => setShown(i)}
            className={`min-w-0 flex-1 rounded-xs outline-hidden focus-visible:ring-2 focus-visible:ring-ring ${HEALTH_STATE_CLASS[b.state]}`}
          />
        ))}
      </div>
      <ul className="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
        {HEALTH_STATES.map((s) => (
          <li key={s} className="flex items-center gap-1">
            <span
              aria-hidden="true"
              className={`size-2 rounded-xs ${HEALTH_STATE_CLASS[s]}`}
            />
            {t(`health.state.${s}`)} {counts[s]}
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: 19b347e72195
