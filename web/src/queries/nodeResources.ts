import { useQuery } from '@tanstack/react-query'
import { readErrorMessage } from '../lib/apiError'
import type { AppStatusSummary } from '../types/appDetail'
import { nodeKeys } from './nodes'
import { readSignal } from '../lib/apiRequest'

export type NodeResourceKind = 'app' | 'database'

export interface NodeResource {
  kind: NodeResourceKind
  name: string
  detail: string
  status: 'active' | 'suspended'
  health: AppStatusSummary
  provision_state?: 'pending' | 'failed'
  replicas?: number
  memory_bytes?: number
  nano_cpus?: number
}

export interface NodeResources {
  node_id: string
  resources: NodeResource[]
}

export async function fetchNodeResources(
  nodeId: string,
  signal?: AbortSignal,
): Promise<NodeResources> {
  const res = await fetch(
    `/api/v1/nodes/${encodeURIComponent(nodeId)}/resources`,
    { signal: readSignal(signal) },
  )
  if (!res.ok) {
    throw new Error(
      await readErrorMessage(res, `node resources failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeResources
}

/** useNodeResources lists the apps and databases placed on a node that the caller may read. */
export function useNodeResources(nodeId: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: [...nodeKeys.detail(nodeId), 'resources'] as const,
    queryFn: ({ signal }) => fetchNodeResources(nodeId, signal),
    retry: false,
  })
}
