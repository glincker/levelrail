import { useTranslation } from 'react-i18next'
import {
  Area,
  AreaChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { formatDate, formatNumber, formatTime } from '../../../lib/formatDate'
import { chartPalette } from '../../../lib/chartPalette'
import type {
  AnalyticsPoint,
  AnalyticsStep,
} from '../../../queries/cloudflareCache'

const TICK_GAP = 24

// Requests against the cached share of them, one area each.
export default function AnalyticsChart({
  series,
  step,
}: Readonly<{ series: AnalyticsPoint[]; step: AnalyticsStep }>) {
  const { t } = useTranslation('cloudflareHub')
  const tick = (iso: string) =>
    step === 'hour'
      ? formatTime(iso, { timeStyle: 'short' })
      : formatDate(iso, { month: 'short', day: 'numeric' })
  return (
    <figure aria-label={t('cache.chartLabel')} className="grid gap-2">
      <div className="h-56 w-full">
        <ResponsiveContainer width="100%" height="100%">
          <AreaChart
            data={series}
            margin={{ top: 6, right: 8, left: 0, bottom: 0 }}
          >
            <XAxis
              dataKey="t"
              tick={{ fontSize: 12 }}
              tickFormatter={tick}
              minTickGap={TICK_GAP}
              stroke="currentColor"
              className="text-muted-foreground"
            />
            <YAxis
              tick={{ fontSize: 12 }}
              width={48}
              tickFormatter={(v: number) =>
                formatNumber(v, { notation: 'compact' })
              }
              stroke="currentColor"
              className="text-muted-foreground"
            />
            <Tooltip
              labelFormatter={(l) =>
                formatDate(typeof l === 'string' ? l : '', {
                  dateStyle: 'medium',
                  timeStyle: step === 'hour' ? 'short' : undefined,
                })
              }
              formatter={(v, name) => [formatNumber(Number(v)), String(name)]}
            />
            <Area
              type="monotone"
              dataKey="requests"
              name={t('cache.requests')}
              stroke={chartPalette.primary}
              fill={chartPalette.primary}
              fillOpacity={0.15}
              isAnimationActive={false}
            />
            <Area
              type="monotone"
              dataKey="cached_requests"
              name={t('cache.cachedRequests')}
              stroke={chartPalette.success}
              fill={chartPalette.success}
              fillOpacity={0.25}
              isAnimationActive={false}
            />
          </AreaChart>
        </ResponsiveContainer>
      </div>
      <figcaption className="flex gap-4 text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="size-2 rounded-full bg-[var(--chart-series-1)]"
          />
          {t('cache.requests')}
        </span>
        <span className="flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="size-2 rounded-full bg-[var(--chart-series-3)]"
          />
          {t('cache.cachedRequests')}
        </span>
      </figcaption>
    </figure>
  )
}

// ref: 82dff344f3e6
