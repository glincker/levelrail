// Docker networks of this server (internal/api/system_networks.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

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

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `networks request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useSystemNetworks() {
  return useQuery({
    queryKey: systemNetworksKeys.all,
    queryFn: ({ signal }) =>
      request<SystemNetworks>('/api/v1/system/networks', {
        signal: readSignal(signal),
      }),
    retry: false,
  })
}

export function usePruneNetworks() {
  return useApiMutation<NetworkPruneResult, boolean>({
    fn: (dryRun) =>
      request<NetworkPruneResult>('/api/v1/system/networks/prune', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ dry_run: dryRun }),
      }),
    invalidate: (dryRun) => (dryRun ? [] : [systemNetworksKeys.all]),
  })
}

// ref: 10831d4452d0
