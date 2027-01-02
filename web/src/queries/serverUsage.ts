import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import type { DiskMap, NodeAppUsage } from '../types/serverUsage'

export const serverUsageKeys = {
  apps: (nodeId: string) => ['nodes', nodeId, 'app-usage'] as const,
  diskMap: ['system', 'disk', 'map'] as const,
}

export function useNodeAppUsage(nodeId: string) {
  return useQuery({
    queryKey: serverUsageKeys.apps(nodeId),
    queryFn: ({ signal }) =>
      apiRequest<NodeAppUsage>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/app-usage?range=24h`,
        { signal, fallbackMessage: 'load app usage failed' },
      ),
    retry: false,
    refetchInterval: 60_000,
  })
}

export function useDiskMap() {
  return useQuery({
    queryKey: serverUsageKeys.diskMap,
    queryFn: ({ signal }) =>
      apiRequest<DiskMap>('/api/v1/system/disk/map', {
        signal,
        fallbackMessage: 'load disk map failed',
      }),
    retry: false,
    staleTime: 60_000,
  })
}

export type DiskReclaim =
  | { kind: 'images'; ids: string[] }
  | { kind: 'logs'; app: string }
  | { kind: 'build_cache' }

function reclaimRequest(r: DiskReclaim): { path: string; body?: unknown } {
  if (r.kind === 'images') {
    return { path: '/api/v1/images/remove', body: { ids: r.ids } }
  }
  if (r.kind === 'logs') {
    return {
      path: `/api/v1/apps/${encodeURIComponent(r.app)}/log-budget/trim`,
    }
  }
  return { path: '/api/v1/system/disk/gc', body: { apply: true } }
}

export function useDiskReclaim() {
  const qc = useQueryClient()
  return useApiMutation({
    fn: (r: DiskReclaim) => {
      const { path, body } = reclaimRequest(r)
      return apiRequest<unknown>(path, {
        method: 'POST',
        body,
        fallbackMessage: 'reclaim failed',
      })
    },
    invalidate: [],
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: serverUsageKeys.diskMap }),
  })
}

// ref: 63c45a46bd7b
