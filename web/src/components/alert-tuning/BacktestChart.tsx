import { useTranslation } from 'react-i18next'
import type { Backtest, BacktestRun } from '@/queries/alertTuning'
import { formatDateTime } from '@/lib/formatDate'
import { formatReading } from './limitText'

const WIDTH = 600
const HEIGHT = 120
const LANE = 8

/** BacktestChart draws past readings with the old and new limit, and when each would have fired. */
export function BacktestChart({ test }: { test: Backtest }) {
  const { t } = useTranslation('alertTuning')
  const { current, candidate } = test
  const points = test.points ?? []
  if (!current || !candidate || points.length === 0) return null

  const from = Date.parse(test.from)
  const span = Math.max(1, Date.parse(test.to) - from)
  const highest = Math.max(
    current.threshold,
    candidate.threshold,
    ...points.map((p) => p.value),
  )
  const top = highest > 0 ? highest * 1.1 : 1
  const x = (at: string) =>
    Math.min(WIDTH, Math.max(0, ((Date.parse(at) - from) / span) * WIDTH))
  const y = (value: number) =>
    HEIGHT - (Math.min(top, Math.max(0, value)) / top) * HEIGHT
  const lane = (run: BacktestRun, at: number, className: string) =>
    run.firings.map((f) => {
      const start = x(f.at)
      const end = f.until ? x(f.until) : WIDTH
      return (
        <rect
          key={`${at}-${f.at}`}
          x={start}
          y={at}
          width={Math.max(2, end - start)}
          height={LANE - 2}
          className={className}
        >
          <title>{formatDateTime(new Date(f.at))}</title>
        </rect>
      )
    })
  const summary = t(test.at_least ? 'chart.summaryAtLeast' : 'chart.summary', {
    days: test.days,
    now: current.count,
    then: candidate.count,
  })

  return (
    <figure className="space-y-2">
      <svg
        viewBox={`0 0 ${WIDTH} ${HEIGHT + LANE * 2 + 4}`}
        role="img"
        aria-label={summary}
        className="h-auto w-full"
      >
        <polyline
          points={points.map((p) => `${x(p.at)},${y(p.value)}`).join(' ')}
          className="fill-none stroke-muted-foreground stroke-1"
        />
        <line
          x1={0}
          x2={WIDTH}
          y1={y(current.threshold)}
          y2={y(current.threshold)}
          strokeDasharray="4 4"
          className="stroke-destructive stroke-1"
        />
        <line
          x1={0}
          x2={WIDTH}
          y1={y(candidate.threshold)}
          y2={y(candidate.threshold)}
          className="stroke-primary stroke-1"
        />
        {lane(current, HEIGHT + 4, 'fill-destructive/70')}
        {lane(candidate, HEIGHT + 4 + LANE, 'fill-primary')}
      </svg>
      <figcaption className="space-y-1 text-xs text-muted-foreground">
        <span className="flex flex-wrap gap-x-4 gap-y-1">
          <span className="flex items-center gap-1.5">
            <span
              aria-hidden="true"
              className="size-2 rounded-full bg-destructive/70"
            />
            {t('chart.now', {
              limit: formatReading(test.metric, current.threshold),
            })}
          </span>
          <span className="flex items-center gap-1.5">
            <span
              aria-hidden="true"
              className="size-2 rounded-full bg-primary"
            />
            {t('chart.then', {
              limit: formatReading(test.metric, candidate.threshold),
            })}
          </span>
        </span>
        <span className="block">{summary}</span>
      </figcaption>
    </figure>
  )
}

// ref: 9f31b32e4b44
