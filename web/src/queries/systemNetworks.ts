// Docker networks of this server (internal/api/system_networks.go).
import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

export interface SystemNetwork {
  name: string
  owner_kind: string
  owner_name: string
  subnets: string[] | null
  attached_containers: number
  orphaned: boolean
  removable: boolean
  reason: string
  foreign_instance: boolean
}

export interface SystemNetworks {
  pool: {
    cidr: string
    enabled: boolean
    capacity: number
    in_use: number
    percent: number
  }
  networks: SystemNetwork[] | null
  orphan_count: number
}

export interface NetworkPruneResult {
  dry_run: boolean
  candidates: string[] | null
  removed: string[] | null
}

export const systemNetworksKeys = { all: ['system-networks'] as const }

export function useSystemNetworks() {
  return useQuery({
    queryKey: systemNetworksKeys.all,
    queryFn: ({ signal }) =>
      apiRequest<SystemNetworks>('/api/v1/system/networks', {
        signal,
        fallbackMessage: 'networks request failed',
      }),
    retry: false,
  })
}

export function usePruneNetworks() {
  return useApiMutation<NetworkPruneResult, boolean>({
    fn: (dryRun) =>
      apiRequest<NetworkPruneResult>('/api/v1/system/networks/prune', {
        method: 'POST',
        body: { dry_run: dryRun },
        fallbackMessage: 'networks request failed',
      }),
    invalidate: (dryRun) => (dryRun ? [] : [systemNetworksKeys.all]),
  })
}

// ref: 10831d4452d0
