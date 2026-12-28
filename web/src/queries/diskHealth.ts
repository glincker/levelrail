import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's diskHealthResource.
export interface DiskReading {
  at: string
  reallocated?: number
  pending?: number
  media_errors?: number
  percent_used?: number
  celsius?: number
}

export interface DiskHistory {
  disk: string
  rising: string[]
  self_test?: string
  readings: DiskReading[]
}

export interface DiskHealth {
  can_test: boolean
  disks: DiskHistory[]
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/disk-health`

export function useDiskHealth(nodeId: string, poll = true) {
  return useQuery({
    queryKey: ['disk-health', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<DiskHealth>(path(nodeId), {
        signal,
        fallbackMessage: 'fetch disk health failed',
      }),
    refetchInterval: poll ? 60_000 : false,
    retry: false,
  })
}

export function useStartSelfTest(nodeId: string) {
  return useApiMutation({
    fn: ({ disk, kind }: { disk: string; kind: 'short' | 'long' }) =>
      apiRequest(`${path(nodeId)}/${encodeURIComponent(disk)}/self-test`, {
        method: 'POST',
        body: { kind },
        fallbackMessage: 'start self-test failed',
      }),
    invalidate: [['disk-health', nodeId]],
  })
}

// ref: 6fcb53a0f4e2
