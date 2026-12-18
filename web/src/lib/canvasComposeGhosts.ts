import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
} from '../types/projectTopology'
import type { ComposePreview } from '../types/compose'
import { appNodeId } from './canvasDraft'

// Adds dashed placeholders for each previewed service plus depends_on edges.
// A service whose name already exists on the map is skipped, never overwritten.
export function withComposeGhosts(
  graph: ProjectTopologyGraph,
  preview: ComposePreview | null,
): ProjectTopologyGraph {
  if (!preview || preview.services.length === 0) return graph
  const taken = new Set(graph.nodes.map((n) => n.id))
  const added = new Set<string>()
  const nodes = [...graph.nodes]
  for (const svc of preview.services) {
    const id = appNodeId(svc.key)
    if (taken.has(id)) continue
    added.add(id)
    nodes.push({ id, kind: 'app', label: svc.key, draft: true, ghost: true })
  }
  const edges: ProjectTopologyEdge[] = [...graph.edges]
  for (const svc of preview.services) {
    const from = appNodeId(svc.key)
    if (!added.has(from)) continue
    const deps = new Set([
      ...(svc.depends_on ?? []),
      ...(svc.depends_on_healthy ?? []),
    ])
    for (const dep of deps) {
      const to = appNodeId(dep)
      if (added.has(to)) edges.push({ from, to, kind: 'depends_on' })
    }
  }
  return { nodes, edges }
}

// Stack name from the project name: lowercase, dashes, within the app name rule.
export function stackNameFrom(projectName: string): string {
  const slug = projectName
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
    .replace(/-+$/g, '')
  return slug || 'stack'
}

// ref: 96bc4fba99b4
