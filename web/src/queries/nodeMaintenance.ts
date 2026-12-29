// Node maintenance windows (internal/api/node_maintenance.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'

export interface NodeMaintenanceWindow {
  id: string
  node_id: string
  starts_at: string
  ends_at: string
  reason?: string
  weekly: boolean
  drain: boolean
  state: string
  created_by?: string
  created_at: string
}

export interface CreateNodeMaintenanceInput {
  starts_at: string
  ends_at: string
  reason: string
  weekly: boolean
  drain: boolean
}

export const DEFAULT_MAINTENANCE_MS = 2 * 60 * 60 * 1000

// datetime-local wants local time without a zone suffix.
export function toLocalInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${String(d.getFullYear())}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export async function createNodeMaintenance(
  nodeId: string,
  input: CreateNodeMaintenanceInput,
): Promise<NodeMaintenanceWindow> {
  const res = await fetch(
    `/api/v1/nodes/${encodeURIComponent(nodeId)}/maintenance`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `schedule failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as NodeMaintenanceWindow
}

export const nodeMaintenanceKeys = {
  all: ['node-maintenance'] as const,
  node: (id: string) => ['node-maintenance', 'node', id] as const,
  fleet: () => ['node-maintenance', 'fleet'] as const,
}

async function windows(
  res: Response,
  what: string,
): Promise<NodeMaintenanceWindow[]> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  const body = (await res.json()) as { windows?: NodeMaintenanceWindow[] }
  return body.windows ?? []
}

export function useNodeMaintenance(nodeId: string) {
  return useQuery({
    queryKey: nodeMaintenanceKeys.node(nodeId),
    retry: false,
    queryFn: async ({ signal }) =>
      windows(
        await fetch(`/api/v1/nodes/${encodeURIComponent(nodeId)}/maintenance`, {
          signal,
        }),
        'load maintenance windows',
      ),
  })
}

// Every server's windows; errors when the feature is not configured.
export function useFleetMaintenance() {
  return useQuery({
    queryKey: nodeMaintenanceKeys.fleet(),
    retry: false,
    refetchInterval: pollMs('steady'),
    queryFn: async ({ signal }) =>
      windows(
        await fetch('/api/v1/maintenance', { signal }),
        'load maintenance windows',
      ),
  })
}

// Ids of nodes inside a window right now; empty when the feature is not configured.
export function useNodesInMaintenance(): ReadonlySet<string> {
  const q = useFleetMaintenance()
  return new Set(
    (q.data ?? []).filter((w) => w.state === 'active').map((w) => w.node_id),
  )
}

export function useCreateNodeMaintenance(nodeId: string) {
  return useApiMutation<NodeMaintenanceWindow, CreateNodeMaintenanceInput>({
    meta: { errorToast: false },
    invalidate: [nodeMaintenanceKeys.all],
    fn: (input) => createNodeMaintenance(nodeId, input),
  })
}

export function useDeleteNodeMaintenance(nodeId: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    invalidate: [nodeMaintenanceKeys.all],
    fn: async (windowId) => {
      const res = await fetch(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/maintenance/${encodeURIComponent(windowId)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `delete failed: ${String(res.status)}`),
        )
      }
    },
  })
}

// ref: 2cbc2ce6ff60
