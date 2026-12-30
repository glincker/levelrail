import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useDatabaseMetricSeries } from '../queries/databaseMetrics'
import { useFleetResourceUsage } from '../queries/fleetResourceUsage'
import { useMetricSeries } from '../queries/metrics'
import { useNodeCapacity } from '../queries/nodeCapacity'
import { useNodeListOptional } from '../queries/nodes'
import { formatMetricValue } from '../lib/metricChart'
import { resolveTimeRange } from '../lib/timeRange'
import type { MetricPoint } from '../types/metrics'
import { usageStats } from '../lib/usageStats'
import { builtInHostUsage } from './nodes/localNodeRow'

const MIB = 1_048_576

interface Props {
  dimension: 'memory' | 'cpu'
  /** The typed limit: MiB for memory, cores for CPU. */
  value: string
  nodeId?: string
}

const METRIC = {
  memory: 'memory_usage_bytes',
  cpu: 'cpu_percent',
} as const

export function AppLimitBar({
  appName,
  ...props
}: Readonly<Props & { appName: string }>) {
  const [range] = useState(() => resolveTimeRange('7d'))
  const series = useMetricSeries(appName, METRIC[props.dimension], range)
  return (
    <LimitBar
      {...props}
      points={series.data?.points}
      warnedBelowNow={props.dimension === 'memory'}
    />
  )
}

export function DatabaseLimitBar({
  databaseName,
  ...props
}: Readonly<Props & { databaseName: string }>) {
  const [range] = useState(() => resolveTimeRange('7d'))
  const series = useDatabaseMetricSeries(
    databaseName,
    METRIC[props.dimension],
    range,
  )
  return <LimitBar {...props} points={series.data?.points} />
}

// A node is read only once known, so no request goes out without an id.
function ServerFree({ nodeId }: Readonly<{ nodeId?: string }>) {
  const node = useNodeListOptional().data?.find((n) =>
    nodeId ? n.id === nodeId : n.is_local,
  )
  if (node) return <NodeFree id={node.id} />
  return nodeId ? null : <HostFree />
}

function NodeFree({ id }: Readonly<{ id: string }>) {
  const data = useNodeCapacity(id).data
  return (
    <FreeText
      bytes={
        data?.has_reading
          ? data.status.metrics.find((m) => m.name === 'memory')?.free
          : undefined
      }
    />
  )
}

// A single-server install has no node row, so its totals come from the usage feed.
function HostFree() {
  const nodes = useFleetResourceUsage().data?.nodes ?? []
  return <FreeText bytes={builtInHostUsage(nodes)?.memory_available_bytes} />
}

function FreeText({ bytes }: Readonly<{ bytes?: number }>) {
  const { t } = useTranslation('resources', {
    keyPrefix: 'limitBar',
    useSuspense: false,
  })
  if (bytes === undefined) return null
  return t('free', { free: formatMetricValue('bytes', bytes) })
}

function LimitBar({
  dimension,
  value,
  nodeId,
  points,
  warnedBelowNow = false,
}: Readonly<Props & { points?: MetricPoint[]; warnedBelowNow?: boolean }>) {
  const { t } = useTranslation('resources', {
    keyPrefix: 'limitBar',
    useSuspense: false,
  })
  const stats = usageStats(points ?? [])
  const now = points?.[points.length - 1]?.value
  if (!stats || now === undefined) return null

  const memory = dimension === 'memory'
  const unit = memory ? 'bytes' : 'cpu'
  // cpu_percent counts 100 per core.
  const typed = Number(value) > 0 ? Number(value) * (memory ? MIB : 100) : 0
  const scale = Math.max(stats.peak, typed, now) * 1.1
  const at = (v: number) => (v / scale) * 100
  const show = (v: number) => formatMetricValue(unit, v)

  return (
    <div className="space-y-1">
      <svg
        viewBox="0 0 100 8"
        preserveAspectRatio="none"
        className="h-2 w-full"
        aria-hidden="true"
      >
        <rect width="100" height="8" className="fill-muted" />
        <rect
          width={at(stats.peak)}
          height="8"
          className="fill-muted-foreground/40"
        />
        <rect width={at(now)} height="8" className="fill-primary" />
        {typed > 0 ? (
          <rect
            x={at(typed)}
            width="1"
            height="8"
            className="fill-foreground"
          />
        ) : null}
      </svg>
      <p className="text-xs text-muted-foreground">
        {t('line', { now: show(now), peak: show(stats.peak) })}{' '}
        {typed > 0 ? t('limit', { limit: show(typed) }) : null}{' '}
        {memory ? <ServerFree nodeId={nodeId} /> : null}
      </p>
      {/* Below current use may already be the editor's own warning. */}
      {typed > 0 && typed < stats.peak && !(warnedBelowNow && typed < now) ? (
        <p role="status" className="text-xs text-tone-warning">
          {t(memory ? 'belowPeakMemory' : 'belowPeakCpu', {
            peak: show(stats.peak),
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 6d1f5549bc3a
