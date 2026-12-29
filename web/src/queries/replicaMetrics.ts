// Per replica CPU and memory (GET /api/v1/apps/{name}/metrics?by=replica).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import {
  resolveMetricsRange,
  type MetricsSearch,
} from '../lib/observabilitySearch'
import { pollMs } from '@/lib/pollTier'
import { appKeys } from './apps'

export type ReplicaMetricName = 'cpu_percent' | 'memory_usage_bytes'

export interface ReplicaSeries {
  replica: number
  points: { timestamp: string; value: number }[]
}

export function useReplicaMetrics(
  app: string,
  metric: ReplicaMetricName,
  search: MetricsSearch,
) {
  return useQuery({
    queryKey: [
      ...appKeys.detail(app),
      'replica-metrics',
      metric,
      search.range,
      search.from,
      search.to,
    ],
    queryFn: async ({ signal }): Promise<ReplicaSeries[]> => {
      const range = resolveMetricsRange(search)
      const q = new URLSearchParams({
        by: 'replica',
        metric,
        from: range.from.toISOString(),
        to: range.to.toISOString(),
      })
      if (range.step) q.set('step', range.step)
      const body = await apiRequest<{ replicas?: ReplicaSeries[] }>(
        `/api/v1/apps/${encodeURIComponent(app)}/metrics?${q.toString()}`,
        { fallbackMessage: 'fetch replica metrics', signal },
      )
      return body.replicas ?? []
    },
    refetchInterval: pollMs('active'),
  })
}

// ref: 717974a85ce2
