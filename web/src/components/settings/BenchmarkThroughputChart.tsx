import { useTranslation } from 'react-i18next'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import type { StepKind, StepPoint } from '../../lib/benchmarkFormat'
import {
  chartSeries,
  chartSlot,
  chartTooltipStyle,
} from '../../lib/chartPalette'

const LATENCY = ['p50', 'p95', 'p99'] as const

const list = (points: StepPoint[], value: (p: StepPoint) => string) =>
  points.map((p) => `${p.step}: ${value(p)}`).join(', ')

const ms = (v: number | undefined) =>
  v === undefined ? 'n/a' : `${v.toFixed(1)} ms`

// Animation is off so the chart never moves for people who asked for reduced motion.
export default function BenchmarkStepCharts({
  kind,
  points,
  title,
}: {
  kind: StepKind
  points: StepPoint[]
  title: string
}) {
  const { t } = useTranslation('resilience', { keyPrefix: 'benchmarks.chart' })
  const hasLatency = points.some((p) => LATENCY.some((k) => p[k] !== undefined))
  const axis = t(kind === 'rate' ? 'offeredRate' : 'concurrency')
  return (
    <figure className="space-y-2">
      <figcaption className="text-sm font-medium">{title}</figcaption>
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            {t('throughput', { axis })}
          </p>
          <div
            role="img"
            aria-label={t(kind === 'rate' ? 'rateAria' : 'aria', {
              title,
              summary: list(points, (p) => String(Math.round(p.rps))),
            })}
            className="h-48 w-full"
          >
            <ResponsiveContainer width="100%" height="100%">
              <BarChart
                data={points}
                margin={{ top: 8, right: 8, bottom: 0, left: 0 }}
              >
                <CartesianGrid vertical={false} stroke="var(--border)" />
                <XAxis
                  dataKey="step"
                  tick={{ fontSize: 11 }}
                  tickLine={false}
                />
                <YAxis tick={{ fontSize: 11 }} tickLine={false} width={48} />
                <Tooltip
                  contentStyle={chartTooltipStyle}
                  formatter={(v) => [`${Math.round(Number(v))} req/s`, title]}
                />
                <Bar
                  dataKey="rps"
                  fill={chartSlot.requests}
                  radius={[3, 3, 0, 0]}
                  isAnimationActive={false}
                />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>
        {hasLatency ? (
          <div className="space-y-1">
            <p className="text-xs text-muted-foreground">
              {t('latency', { axis })}
            </p>
            <div
              role="img"
              aria-label={t('latencyAria', {
                title,
                summary: list(points, (p) =>
                  LATENCY.map((k) => `${k} ${ms(p[k])}`).join(' '),
                ),
              })}
              className="h-48 w-full"
            >
              <ResponsiveContainer width="100%" height="100%">
                <BarChart
                  data={points}
                  margin={{ top: 8, right: 8, bottom: 0, left: 0 }}
                >
                  <CartesianGrid vertical={false} stroke="var(--border)" />
                  <XAxis
                    dataKey="step"
                    tick={{ fontSize: 11 }}
                    tickLine={false}
                  />
                  <YAxis tick={{ fontSize: 11 }} tickLine={false} width={48} />
                  <Tooltip
                    contentStyle={chartTooltipStyle}
                    formatter={(v, name) => [ms(Number(v)), name]}
                  />
                  <Legend wrapperStyle={{ fontSize: 11 }} />
                  {LATENCY.map((k, i) => (
                    <Bar
                      key={k}
                      dataKey={k}
                      fill={chartSeries[i]}
                      radius={[3, 3, 0, 0]}
                      isAnimationActive={false}
                    />
                  ))}
                </BarChart>
              </ResponsiveContainer>
            </div>
          </div>
        ) : null}
      </div>
    </figure>
  )
}
