// Query-key factory and fetchers for the WireGuard mesh status/rotation
// routes, mirroring queries/nodes.ts exactly: no ad hoc key arrays inline
// in components.
//
// GET /api/v1/mesh returns 501 when APP_MESH_ENABLED is unset (the
// default) on the target control plane, per internal/api/mesh.go's own
// doc comment. useMeshStatus treats that as a real, expected "nothing to
// show" state rather than a page-breaking error, the same
// graceful-degradation shape useNodePatchStatus already uses for
// telemetry not being configured.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  MeshStatusResource,
  RejoinMeshResponse,
  RotateKeyResponse,
} from '../types/mesh'
import { apiRequest } from '../lib/apiRequest'
import { nodeKeys } from './nodes'

export const meshKeys = {
  all: ['mesh'] as const,
  status: () => [...meshKeys.all, 'status'] as const,
}

export async function fetchMeshStatus(
  signal?: AbortSignal,
): Promise<MeshStatusResource> {
  return apiRequest<MeshStatusResource>('/api/v1/mesh', {
    fallbackMessage: 'fetch mesh status failed',
    signal,
  })
}

export function meshStatusQueryOptions() {
  return queryOptions({
    queryKey: meshKeys.status(),
    queryFn: ({ signal }) => fetchMeshStatus(signal),
  })
}

// Not suspense: a control plane with mesh networking disabled (the
// default) makes this route a normal, common 501, not an exceptional
// one, so callers render their own "mesh not enabled" state off
// isError/error instead of the route crashing.
export function useMeshStatus() {
  return useQuery({ ...meshStatusQueryOptions(), retry: false })
}

// POST /api/v1/nodes/{id}/mesh/rotate-key (internal/api/mesh.go's
// handleRotateNodeMeshKey): rotates id's WireGuard key immediately.
// Invalidates mesh status (the new public key and a fresh, unconfirmed
// rotation record) and the node detail/list queries (nothing on
// nodeResource itself changes today, but a future node-scoped mesh
// summary would live there, matching useDrainNode's own
// broader-than-strictly-necessary invalidation for the same reason:
// staying correct as the read side grows costs one extra invalidate
// call today).
export async function rotateNodeMeshKey(
  id: string,
): Promise<RotateKeyResponse> {
  return apiRequest<RotateKeyResponse>(
    `/api/v1/nodes/${encodeURIComponent(id)}/mesh/rotate-key`,
    { method: 'POST', fallbackMessage: 'rotate mesh key failed' },
  )
}

export function useRotateNodeMeshKey() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: rotateNodeMeshKey,
    onSuccess: (_result, id) => {
      void queryClient.invalidateQueries({ queryKey: meshKeys.status() })
      void queryClient.invalidateQueries({ queryKey: nodeKeys.detail(id) })
    },
  })
}

// POST /api/v1/nodes/{id}/mesh/rejoin (internal/api/mesh.go's
// handleRejoinNodeMesh): forces an immediate fleet-wide mesh reconcile
// pass rather than waiting for the next scheduled resync, for a peer
// that looks stuck (never handshaked, or stale). Invalidates mesh status
// the same way rotateNodeMeshKey does; the pass itself runs
// asynchronously, so the fresh peer data may take one more status
// refetch to show a healthy handshake.
export async function rejoinNodeMesh(id: string): Promise<RejoinMeshResponse> {
  return apiRequest<RejoinMeshResponse>(
    `/api/v1/nodes/${encodeURIComponent(id)}/mesh/rejoin`,
    { method: 'POST', fallbackMessage: 'rejoin mesh failed' },
  )
}

export function useRejoinNodeMesh() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: rejoinNodeMesh,
    onSuccess: (_result, id) => {
      void queryClient.invalidateQueries({ queryKey: meshKeys.status() })
      void queryClient.invalidateQueries({ queryKey: nodeKeys.detail(id) })
    },
  })
}
