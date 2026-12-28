import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { HostIoMetric } from './hostIo'

// Matches internal/api's gpuMetricsResource.
export interface GpuMetrics {
  available: boolean
  metrics: HostIoMetric[]
  processes: { container: string; vram_mib: number }[]
}

export function useGpuMetrics(nodeId: string) {
  return useQuery({
    queryKey: ['gpu-metrics', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<GpuMetrics>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/gpu-metrics`,
        { signal, fallbackMessage: 'fetch GPU readings failed' },
      ),
    refetchInterval: (query) => (query.state.data?.available ? 30_000 : false),
    retry: false,
  })
}

// ref: f1a9264bce0c
