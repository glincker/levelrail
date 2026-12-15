import { useId, useMemo, useState } from 'react'
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipContentProps,
} from 'recharts'
import { useTranslation } from 'react-i18next'
import { formatDate, formatNumber, formatTime } from '../../lib/formatDate'
import { ChartTooltipCard, Swatch } from './ChartTooltipCard'
import {
  allZero,
  integerTicks,
  xTicks,
  type BucketStep,
  type TimeBucket,
} from './chartKitModel'

export interface ChartSeries {
  key: string
  name: string
  color: string
}

const TICK_CLASS = 'fill-muted-foreground text-xs tabular-nums'
const Y_WIDTH = 40

function useTickFormat(step: BucketStep) {
  return (ts: number) =>
    step === 'hour'
      ? formatTime(ts, { timeStyle: 'short' })
      : formatDate(ts, { month: 'short', day: 'numeric' })
}

// Zero filled time buckets as soft areas with an inline, toggleable legend.
export default function TimeAreaChart({
  buckets,
  series,
  step,
  label,
}: Readonly<{
  buckets: TimeBucket[]
  series: ChartSeries[]
  step: BucketStep
  label: string
}>) {
  const { t } = useTranslation('cloudflareHub')
  const uid = useId().replace(/:/g, '')
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set())
  const tickFormat = useTickFormat(step)
  const visible = series.filter((s) => !hidden.has(s.key))
  const max = Math.max(
    0,
    ...buckets.flatMap((b) => visible.map((s) => b[s.key] ?? 0)),
  )
  const yTicks = useMemo(() => integerTicks(max), [max])
  const empty = buckets.length === 0
  const zero =
    !empty &&
    allZero(
      buckets,
      series.map((s) => s.key),
    )

  const toggle = (key: string) =>
    setHidden((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      return next
    })

  const renderTooltip = ({
    active,
    payload,
    label: ts,
  }: TooltipContentProps) => {
    if (!active || !payload?.length) return null
    const title = formatDate(Number(ts), {
      dateStyle: 'medium',
      timeStyle: step === 'hour' ? 'short' : undefined,
    })
    return (
      <ChartTooltipCard
        title={title}
        rows={payload.map((p) => ({
          key: String(p.dataKey),
          name: String(p.name),
          color: String(p.color),
          value: formatNumber(Number(p.value)),
        }))}
      />
    )
  }

  return (
    <figure aria-label={label} className="grid gap-1">
      <div className="flex flex-wrap items-center justify-end gap-1">
        {series.map((s) => {
          const off = hidden.has(s.key)
          return (
            <button
              key={s.key}
              type="button"
              aria-pressed={!off}
              aria-label={t('cache.toggleSeries', { name: s.name })}
              onClick={() => toggle(s.key)}
              className={`flex items-center gap-1.5 rounded px-1.5 py-0.5 text-xs text-muted-foreground hover:text-foreground focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring ${
                off ? 'opacity-50 line-through' : ''
              }`}
            >
              <Swatch color={s.color} />
              {s.name}
            </button>
          )
        })}
      </div>
      {empty || zero ? (
        <p className="grid h-40 place-items-center text-sm text-muted-foreground">
          {empty ? t('cache.chartNoData') : t('cache.chartAllZero')}
        </p>
      ) : (
        <div className="h-52 w-full">
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart
              data={buckets}
              margin={{ top: 6, right: 8, left: 0, bottom: 0 }}
            >
              <defs>
                {series.map((s) => (
                  <linearGradient
                    key={s.key}
                    id={`${uid}-${s.key}`}
                    x1="0"
                    y1="0"
                    x2="0"
                    y2="1"
                  >
                    <stop offset="0%" stopColor={s.color} stopOpacity={0.3} />
                    <stop offset="100%" stopColor={s.color} stopOpacity={0} />
                  </linearGradient>
                ))}
              </defs>
              <CartesianGrid
                vertical={false}
                strokeDasharray="3 4"
                className="stroke-border"
                strokeOpacity={0.6}
              />
              <XAxis
                dataKey="ts"
                type="number"
                scale="time"
                domain={['dataMin', 'dataMax']}
                ticks={xTicks(buckets)}
                tickFormatter={tickFormat}
                axisLine={false}
                tickLine={false}
                tickMargin={8}
                tick={{ className: TICK_CLASS }}
              />
              <YAxis
                ticks={yTicks}
                domain={[0, yTicks[yTicks.length - 1] ?? 1]}
                allowDecimals={false}
                width={Y_WIDTH}
                axisLine={false}
                tickLine={false}
                tickFormatter={(v: number) =>
                  formatNumber(v, { notation: 'compact' })
                }
                tick={{ className: TICK_CLASS }}
              />
              <Tooltip
                content={renderTooltip}
                cursor={{
                  className: 'stroke-border',
                  strokeWidth: 1,
                }}
                isAnimationActive={false}
                offset={12}
              />
              {visible.map((s) => (
                <Area
                  key={s.key}
                  type="monotone"
                  dataKey={s.key}
                  name={s.name}
                  stroke={s.color}
                  strokeWidth={2}
                  fill={`url(#${uid}-${s.key})`}
                  dot={false}
                  activeDot={{
                    r: 4,
                    strokeWidth: 2,
                    className: 'stroke-popover',
                  }}
                  isAnimationActive={false}
                />
              ))}
            </AreaChart>
          </ResponsiveContainer>
        </div>
      )}
    </figure>
  )
}
