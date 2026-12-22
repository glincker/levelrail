import type { NodeResource } from '../../types/nodeDetail'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'

export const LOCAL_NODE_ID = 'local'

// The control plane host as the usage feed reports it, when it has no node row.
export function builtInHostUsage(
  usageNodes: readonly NodeResourceUsage[],
): NodeResourceUsage | undefined {
  return usageNodes.find((u) => u.is_local && u.node_id === LOCAL_NODE_ID)
}

// With mesh off the host has no node row (its usage id is "local"), so the list adds one from the usage feed
// to show the control plane host with its pressure.
export function withLocalNodeRow(
  nodes: NodeResource[],
  usageNodes: readonly NodeResourceUsage[],
): NodeResource[] {
  if (nodes.some((n) => n.is_local)) return nodes
  const local = builtInHostUsage(usageNodes)
  if (!local) return nodes
  const row: NodeResource = {
    id: local.node_id,
    name: local.name || local.node_id,
    status: 'online',
    schedulable: true,
    accepts_app_workloads: true,
    accepts_build_workloads: true,
    created_at: '',
    is_local: true,
    // The control plane is answering, so its own host is alive right now.
    last_seen_at: new Date().toISOString(),
    synthetic: true,
  }
  return [row, ...nodes]
}

// ref: 9a533c26cb75
