import { useTranslation } from 'react-i18next'
import type { FwClass } from '../../queries/firewallEdge'
import { formatCount, sum } from './firewallFormat'

const SHOWN = ['page', 'api', 'asset', 'bot', 'monitor', 'other'] as const
type Shown = (typeof SHOWN)[number]

const FILL: Record<Shown, string> = {
  page: 'fill-tone-info-solid',
  api: 'fill-tone-accent-solid',
  asset: 'fill-tone-success-solid',
  bot: 'fill-tone-warning-solid',
  monitor: 'fill-[var(--chart-series-5)]',
  other: 'fill-tone-neutral-solid',
}

const SWATCH: Record<Shown, string> = {
  page: 'bg-tone-info-solid',
  api: 'bg-tone-accent-solid',
  asset: 'bg-tone-success-solid',
  bot: 'bg-tone-warning-solid',
  monitor: 'bg-[var(--chart-series-5)]',
  other: 'bg-tone-neutral-solid',
}

/** ClassSplit shows what kind of requests came in, as one bar with a legend that carries the counts. */
export function ClassSplit({ classes }: { classes: Record<FwClass, number> }) {
  const { t } = useTranslation('firewall')
  const labels: Record<Shown, string> = {
    page: t('class.page'),
    api: t('class.api'),
    asset: t('class.asset'),
    bot: t('class.bot'),
    monitor: t('class.monitor'),
    other: t('class.other'),
  }
  const counts: Record<Shown, number> = {
    page: classes.page,
    api: classes.api,
    asset: classes.asset,
    bot: classes.bot,
    monitor: classes.monitor,
    other: classes.other + classes.prefetch + classes.ignored,
  }
  const total = sum(SHOWN.map((c) => counts[c]))
  if (total === 0) return null
  const parts = SHOWN.map((c, i) => ({
    id: c,
    x: (sum(SHOWN.slice(0, i).map((p) => counts[p])) / total) * 100,
    width: (counts[c] / total) * 100,
  }))
  return (
    <div className="space-y-2">
      <svg
        aria-hidden="true"
        viewBox="0 0 100 8"
        preserveAspectRatio="none"
        className="h-2 w-full overflow-hidden rounded-full bg-muted"
      >
        {parts.map((p) => (
          <rect
            key={p.id}
            x={p.x}
            width={p.width}
            height="8"
            className={FILL[p.id]}
          />
        ))}
      </svg>
      <ul
        aria-label={t('class.legend')}
        className="flex flex-wrap gap-x-4 gap-y-1 text-sm"
      >
        {SHOWN.filter((c) => counts[c] > 0).map((c) => (
          <li key={c} className="flex items-center gap-1.5">
            <span
              aria-hidden="true"
              className={`size-2 rounded-full ${SWATCH[c]}`}
            />
            <span>{labels[c]}</span>
            <span className="text-muted-foreground tabular-nums">
              {formatCount(counts[c])}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 04450d7e49ef
