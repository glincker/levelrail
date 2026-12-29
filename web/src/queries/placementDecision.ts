// The resource-aware placement routes: GET /api/v1/nodes/allocations and
// GET /api/v1/{apps|databases}/{name}/placement/decision.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type {
  FailureSimulation,
  NodeAllocations,
  PlacementDecisionView,
  PlacementSimulation,
  ZonesView,
} from '../types/placementDecision'
import type { NodeMoveKind } from '../types/nodeMoves'

export const placementDecisionKeys = {
  allocations: () => ['nodes', 'allocations'] as const,
  zones: () => ['nodes', 'zones'] as const,
  decision: (kind: NodeMoveKind, name: string) =>
    ['placement', kind, name, 'decision'] as const,
}

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${what} failed`, signal })
}

export function useNodeAllocations() {
  return useQuery({
    queryKey: placementDecisionKeys.allocations(),
    queryFn: ({ signal }) =>
      getJson<NodeAllocations>(
        '/api/v1/nodes/allocations',
        'fetch node allocations',
        signal,
      ),
    retry: false,
  })
}

export function usePlacementSimulation(qs: string | null) {
  return useQuery({
    queryKey: ['placement', 'simulate', qs ?? ''] as const,
    queryFn: ({ signal }) =>
      getJson<PlacementSimulation>(
        `/api/v1/nodes/placement-simulation?${qs ?? ''}`,
        'simulate placement',
        signal,
      ),
    enabled: qs !== null,
    retry: false,
    staleTime: 0,
  })
}

export function useFailureSimulation(zone: string | null) {
  return useQuery({
    queryKey: ['placement', 'failure', zone ?? ''] as const,
    queryFn: ({ signal }) =>
      getJson<FailureSimulation>(
        `/api/v1/nodes/failure-simulation?zone=${encodeURIComponent(zone ?? '')}`,
        'simulate zone failure',
        signal,
      ),
    enabled: zone !== null,
    retry: false,
    staleTime: 0,
  })
}

export function nodeFailureSimulationQueryOptions(nodeId: string | null) {
  return queryOptions({
    queryKey: ['placement', 'failure', 'node', nodeId ?? ''] as const,
    queryFn: ({ signal }) =>
      getJson<FailureSimulation>(
        `/api/v1/nodes/failure-simulation?node=${encodeURIComponent(nodeId ?? '')}`,
        'simulate server failure',
        signal,
      ),
    enabled: nodeId !== null,
    retry: false,
    staleTime: 0,
  })
}

export function useNodeFailureSimulation(nodeId: string | null) {
  return useQuery(nodeFailureSimulationQueryOptions(nodeId))
}

export function useZones() {
  return useQuery({
    queryKey: placementDecisionKeys.zones(),
    queryFn: ({ signal }) =>
      getJson<ZonesView>('/api/v1/nodes/zones', 'fetch node zones', signal),
    retry: false,
  })
}

export function usePlacementDecision(kind: NodeMoveKind, name: string) {
  return useQuery({
    queryKey: placementDecisionKeys.decision(kind, name),
    queryFn: async ({ signal }) => {
      const collection = kind === 'app' ? 'apps' : 'databases'
      const view = await getJson<PlacementDecisionView>(
        `/api/v1/${collection}/${encodeURIComponent(name)}/placement/decision`,
        'fetch placement decision',
        signal,
      )
      return {
        ...view,
        preview: { ...view.preview, considered: view.preview.considered ?? [] },
        recorded: view.recorded
          ? {
              ...view.recorded,
              decision: {
                ...view.recorded.decision,
                considered: view.recorded.decision.considered ?? [],
              },
            }
          : null,
      }
    },
    retry: false,
  })
}
