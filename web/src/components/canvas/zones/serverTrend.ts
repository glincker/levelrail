import { useQuery } from '@tanstack/react-query'
import { pollMs } from '../../../lib/pollTier'
import {
  fetchNodeMetricSeries,
  nodeMetricKeys,
} from '../../../queries/nodeMetrics'
import type { NodeMetricName } from '../../../types/nodeMetrics'

const envNumber = (raw: unknown, fallback: number) => {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

const WINDOW_MINUTES = envNumber(import.meta.env.VITE_SERVER_TREND_MINUTES, 60)
const POINTS = envNumber(import.meta.env.VITE_SERVER_TREND_POINTS, 30)

// Range is computed per fetch so the query key stays stable between polls.
export function useServerTrend(nodeId: string, metric: NodeMetricName) {
  const query = useQuery({
    queryKey: [...nodeMetricKeys.all(nodeId), 'trend', metric, WINDOW_MINUTES],
    queryFn: ({ signal }) => {
      const to = new Date()
      return fetchNodeMetricSeries(
        nodeId,
        metric,
        {
          from: new Date(to.getTime() - WINDOW_MINUTES * 60_000),
          to,
          step: `${Math.max(1, Math.round((WINDOW_MINUTES * 60) / POINTS))}s`,
        },
        signal,
      )
    },
    retry: false,
    refetchInterval: pollMs('idle'),
  })
  return (query.data?.points ?? []).map((p) => p.value)
}

// ref: bd47967903cc
