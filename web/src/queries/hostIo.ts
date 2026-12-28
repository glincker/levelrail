import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's hostIOResource.
export interface HostIoMetric {
  metric: string
  latest: number
  average: number
  threshold?: number
  warn: boolean
  values: number[]
}

export interface HostIo {
  available: boolean
  metrics: HostIoMetric[]
}

export function useHostIo(nodeId: string) {
  return useQuery({
    queryKey: ['host-io', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<HostIo>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/host-io`,
        {
          signal,
          fallbackMessage: 'fetch disk and network health failed',
        },
      ),
    refetchInterval: 30_000,
    retry: false,
  })
}

// ref: e5952e9e9b18
