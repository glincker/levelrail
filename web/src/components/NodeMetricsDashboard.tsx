import { useMemo, useState } from 'react'
import { ActivityGlassIcon, InfoGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'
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
// own percentage subtitle (hostLevelSubtitle) instead of the "summed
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
  label: string
  color: string
}

interface NodeChartGroupConfig {
  title: string
  unit: ChartUnit
  primary: NodeSeriesConfig
  secondary?: NodeSeriesConfig
  // Set for a group that reads a real host sample (HostDiskCollector/
  // HostMemoryCollector) rather than a sum of per-container samples:
  // replaces the "summed across N containers" subtitle with this
  // group's own percentage caption, since the two metrics' arithmetic
  // differs (disk: used/total, memory: (total-available)/total).
  hostLevelSubtitle?: (
    rows: { primary?: number; secondary?: number }[],
  ) => string | undefined
}

// No memory_limit_bytes group here (unlike MetricsDashboard.tsx's own
// CHART_GROUPS): the backend rejects that metric for a node query
// outright, see node_metrics.go's nodeSummableMetrics.
const NODE_CHART_GROUPS: NodeChartGroupConfig[] = [
  {
    title: 'CPU',
    unit: 'cpu',
    primary: { metric: 'cpu_percent', label: 'CPU', color: chartSlot.cpu },
  },
  {
    title: 'Memory',
    unit: 'bytes',
    primary: {
      metric: 'memory_usage_bytes',
      label: 'Usage',
      color: chartSlot.cpu,
    },
  },
  {
    title: 'Network I/O',
    unit: 'bytes',
    primary: {
      metric: 'network_rx_bytes',
      label: 'Received',
      color: chartSlot.network,
    },
    secondary: {
      metric: 'network_tx_bytes',
      label: 'Sent',
      color: chartSlot.requests,
    },
  },
  {
    title: 'Disk I/O',
    unit: 'bytes',
    primary: {
      metric: 'disk_read_bytes',
      label: 'Read',
      color: chartSlot.network,
    },
    secondary: {
      metric: 'disk_write_bytes',
      label: 'Write',
      color: chartSlot.requests,
    },
  },
  {
    title: 'Disk space',
    unit: 'bytes',
    hostLevelSubtitle: diskPercentSubtitle,
    primary: {
      metric: 'disk_used_bytes',
      label: 'Used',
      color: chartSlot.memory,
    },
    secondary: {
      metric: 'disk_total_bytes',
      label: 'Total',
      color: chartSlot.disk,
    },
  },
  {
    title: 'Memory (host)',
    unit: 'bytes',
    hostLevelSubtitle: memoryPercentSubtitle,
    primary: {
      metric: 'memory_available_bytes',
      label: 'Available',
      color: chartSlot.memory,
    },
    secondary: {
      metric: 'memory_total_bytes',
      label: 'Total',
      color: chartSlot.disk,
    },
  },
]

function subtitleFor(resourceCount: number | undefined): string | undefined {
  if (resourceCount === undefined) {
    return undefined
  }
  return resourceCount === 1
    ? 'Summed across 1 container'
    : `Summed across ${resourceCount} containers`
}

// diskPercentSubtitle turns the Disk space group's merged rows into a
// "42% used" caption: the used/total lines already show the same fact
// on the chart itself, but a caller glancing at the card title
// shouldn't have to trace two lines to the right edge to get it.
function diskPercentSubtitle(
  rows: { primary?: number; secondary?: number }[],
): string | undefined {
  for (let i = rows.length - 1; i >= 0; i -= 1) {
    const used = rows[i]?.primary
    const total = rows[i]?.secondary
    if (used !== undefined && total !== undefined && total > 0) {
      return `${((used / total) * 100).toFixed(1)}% used`
    }
  }
  return undefined
}

// Memory's primary series is "available" (free), not "used" like disk's,
// so this reports "% available" rather than reusing diskPercentSubtitle's
// used/total framing.
function memoryPercentSubtitle(
  rows: { primary?: number; secondary?: number }[],
): string | undefined {
  for (let i = rows.length - 1; i >= 0; i -= 1) {
    const available = rows[i]?.primary
    const total = rows[i]?.secondary
    if (available !== undefined && total !== undefined && total > 0) {
      return `${((available / total) * 100).toFixed(1)}% available`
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

  const subtitle =
    isLoading || error
      ? undefined
      : group.hostLevelSubtitle
        ? group.hostLevelSubtitle(rows)
        : subtitleFor(primaryQuery.data?.resource_count)

  return (
    <MetricChartCard
      title={group.title}
      unit={group.unit}
      primaryLabel={group.primary.label}
      primaryColor={group.primary.color}
      secondaryLabel={group.secondary?.label}
      secondaryColor={group.secondary?.color}
      rows={rows}
      range={range}
      isLoading={isLoading}
      error={error}
      subtitle={subtitle}
    />
  )
}

export function NodeMetricsDashboard({ nodeId }: { nodeId: string }) {
  const [rangeKey, setRangeKey] = useState<TimeRangeKey>(DEFAULT_TIME_RANGE_KEY)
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
            Node metrics
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            As of {range.to.toLocaleTimeString()}. CPU, memory, and network/disk
            I/O are summed across every app container placed here; disk space
            and host memory are real host readings.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <ViewInGrafanaLink />
          <TimeRangeControls
            rangeKey={rangeKey}
            onRangeChange={setRangeKey}
            onRefresh={() => {
              setRefreshNonce((n) => n + 1)
            }}
          />
        </div>
      </div>

      <div className="mt-4 grid grid-cols-1 gap-4 md:grid-cols-2">
        {NODE_CHART_GROUPS.map((group) => (
          <NodeChartCard
            key={group.title}
            nodeId={nodeId}
            group={group}
            range={range}
          />
        ))}
      </div>

      <Alert className="mt-4">
        <InfoGlassIcon className="text-tone-info" size="1.4em" />
        <AlertTitle>What this is, and isn't</AlertTitle>
        <AlertDescription>
          <p>
            The CPU, Memory, Network I/O, and Disk I/O charts sum every app
            container's own collected stats for everything placed on this node.
            They are not a read of the host machine's actual free or total
            memory and CPU, so there is no real capacity ceiling to compare
            against there. Disk space and Memory (host) are the exceptions: real
            readings of the host filesystem and host memory, not a per-container
            sum. Both are only real for this node when it's the one running the
            control plane process itself, not a remote node in a multi-node
            fleet.
          </p>
          <p className="mt-2">
            Databases placed on this node aren&apos;t included in this sum: they
            have their own per-database Metrics/Logs views now, but this
            node-level total still only adds up app service containers.
          </p>
        </AlertDescription>
      </Alert>
    </section>
  )
}
