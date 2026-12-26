import type { NodeResource } from '@/types/nodeDetail'

export const NODE_STATES = [
  'online',
  'offline',
  'pending',
  'cordoned',
  'outdated',
] as const

export type NodeState = (typeof NODE_STATES)[number]

export interface NodeListFilter {
  query: string
  state: NodeState | null
}

export const NO_NODE_FILTER: NodeListFilter = { query: '', state: null }

// Connectivity and cordon are separate axes, so a node can match two states.
export function inNodeState(node: NodeResource, state: NodeState): boolean {
  if (state === 'cordoned') return !node.schedulable
  if (state === 'outdated') return node.agent?.outdated === true
  return node.status === state
}

export interface NodeFilterSearch {
  q?: string
  state?: NodeState
}

// URL params for the list filter, so a reload or a shared link keeps it.
export function parseNodeFilterSearch(
  search: Record<string, unknown>,
): NodeFilterSearch {
  const state = NODE_STATES.find((s) => s === search.state)
  return {
    ...(typeof search.q === 'string' && search.q !== '' ? { q: search.q } : {}),
    ...(state ? { state } : {}),
  }
}

export function filterNodes(
  nodes: readonly NodeResource[],
  { query, state }: NodeListFilter,
): NodeResource[] {
  const q = query.trim().toLowerCase()
  return nodes.filter(
    (n) =>
      (state === null || inNodeState(n, state)) &&
      (q === '' ||
        [n.name, n.address, n.provider, n.region, n.zone].some((v) =>
          v?.toLowerCase().includes(q),
        )),
  )
}
