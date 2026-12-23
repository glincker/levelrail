// DEV only: CPU and memory history for the online servers of the fleet scenario.
import type { NodeMetricSeries } from '../../types/nodeMetrics'
import { NO_FIXTURE, type AreaRead } from './noFixture'
import { ago, minutes } from './factories'

const SAMPLES = 24
const BASE: Record<string, number> = {
  cpu_percent: 32,
  memory_usage_bytes: 2.4e9,
}

export const serverTrendRead: AreaRead = (data, url) => {
  const id = /^\/api\/v1\/nodes\/([^/]+)\/metrics$/.exec(url.pathname)?.[1]
  const metric = url.searchParams.get('metric') ?? ''
  const base = BASE[metric]
  const node = data.nodes.find((n) => n.node.id === id)?.node
  if (!data.mesh || !base || node?.status !== 'online') return NO_FIXTURE
  const series: NodeMetricSeries = {
    metric,
    resource_count: node.resource_count ?? 0,
    points: Array.from({ length: SAMPLES }, (_, i) => ({
      timestamp: ago(minutes(SAMPLES - i)),
      value: base * (1 + 0.25 * Math.sin((i + node.id.length) / 3)),
      count: 1,
    })),
  }
  return series
}

// ref: 233349e6e91b
