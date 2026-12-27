import type {
  ProjectTopologyEdge,
  ProjectTopologyEdgeKind,
  ProjectTopologyNode,
} from '../types/projectTopology'

// Kinds where the edge's `from` breaks when its `to` goes away.
const NEEDS: ReadonlySet<ProjectTopologyEdgeKind> = new Set([
  'database_binding',
  'depends_on',
  'volume_attachment',
  'routing',
])

export interface TopologyDependent {
  node: ProjectTopologyNode
  direct: boolean
}

/** Apps and domains that need `id`, directly or through another app. */
export function topologyDependents(
  nodes: Map<string, ProjectTopologyNode>,
  edges: ProjectTopologyEdge[],
  id: string,
): TopologyDependent[] {
  const seen = new Set([id])
  const found: TopologyDependent[] = []
  let frontier = [id]
  for (let direct = true; frontier.length > 0; direct = false) {
    const next: string[] = []
    for (const e of edges) {
      if (!NEEDS.has(e.kind) || !frontier.includes(e.to) || seen.has(e.from)) {
        continue
      }
      const node = nodes.get(e.from)
      if (!node || node.draft || node.ghost) continue
      if (node.kind !== 'app' && node.kind !== 'domain') continue
      seen.add(e.from)
      next.push(e.from)
      found.push({ node, direct })
    }
    frontier = next
  }
  return found.sort(
    (a, b) =>
      Number(b.direct) - Number(a.direct) ||
      a.node.label.localeCompare(b.node.label),
  )
}

// ref: 2d5f97e277e6
