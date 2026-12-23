import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMetricSeries } from '../queries/metrics'
import { resolveTimeRange } from '../lib/timeRange'
import {
  formatMetricValue,
  mergeMetricSeries,
  type ChartUnit,
} from '../lib/metricChart'
import { chartPalette } from '../lib/chartPalette'
import type { Comparator } from '../types/alerts'
import type { MetricName } from '../types/metrics'
import { LazyMetricChartCard as MetricChartCard } from './LazyMetricChartCard'
import { METRIC_NAME_LABEL, METRIC_NAME_OPTIONS } from './metricName'

const UNITS: Partial<Record<MetricName, ChartUnit>> = {
  cpu_percent: 'cpu',
  memory_usage_bytes: 'bytes',
  memory_limit_bytes: 'bytes',
  network_rx_bytes: 'bytes',
  network_tx_bytes: 'bytes',
  disk_read_bytes: 'bytes',
  disk_write_bytes: 'bytes',
  build_duration_seconds: 'seconds',
}

const CROSSES: Record<Comparator, (v: number, limit: number) => boolean> = {
  '>': (v, l) => v > l,
  '<': (v, l) => v < l,
  '>=': (v, l) => v >= l,
  '<=': (v, l) => v <= l,
}

/** AlertPreviewChart plots the last day of a metric with the threshold being typed. */
export function AlertPreviewChart({
  appName,
  metric,
  comparator,
  threshold,
}: {
  appName: string
  /** The form field, a plain string until a metric is chosen. */
  metric: string | undefined
  comparator: Comparator
  threshold: string | number | undefined
}) {
  const known = METRIC_NAME_OPTIONS.find((option) => option === metric)
  if (!known) return null
  return (
    <Preview
      appName={appName}
      metric={known}
      comparator={comparator}
      threshold={threshold}
    />
  )
}

function Preview({
  appName,
  metric,
  comparator,
  threshold,
}: {
  appName: string
  metric: MetricName
  comparator: Comparator
  threshold: string | number | undefined
}) {
  const { t } = useTranslation('alertSetup')
  // Frozen when mounted so typing does not refetch.
  const [range] = useState(() => resolveTimeRange('24h'))
  const query = useMetricSeries(appName, metric, range)
  const rows = mergeMetricSeries(query.data, undefined)
  const unit = UNITS[metric] ?? 'count'
  const text = String(threshold ?? '').trim()
  const limit = text === '' ? NaN : Number(text)
  const valid = Number.isFinite(limit)
  const crossed = valid
    ? rows.filter(
        (r) => r.primary !== undefined && CROSSES[comparator](r.primary, limit),
      ).length
    : 0
  const label = METRIC_NAME_LABEL[metric]

  return (
    <div className="space-y-1">
      <MetricChartCard
        title={t('preview.title', { label })}
        unit={unit}
        primaryLabel={label}
        primaryColor={chartPalette.primary}
        rows={rows}
        range={range}
        threshold={
          valid
            ? {
                value: limit,
                label: t('preview.threshold', {
                  value: formatMetricValue(unit, limit),
                }),
              }
            : undefined
        }
        isLoading={query.isLoading}
        error={query.error}
      />
      {valid && rows.length > 0 ? (
        <p className="text-xs text-muted-foreground" role="status">
          {t('preview.crossed', { count: crossed, total: rows.length })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 23fb8d7195a6
