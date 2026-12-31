import { useTranslation } from 'react-i18next'
import {
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { formatDateTime, formatNumber } from '@/lib/formatDate'
import { chartPalette, chartTooltipStyle } from '../../lib/chartPalette'
import type { QueueHistoryPoint } from '../../types/appQueues'

const TICK_CLASS = 'fill-muted-foreground text-xs tabular-nums'

const stamp = (at: number) =>
  formatDateTime(new Date(at), { dateStyle: 'short', timeStyle: 'short' })

function Chart({
  data,
  label,
  series,
}: Readonly<{
  data: object[]
  label: string
  series: { key: string; name: string; color: string }[]
}>) {
  return (
    <figure aria-label={label} className="h-40 w-full">
      <ResponsiveContainer width="100%" height="100%">
        <LineChart
          data={data}
          margin={{ top: 4, right: 8, left: 0, bottom: 0 }}
        >
          <CartesianGrid
            vertical={false}
            strokeDasharray="3 4"
            className="stroke-border"
          />
          <XAxis
            dataKey="ts"
            type="number"
            scale="time"
            domain={['dataMin', 'dataMax']}
            tickFormatter={stamp}
            minTickGap={32}
            tick={{ className: TICK_CLASS }}
          />
          <YAxis
            allowDecimals={false}
            width={40}
            tickFormatter={(v: number) =>
              formatNumber(v, { notation: 'compact' })
            }
            tick={{ className: TICK_CLASS }}
          />
          <Tooltip
            contentStyle={chartTooltipStyle}
            labelFormatter={(v) => stamp(Number(v))}
            isAnimationActive={false}
          />
          <Legend />
          {/* No connectNulls: a missing reading is a gap, never zero. */}
          {series.map((s) => (
            <Line
              key={s.key}
              dataKey={s.key}
              name={s.name}
              stroke={s.color}
              strokeWidth={2}
              dot={{ r: 1 }}
              isAnimationActive={false}
            />
          ))}
        </LineChart>
      </ResponsiveContainer>
    </figure>
  )
}

export default function QueueHistoryChart({
  points,
}: Readonly<{ points: QueueHistoryPoint[] }>) {
  const { t } = useTranslation('appQueues')
  const data = points.map((p) => ({ ...p, ts: Date.parse(p.at) }))
  return (
    <div className="space-y-2">
      <Chart
        data={data}
        label={t('history.depth')}
        series={[
          {
            key: 'waiting',
            name: t('history.waiting'),
            color: chartPalette.primary,
          },
          {
            key: 'active',
            name: t('history.active'),
            color: chartPalette.success,
          },
          {
            key: 'failed',
            name: t('history.failed'),
            color: chartPalette.danger,
          },
        ]}
      />
      <Chart
        data={data}
        label={t('history.age')}
        series={[
          {
            key: 'oldest_waiting_seconds',
            name: t('history.age'),
            color: chartPalette.warning,
          },
        ]}
      />
    </div>
  )
}

// ref: 27553df608ad
