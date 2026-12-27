import { memo, useCallback, useMemo, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  HEALTH_STATES,
  HEALTH_STATE_CLASS,
  buildBuckets,
  mergeBuckets,
  summarize,
} from '../../hooks/healthBuckets'
import type { HealthRun } from '../../hooks/healthBuckets'
import { formatTime } from '../../lib/formatDate'
import { useAppProbes } from '../../queries/selfHeal'
import { useAppTimeline } from '../../queries/appTimeline'
import { LoadError } from '../LoadError'

// Static literals so Tailwind can see every span class.
const SPAN_CLASS = [
  '',
  'col-span-1',
  'col-span-2',
  'col-span-3',
  'col-span-4',
  'col-span-5',
  'col-span-6',
  'col-span-7',
  'col-span-8',
  'col-span-9',
  'col-span-10',
  'col-span-11',
  'col-span-12',
  'col-span-13',
  'col-span-14',
  'col-span-15',
  'col-span-16',
  'col-span-17',
  'col-span-18',
  'col-span-19',
  'col-span-20',
  'col-span-21',
  'col-span-22',
  'col-span-23',
  'col-span-24',
  'col-span-25',
  'col-span-26',
  'col-span-27',
  'col-span-28',
  'col-span-29',
  'col-span-30',
  'col-span-31',
  'col-span-32',
  'col-span-33',
  'col-span-34',
  'col-span-35',
  'col-span-36',
  'col-span-37',
  'col-span-38',
  'col-span-39',
  'col-span-40',
  'col-span-41',
  'col-span-42',
  'col-span-43',
  'col-span-44',
  'col-span-45',
  'col-span-46',
  'col-span-47',
  'col-span-48',
]

interface RunProps {
  run: HealthRun
  index: number
  active: boolean
  label: string
  onKey: (e: KeyboardEvent, i: number) => void
  onShow: (i: number | null, focus?: boolean) => void
  register: (i: number, el: HTMLButtonElement | null) => void
}

// Memoized so hovering one run does not re-render the rest of the strip.
const RunButton = memo(function RunButton({
  run,
  index,
  active,
  label,
  onKey,
  onShow,
  register,
}: RunProps) {
  return (
    <button
      ref={(el) => register(index, el)}
      type="button"
      tabIndex={active ? 0 : -1}
      aria-label={label}
      title={label}
      onKeyDown={(e) => onKey(e, index)}
      onFocus={() => onShow(index, true)}
      onBlur={() => onShow(null)}
      onMouseEnter={() => onShow(index)}
      className={`${SPAN_CLASS[run.span] ?? 'col-span-1'} min-w-0 rounded-xs outline-hidden focus-visible:ring-2 focus-visible:ring-ring ${HEALTH_STATE_CLASS[run.state]}`}
    />
  )
})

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
  const runs = useMemo(() => mergeBuckets(buckets), [buckets])
  const { counts, incidents, uptime, downMinutes } = useMemo(
    () => summarize(buckets),
    [buckets],
  )
  const runCount = runs.length

  const register = useCallback((i: number, el: HTMLButtonElement | null) => {
    refs.current[i] = el
  }, [])
  const onShow = useCallback((i: number | null, focus?: boolean) => {
    setShown(i)
    if (focus && i !== null) setActive(i)
  }, [])
  const onKey = useCallback(
    (e: KeyboardEvent, i: number) => {
      const last = runCount - 1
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
    },
    [runCount],
  )

  if (probes.isError && !results) {
    return (
      <LoadError
        title={t('health.title')}
        error={probes.error}
        onRetry={() => void probes.refetch()}
      />
    )
  }
  if (!results) return null

  const label = (r: HealthRun) =>
    t('health.bucket', {
      time: formatTime(r.start, { hour: '2-digit', minute: '2-digit' }),
      state: t(`health.state.${r.state}`),
    })

  const summary =
    uptime === null
      ? t('health.summaryNone')
      : t('health.summary', { percent: uptime, count: incidents })
  const incidentLine =
    incidents === 0
      ? t('health.noIncidents')
      : t('health.summaryDown', { count: incidents, minutes: downMinutes })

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
              : `${t('health.uptime', { percent: uptime })}, ${incidentLine}`
            : runs[shown]
              ? label(runs[shown])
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
        className="grid h-4 grid-cols-[repeat(48,minmax(0,1fr))] gap-px"
        onMouseLeave={() => setShown(null)}
      >
        {runs.map((r, i) => (
          <RunButton
            key={r.start}
            run={r}
            index={i}
            active={i === active}
            label={label(r)}
            onKey={onKey}
            onShow={onShow}
            register={register}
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
