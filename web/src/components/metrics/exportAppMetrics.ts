import type { MetricName, MetricSeries } from '@/types/metrics'
import type { ExportTable } from '@/components/databases/monitoring/exportMetrics'

// The charted app metrics and their units, which go into the column headers.
export const APP_EXPORT_METRICS: ReadonlyArray<{
  metric: MetricName
  unit: string
}> = [
  { metric: 'cpu_percent', unit: '%' },
  { metric: 'memory_usage_bytes', unit: 'bytes' },
  { metric: 'memory_limit_bytes', unit: 'bytes' },
  { metric: 'network_rx_bytes', unit: 'bytes' },
  { metric: 'network_tx_bytes', unit: 'bytes' },
  { metric: 'disk_read_bytes', unit: 'bytes' },
  { metric: 'disk_write_bytes', unit: 'bytes' },
  { metric: 'build_duration_seconds', unit: 'seconds' },
]

// Joins the series on timestamp; series is in APP_EXPORT_METRICS order.
export function appMetricsTable(series: readonly MetricSeries[]): ExportTable {
  const columns = APP_EXPORT_METRICS.map(({ metric, unit }) => ({
    id: metric,
    label: `${metric} (${unit})`,
  }))
  const byTime = new Map<number, Record<string, number | string>>()
  series.forEach((s, i) => {
    const id = columns[i]?.id
    if (!id) return
    for (const p of s.points) {
      const at = Date.parse(p.timestamp)
      const row = byTime.get(at) ?? { timestamp: new Date(at).toISOString() }
      row[id] = p.value
      byTime.set(at, row)
    }
  })
  const rows = [...byTime.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([, row]) => row)
  return { columns, rows }
}

// ref: 795ceff7b822
