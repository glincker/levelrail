// Matches internal/api/node_reservations.go: CPU and memory kept back from placement, all routes root only.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { placementDecisionKeys } from './placementDecision'
import { useApiMutation } from './useApiMutation'

export interface NodeReservation {
  node_id: string
  purpose: string
  cpu_milli: number
  memory_bytes: number
  updated_by?: string
  updated_at?: string
}

export interface NodeReservations {
  node_id: string
  reservations: NodeReservation[]
  cpu_milli_reserved: number
  memory_bytes_reserved: number
  max_percent: number
}

export interface NodeReservationInput {
  purpose: string
  cpu_milli: number
  memory_bytes: number
}

const key = (nodeId: string) => ['nodes', nodeId, 'reservations'] as const

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/reservations`

const purposePath = (nodeId: string, purpose: string) =>
  `${path(nodeId)}/${encodeURIComponent(purpose)}`

// Null means no multi-node store, or a server that is not registered yet, so there is nothing to show.
async function fetchReservations(
  nodeId: string,
  signal?: AbortSignal,
): Promise<NodeReservations | null> {
  try {
    const res = await apiRequest<
      Omit<NodeReservations, 'reservations'> & {
        reservations: NodeReservation[] | null
      }
    >(path(nodeId), { fallbackMessage: 'fetch reserved room failed', signal })
    return { ...res, reservations: res.reservations ?? [] }
  } catch (err) {
    if (err instanceof ApiError && [404, 501].includes(err.status)) return null
    throw err
  }
}

export function useNodeReservations(nodeId: string, enabled: boolean) {
  return useQuery({
    queryKey: key(nodeId),
    queryFn: ({ signal }) => fetchReservations(nodeId, signal),
    enabled,
    retry: false,
  })
}

// Reserved room counts as requested, so every placement answer changes with it.
const affected = (nodeId: string) => [
  [...key(nodeId)],
  [...placementDecisionKeys.allocations()],
  ['placement'],
]

export function useSetNodeReservation(nodeId: string) {
  return useApiMutation({
    fn: ({ purpose, ...body }: NodeReservationInput) =>
      apiRequest<NodeReservations>(purposePath(nodeId, purpose), {
        method: 'PUT',
        body,
        fallbackMessage: 'reserve room failed',
      }),
    invalidate: affected(nodeId),
  })
}

export function useReleaseNodeReservation(nodeId: string) {
  const qc = useQueryClient()
  return useApiMutation({
    fn: (purpose: string) =>
      apiRequest<null>(purposePath(nodeId, purpose), {
        method: 'DELETE',
        fallbackMessage: 'release reserved room failed',
      }),
    invalidate: affected(nodeId),
    // A refusal can mean someone else released it, so the list is stale.
    onError: () => {
      void qc.invalidateQueries({ queryKey: key(nodeId) })
    },
  })
}

// ref: 2f6301f757a8
