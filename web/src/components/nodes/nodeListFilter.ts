import type { NodeResourceUsage } from '@/types/fleetResourceUsage'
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

export type NodeSortKey = 'name' | 'usage' | 'lastSeen'

export interface NodeSort {
  key: NodeSortKey
  dir: 'asc' | 'desc'
}

// Ascending, then descending, then back to the server's order.
export function nextNodeSort(
  sort: NodeSort | null,
  key: NodeSortKey,
): NodeSort | null {
  if (sort?.key !== key) return { key, dir: 'asc' }
  return sort.dir === 'asc' ? { key, dir: 'desc' } : null
}

// Unknown values sort last in both directions.
export function sortNodes(
  nodes: readonly NodeResource[],
  sort: NodeSort | null,
  usageByNodeId: ReadonlyMap<string, NodeResourceUsage>,
): readonly NodeResource[] {
  if (!sort) return nodes
  const value = (n: NodeResource): string | number | undefined => {
    if (sort.key === 'name') return n.name
    if (sort.key === 'lastSeen') {
      return n.last_seen_at ? Date.parse(n.last_seen_at) : undefined
    }
    const usage = usageByNodeId.get(n.id)
    return usage?.host_cpu_busy_percent ?? usage?.cpu_percent
  }
  const sign = sort.dir === 'asc' ? 1 : -1
  return [...nodes].sort((a, b) => {
    const x = value(a)
    const y = value(b)
    if (x === undefined || y === undefined) {
      return Number(x === undefined) - Number(y === undefined)
    }
    if (typeof x === 'string') return sign * x.localeCompare(String(y))
    return sign * (x - Number(y))
  })
}
