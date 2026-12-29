// Query-key factory and fetcher for GET /api/v1/network/topology
// (internal/api/network_topology.go's handleGetNetworkTopology),
// mirroring queries/nodes.ts's own shape. AbilityRead-gated (unlike most
// of queries/nodes.ts, which is AbilityRoot-gated), so this succeeds for
// any authenticated session, not just root.

import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import type { NetworkTopologyResponse } from '../types/networkTopology'
import { apiRequest } from '../lib/apiRequest'

export const networkTopologyKeys = {
  all: ['network-topology'] as const,
}

export async function fetchNetworkTopology(
  signal?: AbortSignal,
): Promise<NetworkTopologyResponse> {
  return apiRequest<NetworkTopologyResponse>('/api/v1/network/topology', {
    fallbackMessage: 'fetch network topology failed',
    signal,
  })
}

export function networkTopologyQueryOptions() {
  return queryOptions({
    queryKey: networkTopologyKeys.all,
    queryFn: ({ signal }) => fetchNetworkTopology(signal),
  })
}

export function useNetworkTopology() {
  return useSuspenseQuery(networkTopologyQueryOptions())
}
