import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's storagePoolsResource.
export interface StoragePool {
  kind: 'zfs' | 'btrfs'
  name: string
  state: string
  errors: number
  size_bytes?: number
  used_bytes?: number
  scrub?: string
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/storage-pools`

export function useStoragePools(nodeId: string, poll = true) {
  return useQuery({
    queryKey: ['storage-pools', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<{ supported: boolean; pools: StoragePool[] }>(path(nodeId), {
        signal,
        fallbackMessage: 'list storage pools failed',
      }),
    refetchInterval: poll ? 60_000 : false,
    retry: false,
  })
}

export function useScrubPool(nodeId: string) {
  return useApiMutation({
    fn: (pool: StoragePool) =>
      apiRequest(`${path(nodeId)}/scrub`, {
        method: 'POST',
        body: { kind: pool.kind, name: pool.name },
        fallbackMessage: 'start scrub failed',
      }),
    invalidate: [['storage-pools', nodeId]],
  })
}

// ref: afbe0cacb8bb
