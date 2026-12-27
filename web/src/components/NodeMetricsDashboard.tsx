import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatTime } from '@/lib/formatDate'
import { ActivityGlassIcon } from '@thesvg/ui-react'
import { InfoTip } from './kit/InfoTip'
import { LazyMetricChartCard as MetricChartCard } from './LazyMetricChartCard'
import { TimeRangeControls } from './TimeRangeControls'
import { ViewInGrafanaLink } from './ViewInGrafanaLink'
import { useNodeMetricSeries } from '../queries/nodeMetrics'
import type { NodeMetricName } from '../types/nodeMetrics'
import { type ChartUnit, useMergedChartQuery } from '../lib/metricChart'
import { chartSlot } from '../lib/chartPalette'
import {
  DEFAULT_TIME_RANGE_KEY,
  resolveTimeRange,
  type ResolvedTimeRange,
  type TimeRangeKey,
} from '../lib/timeRange'

// Node-level metrics section for routes/nodes/$id.tsx, backed by real
// data from GET /api/v1/nodes/{id}/metrics
// (internal/api/node_metrics.go). Read that handler's doc comment
// before touching this file: most charts below are the *sum* of this
// node's already-collected per-container samples
// (internal/telemetry/collector.go) for every app service currently
// placed on it, not a read of the host machine's real free/total memory
// or CPU. Disk space and Memory (host) are the exceptions, genuine host
// readings (hostdisk.go/hostmemory.go), which is why they carry their
// own percentage subtitle (hostPercent) instead of the "summed
// across N containers" one.
//
// Deliberately its own component, not MetricsDashboard reused wholesale:
// the two differ enough in what they fetch (a different endpoint and
// cache-key shape, queries/nodeMetrics.ts vs queries/metrics.ts), what
// metrics they can honestly show (no memory_limit_bytes here, see
// node_metrics.go), and what they can overlay (no deploy markers,
// deploys are an app-scoped concept) that one generic component
// covering both would need more branching than either component's own
// body now has. What genuinely is shared, chart rendering and value
// formatting, lives in components/MetricChartCard.tsx and
// lib/metricChart.ts and is used by both this file and
// MetricsDashboard.tsx, so the recharts tree itself isn't duplicated a
// second time.

interface NodeSeriesConfig {
  metric: NodeMetricName
  labelKey: string
  color: string
}

interface NodeChartGroupConfig {
  titleKey: string
  unit: ChartUnit
  primary: NodeSeriesConfig
  secondary?: NodeSeriesConfig
  // Set for a group that reads a real host sample (HostDiskCollector/
  // HostMemoryCollector) rather than a sum of per-container samples:
  // replaces the "summed across N containers" subtitle with this
  // group's own percentage caption, since the two metrics' arithmetic
  // differs (disk: used/total, memory: (total-available)/total).
  hostPercent?: 'used' | 'available'
}

// No memory_limit_bytes group here (unlike MetricsDashboard.tsx's own
// CHART_GROUPS): the backend rejects that metric for a node query
// outright, see node_metrics.go's nodeSummableMetrics.
const NODE_CHART_GROUPS: NodeChartGroupConfig[] = [
  {
    titleKey: 'charts.cpu',
    unit: 'cpu',
    primary: {
      metric: 'cpu_percent',
      labelKey: 'series.CPU',
      color: chartSlot.cpu,
    },
  },
  {
    titleKey: 'charts.memory',
    unit: 'bytes',
    primary: {
      metric: 'memory_usage_bytes',
      labelKey: 'series.usage',
      color: chartSlot.cpu,
    },
  },
  {
    titleKey: 'charts.network',
    unit: 'bytes',
    primary: {
      metric: 'network_rx_bytes',
      labelKey: 'series.received',
      color: chartSlot.network,
    },
    secondary: {
      metric: 'network_tx_bytes',
      labelKey: 'series.sent',
      color: chartSlot.requests,
    },
  },
  {
    titleKey: 'charts.disk',
    unit: 'bytes',
    primary: {
      metric: 'disk_read_bytes',
      labelKey: 'series.read',
      color: chartSlot.network,
    },
    secondary: {
      metric: 'disk_write_bytes',
      labelKey: 'series.write',
      color: chartSlot.requests,
    },
  },
  {
    titleKey: 'nodeMetrics.diskSpace',
    unit: 'bytes',
    hostPercent: 'used',
    primary: {
      metric: 'disk_used_bytes',
      labelKey: 'nodeMetrics.used',
      color: chartSlot.memory,
    },
    secondary: {
      metric: 'disk_total_bytes',
      labelKey: 'nodeMetrics.total',
      color: chartSlot.disk,
    },
  },
  {
    titleKey: 'nodeMetrics.hostMemory',
    unit: 'bytes',
    hostPercent: 'available',
    primary: {
      metric: 'memory_available_bytes',
      labelKey: 'nodeMetrics.available',
      color: chartSlot.memory,
    },
    secondary: {
      metric: 'memory_total_bytes',
      labelKey: 'nodeMetrics.total',
      color: chartSlot.disk,
    },
  },
]

// Latest primary as a share of the secondary (total) series.
function latestPercent(
  rows: { primary?: number; secondary?: number }[],
): string | undefined {
  for (let i = rows.length - 1; i >= 0; i -= 1) {
    const part = rows[i]?.primary
    const total = rows[i]?.secondary
    if (part !== undefined && total !== undefined && total > 0) {
      return ((part / total) * 100).toFixed(1)
    }
  }
  return undefined
}

function NodeChartCard({
  nodeId,
  group,
  range,
}: {
  nodeId: string
  group: NodeChartGroupConfig
  range: ResolvedTimeRange
}) {
  const primaryQuery = useNodeMetricSeries(nodeId, group.primary.metric, range)
  // Rules of hooks: called unconditionally regardless of `secondary`,
  // the same pattern MetricsDashboard.tsx's own ChartCard uses, so
  // `enabled` (not a conditional hook call) is what actually skips the
  // request for single-series cards like CPU/Memory here.
  const secondaryQuery = useNodeMetricSeries(
    nodeId,
    group.secondary?.metric ?? group.primary.metric,
    range,
    { enabled: Boolean(group.secondary) },
  )

  const { rows, isLoading, error } = useMergedChartQuery(
    primaryQuery,
    secondaryQuery,
    Boolean(group.secondary),
  )

  const { t } = useTranslation('observability')
  const resourceCount = primaryQuery.data?.resource_count
  const percent = group.hostPercent ? latestPercent(rows) : undefined
  const hostSummary = percent
    ? t(
        group.hostPercent === 'used'
          ? 'nodeMetrics.percentUsed'
          : 'nodeMetrics.percentAvailable',
        { percent },
      )
    : undefined
  const containerSummary =
    resourceCount === undefined
      ? undefined
      : t('nodeMetrics.summed', { count: resourceCount })
  const summed =
    isLoading || error
      ? undefined
      : group.hostPercent
        ? hostSummary
        : containerSummary
  const emptyReason =
    isLoading || error || rows.length > 0
      ? undefined
      : group.hostPercent
        ? t('chart.noHostData')
        : resourceCount === 0
          ? t('chart.noContainers')
          : undefined
  // CPU is in percent of one core, so a sum can pass 100.
  const unitNote = group.unit === 'cpu' ? t('charts.cpuUnit') : undefined
  const subtitle =
    emptyReason ?? ([summed, unitNote].filter(Boolean).join(' · ') || undefined)

  return (
    <MetricChartCard
      title={t(group.titleKey)}
      unit={group.unit}
      primaryLabel={t(group.primary.labelKey)}
      primaryColor={group.primary.color}
      secondaryLabel={group.secondary ? t(group.secondary.labelKey) : undefined}
      secondaryColor={group.secondary?.color}
      rows={rows}
      range={range}
      isLoading={isLoading}
      error={error}
      subtitle={subtitle}
    />
  )
}

export function NodeMetricsDashboard({
  nodeId,
  rangeKey = DEFAULT_TIME_RANGE_KEY,
  onRangeChange,
}: {
  nodeId: string
  rangeKey?: TimeRangeKey
  onRangeChange: (next: TimeRangeKey) => void
}) {
  const { t } = useTranslation('observability')
  // Bumped by the Refresh button to recompute "now" without changing
  // rangeKey, the exact same refetch-loop-avoidance reasoning
  // MetricsDashboard.tsx's own header comment gives.
  const [refreshNonce, setRefreshNonce] = useState(0)
  const range = useMemo(
    () => resolveTimeRange(rangeKey),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rangeKey, refreshNonce],
  )

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <ActivityGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('nodeMetrics.title')}
            <InfoTip label={t('nodeMetrics.aboutLabel')}>
              {t('nodeMetrics.about')}
            </InfoTip>
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('nodeMetrics.asOf', { time: formatTime(range.to) })}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <ViewInGrafanaLink />
          <TimeRangeControls
            rangeKey={rangeKey}
            onRangeChange={onRangeChange}
            onRefresh={() => {
              setRefreshNonce((n) => n + 1)
            }}
          />
        </div>
      </div>

      <div className="mt-4 grid grid-cols-1 gap-4 md:grid-cols-2">
        {NODE_CHART_GROUPS.map((group) => (
          <NodeChartCard
            key={group.titleKey}
            nodeId={nodeId}
            group={group}
            range={range}
          />
        ))}
      </div>
    </section>
  )
}
