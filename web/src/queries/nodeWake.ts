// GET/PUT/POST /api/v1/nodes/{id}/wake (internal/api/node_power.go).
import { useQuery } from '@tanstack/react-query'
import { nodeKeys } from './nodes'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export interface NodeWake {
  node_id: string
  mac: string
  broadcast?: string
  last_wake_at?: string
  came_up_at?: string
  configured: boolean
  online: boolean
}

export const nodeWakeKeys = {
  detail: (nodeId: string) => [...nodeKeys.detail(nodeId), 'wake'] as const,
}

function wakePath(nodeId: string) {
  return `/api/v1/nodes/${encodeURIComponent(nodeId)}/wake`
}

async function readWake(res: Response): Promise<NodeWake> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `node wake failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeWake
}

export function useNodeWake(nodeId: string) {
  return useQuery({
    queryKey: nodeWakeKeys.detail(nodeId),
    queryFn: async ({ signal }) =>
      readWake(await fetch(wakePath(nodeId), { signal: readSignal(signal) })),
  })
}

export function useWakeNode(nodeId: string) {
  return useApiMutation<NodeWake, { mac?: string; broadcast?: string }>({
    fn: async ({ mac, broadcast }) => {
      if (mac) {
        await readWake(
          await fetch(wakePath(nodeId), {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ mac, broadcast: broadcast ?? '' }),
          }),
        )
      }
      return readWake(await fetch(wakePath(nodeId), { method: 'POST' }))
    },
    invalidate: [nodeWakeKeys.detail(nodeId), nodeKeys.list()],
  })
}

// ref: 3f6713543d1c
