import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Sparkline } from '@/components/kit'
import { useOnScreen } from '@/hooks/useOnScreen'
import { useNodeMetricSeries } from '../../queries/nodeMetrics'
import type { NodeMetricName } from '../../types/nodeMetrics'

const WINDOW_MS = 6 * 60 * 60 * 1000
const BUCKET_MS = 5 * 60 * 1000

const TRENDS = [
  { metric: 'cpu_percent', label: 'cpu' },
  { metric: 'memory_usage_bytes', label: 'memory' },
  { metric: 'disk_used_bytes', label: 'disk' },
] as const

// Rounded so remounted and duplicate rows share one cache entry.
function trendRange() {
  const to = Math.floor(Date.now() / BUCKET_MS) * BUCKET_MS
  return { from: new Date(to - WINDOW_MS), to: new Date(to), step: '5m' }
}

function Trend({
  nodeId,
  metric,
  label,
  range,
  enabled,
}: {
  nodeId: string
  metric: NodeMetricName
  label: string
  range: ReturnType<typeof trendRange>
  enabled: boolean
}) {
  const { t } = useTranslation('nodes')
  // Metrics need root and telemetry; without them the row keeps a flat dash.
  const { data } = useNodeMetricSeries(nodeId, metric, range, {
    enabled,
    retry: false,
  })
  const values = data?.points.map((p) => p.value) ?? []
  return (
    <span className="flex flex-col text-[0.65rem] text-muted-foreground">
      {label}
      <Sparkline
        values={values}
        width={44}
        height={16}
        ariaLabel={t(values.length > 1 ? 'trend.label' : 'trend.empty', {
          metric: label,
        })}
      />
    </span>
  )
}

/** Last six hours of CPU, memory and disk for one server row. */
export function NodeTrends({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodes')
  const [range] = useState(trendRange)
  const [ref, onScreen] = useOnScreen(false)
  return (
    <span ref={ref} className="flex gap-2">
      {TRENDS.map(({ metric, label }) => (
        <Trend
          key={metric}
          nodeId={nodeId}
          metric={metric}
          label={t(`trend.${label}`)}
          range={range}
          enabled={onScreen}
        />
      ))}
    </span>
  )
}
