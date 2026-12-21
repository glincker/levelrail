import { useNodeListOptional } from '../queries/nodes'
import type { NodeResource } from '../types/nodeDetail'

export type NodeParam =
  | { status: 'none' }
  | { status: 'loading' }
  | { status: 'invalid' }
  | { status: 'ready'; node: NodeResource }

/**
 * Resolves a `node` link param against the node list. Unknown or unusable ids
 * degrade to "invalid" (no preselection); "loading" lets callers hold submit
 * so a deploy never lands on automatic placement while the list is in flight.
 */
export function useNodeParam(raw: string | undefined): NodeParam {
  const { data, isPending } = useNodeListOptional()
  const id = raw?.trim()
  if (!id) return { status: 'none' }
  if (isPending) return { status: 'loading' }
  const node = (Array.isArray(data) ? data : []).find(
    (n) => n.id === id && n.accepts_app_workloads && n.schedulable,
  )
  return node ? { status: 'ready', node } : { status: 'invalid' }
}

// ref: 059107353ec0
