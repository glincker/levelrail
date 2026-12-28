import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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

export function useDiskHealth(nodeId: string) {
  return useQuery({
    queryKey: ['disk-health', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<DiskHealth>(path(nodeId), {
        signal,
        fallbackMessage: 'fetch disk health failed',
      }),
    refetchInterval: 60_000,
    retry: false,
  })
}

export function useStartSelfTest(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ disk, kind }: { disk: string; kind: 'short' | 'long' }) =>
      apiRequest(`${path(nodeId)}/${encodeURIComponent(disk)}/self-test`, {
        method: 'POST',
        body: { kind },
        fallbackMessage: 'start self-test failed',
      }),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: ['disk-health', nodeId] }),
  })
}
