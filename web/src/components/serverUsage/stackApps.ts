import { formatDateTime } from '@/lib/formatDate'
import type { NodeAppUsageEntry } from '../../types/serverUsage'

export type UsageMetric = 'memory' | 'cpu'

export interface UsageSeries {
  key: string
  label: string
  other: boolean
}

// One row per bucket; apps beyond max are summed into one "other" series.
export function stackApps(
  apps: readonly NodeAppUsageEntry[],
  metric: UsageMetric,
  max: number,
  otherLabel: string,
): { series: UsageSeries[]; rows: Record<string, number | string>[] } {
  const latest = (a: NodeAppUsageEntry) =>
    metric === 'memory' ? a.memory_bytes : a.cpu_percent
  const ranked = [...apps].sort((a, b) => latest(b) - latest(a))
  const series: UsageSeries[] = ranked
    .slice(0, max)
    .map((a, i) => ({ key: `s${i}`, label: a.app, other: false }))
  if (ranked.length > max) {
    series.push({ key: 'other', label: otherLabel, other: true })
  }
  const byTime = new Map<string, Record<string, number>>()
  ranked.forEach((a, i) => {
    const key = i < max ? `s${i}` : 'other'
    for (const p of a[metric]) {
      const row = byTime.get(p.timestamp) ?? {}
      row[key] = (row[key] ?? 0) + p.value
      byTime.set(p.timestamp, row)
    }
  })
  const rows = [...byTime.entries()]
    .sort(([a], [b]) => Date.parse(a) - Date.parse(b))
    .map(([timestamp, values]) => ({
      time: formatDateTime(new Date(timestamp)),
      ...values,
    }))
  return { series, rows }
}

// ref: 87c8a83c104c
