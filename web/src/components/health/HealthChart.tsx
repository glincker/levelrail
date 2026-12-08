import { useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { formatTime } from '@/lib/formatDate'
import { TONE, type Tone } from '../kit/tone'
import {
  timePaths,
  timeX,
  timeY,
  type TimeBox,
  type TimeSample,
} from '../kit/sparkPath'

const WIDTH = 600
const HEIGHT = 96

export interface DeployMark {
  id: string
  at: number
}

export interface HealthChartProps {
  title: string
  tone: Tone
  from: number
  to: number
  samples: TimeSample[]
  format: (value: number) => string
  /** Draw bars for counted events instead of a line. */
  bars?: boolean
  /** Lowest and highest value of the 24 hours before. */
  typical?: [number, number]
  limit?: number
  marks: DeployMark[]
  asleepFrom?: number
  headline: string
  empty: string
}

/** A 24 hour chart with deploy markers, the typical range band and sleep shading. */
export function HealthChart({
  title,
  tone,
  from,
  to,
  samples,
  format,
  bars = false,
  typical,
  limit,
  marks,
  asleepFrom,
  headline,
  empty,
}: Readonly<HealthChartProps>) {
  const { t } = useTranslation('settingsKit')
  const [hover, setHover] = useState<TimeSample | null>(null)
  const peak = Math.max(
    0,
    ...samples.map((s) => s.v),
    typical?.[1] ?? 0,
    limit ?? 0,
  )
  const box: TimeBox = {
    from,
    to,
    max: peak > 0 ? peak * 1.1 : 1,
    width: WIDTH,
    height: HEIGHT,
  }
  const paths = timePaths(samples, box)
  const shown = marks.filter((m) => m.at >= from && m.at <= to)

  const track = (event: PointerEvent<SVGSVGElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    const at = from + ((event.clientX - rect.left) / rect.width) * (to - from)
    let best: TimeSample | null = null
    for (const s of samples) {
      if (!best || Math.abs(s.t - at) < Math.abs(best.t - at)) best = s
    }
    setHover(best)
  }

  return (
    <figure className="min-w-0 space-y-2 rounded-lg border border-border bg-card p-3">
      <figcaption className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="text-sm font-semibold">{title}</span>
        <span className="text-sm tabular-nums">
          {hover ? (
            <span className="text-muted-foreground">
              {format(hover.v)} · {formatTime(new Date(hover.t))}
            </span>
          ) : (
            <span className="font-semibold">{headline}</span>
          )}
        </span>
      </figcaption>
      <svg
        role="img"
        aria-label={t('healthPage.charts.summary', {
          metric: title,
          value: headline,
        })}
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        preserveAspectRatio="none"
        onPointerMove={track}
        onPointerLeave={() => setHover(null)}
        className={cn('h-24 w-full touch-pan-y', TONE[tone].text)}
      >
        {asleepFrom !== undefined ? (
          <rect
            data-testid="chart-asleep"
            x={timeX(Math.max(asleepFrom, from), box)}
            width={WIDTH - timeX(Math.max(asleepFrom, from), box)}
            height={HEIGHT}
            className="fill-muted"
          >
            <title>{t('healthPage.charts.asleep')}</title>
          </rect>
        ) : null}
        {typical ? (
          <rect
            data-testid="chart-typical"
            y={timeY(typical[1], box)}
            width={WIDTH}
            height={Math.max(
              timeY(typical[0], box) - timeY(typical[1], box),
              2,
            )}
            className="fill-foreground/10"
          >
            <title>{t('healthPage.charts.typical')}</title>
          </rect>
        ) : null}
        {limit ? (
          <line
            x2={WIDTH}
            y1={timeY(limit, box)}
            y2={timeY(limit, box)}
            stroke="currentColor"
            strokeOpacity={0.6}
            vectorEffect="non-scaling-stroke"
            className="text-tone-danger"
          />
        ) : null}
        <line
          x2={WIDTH}
          y1={HEIGHT}
          y2={HEIGHT}
          className="stroke-border"
          vectorEffect="non-scaling-stroke"
        />
        {bars ? (
          samples.map((s) => (
            <rect
              key={s.t}
              data-testid="chart-bar"
              x={Math.min(timeX(s.t, box), WIDTH - 6)}
              y={timeY(s.v, box)}
              width={6}
              height={HEIGHT - timeY(s.v, box)}
              fill="currentColor"
            />
          ))
        ) : (
          <>
            <path d={paths.area} fill="currentColor" fillOpacity={0.18} />
            <path
              data-testid="chart-line"
              d={paths.line}
              fill="none"
              stroke="currentColor"
              strokeWidth={2}
              vectorEffect="non-scaling-stroke"
            />
          </>
        )}
        {shown.map((mark) => (
          <line
            key={mark.id}
            data-testid="chart-deploy"
            x1={timeX(mark.at, box)}
            x2={timeX(mark.at, box)}
            y2={HEIGHT}
            strokeDasharray="4 3"
            strokeWidth={1.5}
            vectorEffect="non-scaling-stroke"
            className="stroke-tone-info"
          >
            <title>
              {t('healthPage.charts.deploy')} {mark.id} ·{' '}
              {formatTime(new Date(mark.at))}
            </title>
          </line>
        ))}
        {hover ? (
          <line
            x1={timeX(hover.t, box)}
            x2={timeX(hover.t, box)}
            y2={HEIGHT}
            className="stroke-foreground/50"
            vectorEffect="non-scaling-stroke"
          />
        ) : null}
      </svg>
      {samples.length === 0 ? (
        <p className="text-xs text-muted-foreground">{empty}</p>
      ) : null}
      <p className="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
        {typical ? (
          <span>
            {t('healthPage.charts.typical')} {format(typical[0])} -{' '}
            {format(typical[1])}
          </span>
        ) : null}
        {limit ? (
          <span>{t('healthPage.charts.limit', { value: format(limit) })}</span>
        ) : null}
        {shown.length > 0 ? (
          <span className="text-tone-info">
            {t('healthPage.charts.deploy')}:{' '}
            {shown.map((m) => formatTime(new Date(m.at))).join(', ')}
          </span>
        ) : null}
      </p>
    </figure>
  )
}

// ref: 79bb8c631776
