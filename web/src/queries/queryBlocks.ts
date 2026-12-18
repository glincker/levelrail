// Pure helpers that turn a Query result into a dashboard widget and merge it into a doc.
import { newWidgetId } from '@/lib/dashboardGrid'
import type { TimeRangeKey } from '@/lib/timeRange'
import type { CustomDashboard, DashboardWidget } from '@/types/dashboards'

export const QUERY_METRICS = [
  'cpu_percent',
  'memory_usage_bytes',
  'network_rx_bytes',
  'network_tx_bytes',
] as const

/** A pinned block carries no id yet: ids are minted against the target dashboard. */
export type PinnedBlock = Omit<DashboardWidget, 'id'> & { key: string }

export function metricBlock(app: string, metric: string): PinnedBlock {
  return {
    key: `metric:${app}:${metric}`,
    type: 'metric_chart',
    size: 'M',
    target: { kind: 'app', name: app },
    metric,
  }
}

export function changesBlock(app: string): PinnedBlock {
  return {
    key: `changes:${app}`,
    type: 'deploy_timeline',
    size: 'M',
    target: { kind: 'app', name: app },
  }
}

export function addBlock(
  blocks: readonly PinnedBlock[],
  b: PinnedBlock,
): PinnedBlock[] {
  return blocks.some((x) => x.key === b.key) ? [...blocks] : [...blocks, b]
}

export function moveBlock(
  blocks: readonly PinnedBlock[],
  key: string,
  delta: -1 | 1,
): PinnedBlock[] {
  const from = blocks.findIndex((b) => b.key === key)
  const to = from + delta
  if (from < 0 || to < 0 || to >= blocks.length) return [...blocks]
  const next = [...blocks]
  const [item] = next.splice(from, 1)
  if (item) next.splice(to, 0, item)
  return next
}

/** Appends the blocks to existing widgets with fresh unique ids. */
export function mergeBlocks(
  existing: readonly DashboardWidget[],
  blocks: readonly PinnedBlock[],
): DashboardWidget[] {
  const out = [...existing]
  for (const b of blocks) {
    out.push({
      id: newWidgetId(out, b.type),
      type: b.type,
      size: b.size,
      target: b.target,
      metric: b.metric,
    })
  }
  return out
}

export function writableDashboards(
  all: readonly CustomDashboard[] | undefined,
): CustomDashboard[] {
  return (all ?? []).filter((d) => d.editable)
}

export function asRangeKey(since: string): TimeRangeKey {
  return since === '15m' || since === '24h' ? since : '1h'
}

// ref: 74ecf3e0b512
