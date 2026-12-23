import type { MetricName } from '@/types/metrics'
import type { LogAlertDefaults } from '@/components/CreateLogAlertDialog'
import { METRIC_NAME_OPTIONS } from '@/components/metricName'
import type { AlertRuleFormInput } from '@/lib/alertRuleForm'

/** Values a query result hands to the create-alert dialog; nothing is saved. */
export type MetricAlertPrefill = Pick<
  AlertRuleFormInput,
  'name' | 'kind' | 'metric' | 'comparator' | 'threshold'
>

const P95 = 0.95

// Nearest-rank p95 of the visible window; null when there is nothing to read.
export function p95(values: number[]): number | null {
  const finite = values.filter((v) => Number.isFinite(v))
  if (finite.length === 0) return null
  const sorted = [...finite].sort((a, b) => a - b)
  return sorted[Math.max(0, Math.ceil(P95 * sorted.length) - 1)] ?? null
}

// Large values (bytes) round to whole numbers, small ones keep one decimal.
export function roundThreshold(v: number): number {
  return Math.abs(v) >= 100 ? Math.round(v) : Math.round(v * 10) / 10
}

export function metricAlertPrefill(
  app: string,
  metric: string,
  values: number[],
): { appName: string; values: MetricAlertPrefill } | null {
  const known: MetricName | undefined = METRIC_NAME_OPTIONS.find(
    (m) => m === metric,
  )
  const top = p95(values)
  if (!app || !known || top === null) return null
  return {
    appName: app,
    values: {
      name: `${app}-${known.replace(/_/g, '-')}`,
      kind: 'threshold',
      metric: known,
      comparator: '>',
      threshold: roundThreshold(top),
    },
  }
}

// Log rules are per app: a cross-app result only qualifies when one app owns every row.
export function logAlertPrefill(
  rows: { app: string }[],
  q: string,
  level: string,
  name: (app: string) => string,
): { appName: string; defaults: LogAlertDefaults } | null {
  const apps = new Set(rows.map((r) => r.app))
  if (apps.size !== 1) return null
  const [appName] = [...apps]
  if (!appName) return null
  return { appName, defaults: { name: name(appName), query: q, level } }
}

// ref: 993819152269
