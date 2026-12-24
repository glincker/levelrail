import { useTranslation } from 'react-i18next'
import { formatMetricValue, type ChartUnit } from '../lib/metricChart'
import type { MetricsSearch } from '../lib/observabilitySearch'
import {
  useReplicaMetrics,
  type ReplicaMetricName,
  type ReplicaSeries,
} from '../queries/replicaMetrics'

// Hidden for single replica apps: the API only returns series when replicas are stored one by one.
export function ReplicaMetricsCard({
  appName,
  search,
}: {
  appName: string
  search: MetricsSearch
}) {
  const { t } = useTranslation('observability')
  const cpu = useReplicaMetrics(appName, 'cpu_percent', search)
  const memory = useReplicaMetrics(appName, 'memory_usage_bytes', search)
  const error = cpu.error ?? memory.error
  if (!error && !cpu.data?.length && !memory.data?.length) return null

  return (
    <section className="rounded-2xl border border-border bg-card p-4">
      <h2 className="text-sm font-semibold">{t('replicas.title')}</h2>
      <p className="text-xs text-muted-foreground">{t('replicas.subtitle')}</p>
      {error && (
        <p role="alert" className="mt-3 text-sm text-destructive">
          {error.message}
        </p>
      )}
      <div className="mt-3 grid grid-cols-1 gap-4 @2xl:grid-cols-2">
        <ReplicaList
          metric="cpu_percent"
          unit="percent"
          series={cpu.data ?? []}
        />
        <ReplicaList
          metric="memory_usage_bytes"
          unit="bytes"
          series={memory.data ?? []}
        />
      </div>
    </section>
  )
}

function ReplicaList({
  metric,
  unit,
  series,
}: {
  metric: ReplicaMetricName
  unit: ChartUnit
  series: ReplicaSeries[]
}) {
  const { t } = useTranslation('observability')
  if (series.length === 0) return null
  // One scale for every replica, so the outlier stands out.
  const peak = Math.max(
    1,
    ...series.flatMap((s) => s.points.map((p) => p.value)),
  )
  const label =
    metric === 'cpu_percent' ? t('replicas.cpu') : t('replicas.memory')
  return (
    <div>
      <h3 className="text-xs font-medium text-muted-foreground">{label}</h3>
      <ul className="mt-1 space-y-1">
        {series.map((s) => (
          <li
            key={s.replica}
            className="flex items-center justify-between gap-3 rounded-lg border border-border px-3 py-2"
          >
            <span className="text-xs">
              {t('replicas.replica', { index: s.replica })}
            </span>
            <span className="ml-auto text-sm font-semibold tabular-nums">
              {formatMetricValue(
                unit,
                s.points[s.points.length - 1]?.value ?? 0,
              )}
            </span>
            <svg
              viewBox="0 0 100 32"
              preserveAspectRatio="none"
              className="h-8 w-28 shrink-0"
              aria-hidden="true"
            >
              <polyline
                points={s.points
                  .map(
                    (p, i) =>
                      `${(i / Math.max(1, s.points.length - 1)) * 100},${30 - (p.value / peak) * 28}`,
                  )
                  .join(' ')}
                className="fill-none stroke-primary stroke-2"
              />
            </svg>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: cba4ba296c17
