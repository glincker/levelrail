// Query-key factory and fetchers for the /nodes resource, mirroring
// queries/apps.ts and queries/databases.ts exactly: no ad hoc key
// arrays inline in components.
//
// Every route here is AbilityRoot-gated on the backend
// (internal/api/router.go). A session (the only credential type this
// admin dashboard itself ever authenticates with) is implicitly root in
// Phase 1 (there is exactly one human identity, no RBAC yet), so this
// never 403s for the dashboard's own use. useNodeListOptional below
// exists specifically for call sites that might run under a scoped
// write-only API token instead (a future possibility, not true of the
// dashboard today), so a permission failure there degrades gracefully
// rather than breaking the page.

import { isKnownNonRoot } from '../lib/rootAccess'
import {
  infiniteQueryOptions,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import type {
  NodeCapacityForecastResource,
  NodeJoinTokenResponse,
  NodePatchStatusResource,
  NodeStatus,
  NodeResource,
} from '../types/nodeDetail'
import type { ReconcileCondition } from '../types/deploy'
import type { NodeJoinTokenRequest } from '../types/nodeMoves'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'

export const nodeKeys = {
  all: ['nodes'] as const,
  list: () => [...nodeKeys.all, 'list'] as const,
  detail: (id: string) => [...nodeKeys.all, 'detail', id] as const,
  health: (id: string) => [...nodeKeys.detail(id), 'health'] as const,
  patchStatus: (id: string) =>
    [...nodeKeys.detail(id), 'patch-status'] as const,
  events: (id: string) => [...nodeKeys.detail(id), 'events'] as const,
  capacityForecast: (id: string) =>
    [...nodeKeys.detail(id), 'capacity-forecast'] as const,
}

// Fetches every node from the control plane API. GET /api/v1/nodes
// (internal/api/nodes.go's handleListNodes) returns a bare array, no
// cursor, no separate summary projection.
export async function fetchNodes(): Promise<NodeResource[]> {
  if (await isKnownNonRoot()) return []
  const res = await fetch('/api/v1/nodes')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch nodes failed: ${res.status}`),
    )
  }
  return ((await res.json()) as NodeResource[] | null) ?? []
}

export const NODE_PAGE_SIZE = 100

export interface NodePage {
  items: NodeResource[]
  total: number
  offset: number
}

export function nodePagesQueryOptions() {
  return infiniteQueryOptions({
    queryKey: [...nodeKeys.list(), 'pages'] as const,
    queryFn: async ({ pageParam, signal }): Promise<NodePage> => {
      if (await isKnownNonRoot()) return { items: [], total: 0, offset: 0 }
      const res = await fetch(
        `/api/v1/nodes?limit=${String(NODE_PAGE_SIZE)}&offset=${String(pageParam)}`,
        { signal },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch nodes failed: ${String(res.status)}`,
          ),
        )
      }
      const items = (await res.json()) as NodeResource[]
      const total = Number(res.headers.get('X-Total-Count') ?? items.length)
      return { items, total, offset: pageParam }
    },
    initialPageParam: 0,
    getNextPageParam: (last) => {
      const next = last.offset + last.items.length
      return last.items.length > 0 && next < last.total ? next : undefined
    },
  })
}

export function nodeListQueryOptions() {
  return queryOptions({
    queryKey: nodeKeys.list(),
    queryFn: fetchNodes,
  })
}

// The Nodes route itself: always expected to succeed (an operator
// reaching /nodes at all is, by definition, on a real session), so this
// is the ordinary suspense form, matching useApp/useDatabase.
export function useNodes() {
  return useSuspenseQuery(nodeListQueryOptions())
}

// For call sites that display a node picker as an optional convenience
// inside another flow (the app/database create dialogs): not suspense,
// no retry, and a failure (403 under a scoped token, or any other
// error) is treated as "there is nothing to show" rather than crashing
// the surrounding form. The same graceful-degradation shape
// queries/devMode.ts's own doc comment establishes for an optional
// signal a form's core function must not depend on.
export function useNodeListOptional() {
  return useQuery({ ...nodeListQueryOptions(), retry: false })
}

// Fetches a single node for the detail route, GET /api/v1/nodes/{id}
// (internal/api/nodes.go's handleGetNode).
export async function fetchNode(id: string): Promise<NodeResource> {
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}`)
  if (res.status === 404) {
    throw new ApiError(404, `node not found: ${id}`)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch node failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeResource
}

export function nodeDetailQueryOptions(id: string) {
  return queryOptions({
    queryKey: nodeKeys.detail(id),
    queryFn: () => fetchNode(id),
  })
}

// Thin wrapper the detail route's component uses, mirroring useDatabase.
export function useNode(id: string) {
  return useSuspenseQuery(nodeDetailQueryOptions(id))
}

// GET /api/v1/nodes/{id}/health (internal/api/nodes.go's
// handleGetNodeHealth): the node-health controller's stored conditions,
// same ReconcileCondition[] shape ConditionsPanel already renders for
// apps and databases. A node whose health controller hasn't reconciled
// yet gets an empty list, not an error, per that handler's own doc
// comment, so this normalizes a null body the same way
// fetchDatabaseStatus already does.
export async function fetchNodeHealth(
  id: string,
): Promise<ReconcileCondition[]> {
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}/health`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch node health failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as ReconcileCondition[] | null
  return body ?? []
}

export function nodeHealthQueryOptions(id: string) {
  return queryOptions({
    queryKey: nodeKeys.health(id),
    queryFn: () => fetchNodeHealth(id),
  })
}

export function useNodeHealth(id: string) {
  return useSuspenseQuery(nodeHealthQueryOptions(id))
}

// GET /api/v1/nodes/{id}/patch-status (internal/api/node_patch_status.go):
// the latest OS-patch reading HostPatchCollector wrote for this node.
// 501 when telemetry isn't configured on this control plane at all, which
// this treats the same way useNodeListOptional treats a scoped-token
// 403: a real, expected "nothing to show" state, not a page-breaking
// error, since the rest of the node detail page has nothing to do with
// telemetry being configured.
export async function fetchNodePatchStatus(
  id: string,
): Promise<NodePatchStatusResource> {
  const res = await fetch(
    `/api/v1/nodes/${encodeURIComponent(id)}/patch-status`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch node patch status failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as NodePatchStatusResource
}

export function nodePatchStatusQueryOptions(id: string) {
  return queryOptions({
    queryKey: nodeKeys.patchStatus(id),
    queryFn: () => fetchNodePatchStatus(id),
  })
}

export function useNodePatchStatus(id: string) {
  return useQuery({ ...nodePatchStatusQueryOptions(id), retry: false })
}

// GET /api/v1/nodes/{id}/capacity-forecast
// (internal/api/node_capacity_forecast.go): a rough "days until full"
// projection for this node's disk and memory. Same 501-is-expected
// treatment as fetchNodePatchStatus above: telemetry being unconfigured
// just means this card has nothing to show, not a page-breaking error.
export async function fetchNodeCapacityForecast(
  id: string,
): Promise<NodeCapacityForecastResource> {
  const res = await fetch(
    `/api/v1/nodes/${encodeURIComponent(id)}/capacity-forecast`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch node capacity forecast failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as NodeCapacityForecastResource
}

export function nodeCapacityForecastQueryOptions(id: string) {
  return queryOptions({
    queryKey: nodeKeys.capacityForecast(id),
    queryFn: () => fetchNodeCapacityForecast(id),
  })
}

export function useNodeCapacityForecast(id: string) {
  return useQuery({
    ...nodeCapacityForecastQueryOptions(id),
    retry: false,
    enabled: id !== '',
  })
}

export interface NodeStatusEvent {
  from_status: NodeStatus
  to_status: NodeStatus
  created_at: string
}

export interface NodeEventPage {
  events: NodeStatusEvent[]
  next: string | null
}

export async function fetchNodeEvents(
  id: string,
  cursor = '',
): Promise<NodeEventPage> {
  const q = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}/events${q}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch node events failed: ${res.status}`),
    )
  }
  return {
    events: ((await res.json()) as NodeStatusEvent[] | null) ?? [],
    next: res.headers.get('X-Next-Cursor'),
  }
}

export function useNodeEvents(id: string) {
  return useInfiniteQuery({
    queryKey: nodeKeys.events(id),
    queryFn: ({ pageParam }) => fetchNodeEvents(id, pageParam),
    initialPageParam: '',
    getNextPageParam: (last) => last.next ?? undefined,
    select: (data) => data.pages.flatMap((p) => p.events),
    retry: false,
    refetchInterval: pollMs('steady'),
  })
}

// POST /api/v1/nodes/join-tokens: mints a single-use enrollment token.
// With control_plane_addr the server also returns ready-made join
// commands. The node only appears in the list once its agent enrolls.
export async function createNodeJoinToken(
  req: NodeJoinTokenRequest = {},
): Promise<NodeJoinTokenResponse> {
  const res = await fetch('/api/v1/nodes/join-tokens', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `create node join token failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as NodeJoinTokenResponse
}

export function useCreateNodeJoinToken() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: createNodeJoinToken,
    // The one time token must not linger in the mutation cache.
    gcTime: 0,
  })
}

// DELETE /api/v1/nodes/{id} (internal/api/nodes.go's handleDeleteNode).
// Same known gap that handler's own doc comment names: this deletes the
// registry row only, it does not drain or disconnect a real agent
// session (not built yet).
export async function deleteNode(id: string): Promise<void> {
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delete node failed: ${res.status}`),
    )
  }
}

export function useDeleteNode() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: deleteNode,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: nodeKeys.list() })
    },
  })
}

// Shared by cordonNode/uncordonNode below: both POST
// /api/v1/nodes/{id}/cordon and /uncordon (internal/api/nodes.go's
// handleCordonNode/handleUncordonNode) take no body and return the
// updated nodeResource, idempotent either direction per those handlers'
// own doc comments.
async function setNodeCordon(
  id: string,
  cordon: boolean,
): Promise<NodeResource> {
  const action = cordon ? 'cordon' : 'uncordon'
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}/${action}`, {
    method: 'POST',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${action} node failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeResource
}

export function cordonNode(id: string): Promise<NodeResource> {
  return setNodeCordon(id, true)
}

export function uncordonNode(id: string): Promise<NodeResource> {
  return setNodeCordon(id, false)
}

// Both mutations write the returned nodeResource straight into the
// detail query's cache (mirroring useSetDatabaseNode's own
// setQueryData-on-success shape) and invalidate the list, since
// schedulable is shown in both places.
export function useCordonNode() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: cordonNode,
    onSuccess: (updated) => {
      queryClient.setQueryData(nodeKeys.detail(updated.id), updated)
      void queryClient.invalidateQueries({ queryKey: nodeKeys.list() })
    },
  })
}

export function useUncordonNode() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: uncordonNode,
    onSuccess: (updated) => {
      queryClient.setQueryData(nodeKeys.detail(updated.id), updated)
      void queryClient.invalidateQueries({ queryKey: nodeKeys.list() })
    },
  })
}

// PUT /api/v1/nodes/{id}/workloads (internal/api/nodes.go's
// handleSetNodeWorkloads): both fields are always required together,
// matching setNodeWorkloadsRequest's own doc comment that this is a
// full replace, never an independent per-field patch.
export async function setNodeWorkloads({
  id,
  acceptsAppWorkloads,
  acceptsBuildWorkloads,
}: {
  id: string
  acceptsAppWorkloads: boolean
  acceptsBuildWorkloads: boolean
}): Promise<NodeResource> {
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}/workloads`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      accepts_app_workloads: acceptsAppWorkloads,
      accepts_build_workloads: acceptsBuildWorkloads,
    }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `set node workloads failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeResource
}

export function useSetNodeWorkloads() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: setNodeWorkloads,
    onSuccess: (updated) => {
      queryClient.setQueryData(nodeKeys.detail(updated.id), updated)
      void queryClient.invalidateQueries({ queryKey: nodeKeys.list() })
    },
  })
}

// PUT /api/v1/nodes/{id}/region (internal/api/nodes.go's
// handleSetNodeRegion): a free-text location label, no fixed provider/
// region list validated against. Omitted fields keep their stored value.
export async function setNodeRegion({
  id,
  ...labels
}: {
  id: string
  region?: string
  provider?: string
  zone?: string
}): Promise<NodeResource> {
  const res = await fetch(`/api/v1/nodes/${encodeURIComponent(id)}/region`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(labels),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `set node region failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeResource
}

export function useSetNodeRegion() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: setNodeRegion,
    onSuccess: (updated) => {
      queryClient.setQueryData(nodeKeys.detail(updated.id), updated)
      void queryClient.invalidateQueries({ queryKey: nodeKeys.list() })
    },
  })
}
