// Shared display labels for MetricName (types/metrics.ts), mirroring
// notificationChannelKind.ts's own label-map shape. Wording follows
// MetricsDashboard.tsx's chart group titles/series labels so a metric
// reads the same way in the alert rule picker as it does on the chart.

import type { MetricName } from '../types/metrics'
import type { ChartUnit } from '../lib/metricChart'

export const METRIC_NAME_LABEL: Record<MetricName, string> = {
  cpu_percent: 'CPU usage (%)',
  memory_usage_bytes: 'Memory usage',
  memory_limit_bytes: 'Memory limit',
  network_rx_bytes: 'Network received',
  network_tx_bytes: 'Network sent',
  disk_read_bytes: 'Disk read',
  disk_write_bytes: 'Disk write',
  container_restart_count: 'Container restarts',
  build_duration_seconds: 'Build duration',
  db_connections_total: 'Database connections in use',
  db_connections_max: 'Database max connections',
  db_cache_hit_percent: 'Database cache hit ratio (%)',
  db_long_running_queries: 'Database long running queries',
}

export const METRIC_UNITS: Partial<Record<MetricName, ChartUnit>> = {
  cpu_percent: 'cpu',
  memory_usage_bytes: 'bytes',
  memory_limit_bytes: 'bytes',
  network_rx_bytes: 'bytes',
  network_tx_bytes: 'bytes',
  disk_read_bytes: 'bytes',
  disk_write_bytes: 'bytes',
  build_duration_seconds: 'seconds',
}

export const METRIC_NAME_OPTIONS: MetricName[] = [
  'cpu_percent',
  'memory_usage_bytes',
  'memory_limit_bytes',
  'network_rx_bytes',
  'network_tx_bytes',
  'disk_read_bytes',
  'disk_write_bytes',
  'container_restart_count',
  'build_duration_seconds',
]
