import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Skeleton } from '@/components/ui/skeleton'
import { formatSize } from '../../lib/format'
import { ApiError } from '../../lib/apiError'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'
import { useMetricSeries } from '../../queries/metrics'
import type { MetricPoint } from '../../types/metrics'
import { InfoTip } from '../kit/InfoTip'
import type { TimeSample } from '../kit/sparkPath'
import { HealthChart, type DeployMark } from './HealthChart'
import { useDayRange } from './useDayRange'

const MAX_POINTS = 120
const HOUR_MS = 60 * 60 * 1000
// Sources that restart or stop a container without releasing anything.
const NOT_A_RELEASE = new Set(['restart', 'start', 'stop'])

const samplesOf = (points?: MetricPoint[]): TimeSample[] =>
  (points ?? []).map((p) => ({ t: Date.parse(p.timestamp), v: p.value }))

function rangeOf(points?: MetricPoint[]): [number, number] | undefined {
  if (!points?.length) return undefined
  const values = points.map((p) => p.value)
  return [Math.min(...values), Math.max(...values)]
}

// Restart events are one sample each, so an hour's bar is how many fell in it.
function perHour(points: MetricPoint[]): TimeSample[] {
  const buckets = new Map<number, number>()
  for (const p of points) {
    const hour = Math.floor(Date.parse(p.timestamp) / HOUR_MS) * HOUR_MS
    buckets.set(hour, (buckets.get(hour) ?? 0) + 1)
  }
  return [...buckets].map(([t, v]) => ({ t, v }))
}

/** CPU, memory and restarts over 24 hours, with the probes as the fourth tile. */
export function HealthCharts({
  app,
  asleepSince,
  children,
}: Readonly<{ app: string; asleepSince?: string; children: ReactNode }>) {
  const { t } = useTranslation('settingsKit')
  const range = useDayRange()
  const sampled = { ...range, maxPoints: MAX_POINTS }
  const cpu = useMetricSeries(app, 'cpu_percent', {
    ...sampled,
    compare: true,
  })
  const memory = useMetricSeries(app, 'memory_usage_bytes', {
    ...sampled,
    compare: true,
  })
  const limit = useMetricSeries(app, 'memory_limit_bytes', sampled)
  const restarts = useMetricSeries(app, 'container_restart_count', range)
  const { data: attempts } = useQuery(deployAttemptsQueryOptions(app))

  const from = range.from.getTime()
  const to = range.to.getTime()
  const marks: DeployMark[] = (attempts ?? [])
    .filter((a) => !NOT_A_RELEASE.has(a.source ?? ''))
    .map((a) => ({ id: a.id, at: Date.parse(a.started_at) }))
  const shared = {
    from,
    to,
    marks,
    asleepFrom: asleepSince ? Date.parse(asleepSince) : undefined,
    empty: t('healthPage.charts.empty'),
  }
  const percent = (v: number) => `${v.toFixed(v < 10 ? 1 : 0)}%`
  const lastOf = (points: MetricPoint[] | undefined) =>
    points?.[points.length - 1]?.value
  const cpuNow = lastOf(cpu.data?.points)
  const memoryNow = lastOf(memory.data?.points)
  const restartCount = restarts.data?.points.length ?? 0
  const error = cpu.error ?? memory.error

  return (
    <section aria-labelledby="health-charts" className="space-y-2">
      <h2
        id="health-charts"
        className="flex items-center gap-1.5 text-sm font-semibold"
      >
        {t('healthPage.charts.title')}
        <InfoTip>{t('healthPage.charts.tip')}</InfoTip>
      </h2>
      {error ? (
        <p role="alert" className="text-sm text-muted-foreground">
          {error instanceof ApiError && error.status === 501
            ? error.message
            : t('healthPage.charts.failed')}
        </p>
      ) : null}
      <div className="grid items-start gap-3 lg:grid-cols-2">
        {error ? null : cpu.isPending || memory.isPending ? (
          <>
            <Skeleton className="h-44" />
            <Skeleton className="h-44" />
          </>
        ) : (
          <>
            <HealthChart
              {...shared}
              title={t('healthPage.charts.restarts')}
              tone={restartCount > 0 ? 'danger' : 'success'}
              samples={perHour(restarts.data?.points ?? [])}
              bars
              format={(v) => String(Math.round(v))}
              headline={String(restartCount)}
              empty={t('healthPage.charts.noRestarts')}
            />
            <HealthChart
              {...shared}
              title={t('healthPage.charts.cpu')}
              tone="accent"
              samples={samplesOf(cpu.data?.points)}
              typical={rangeOf(cpu.data?.previous_points)}
              format={percent}
              headline={cpuNow === undefined ? '-' : percent(cpuNow)}
            />
            <HealthChart
              {...shared}
              title={t('healthPage.charts.memory')}
              tone="info"
              samples={samplesOf(memory.data?.points)}
              typical={rangeOf(memory.data?.previous_points)}
              limit={lastOf(limit.data?.points) || undefined}
              format={formatSize}
              headline={memoryNow === undefined ? '-' : formatSize(memoryNow)}
            />
          </>
        )}
        {children}
      </div>
    </section>
  )
}

// ref: ec4bc52ce679
