import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../../types/projectTopology'

// Small seeded PRNG so every run builds the same graph.
function rng(seed: number): () => number {
  let a = seed >>> 0
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

// Edge, service and data nodes in a 1:3:1 mix, about two edges per service.
export function makeTopology(n: number, seed = 7): ProjectTopologyGraph {
  const rand = rng(seed)
  const edgeCount = Math.max(1, Math.round(n / 5))
  const dataCount = Math.max(1, Math.round(n / 5))
  const appCount = Math.max(1, n - edgeCount - dataCount)
  const nodes: ProjectTopologyNode[] = []
  const edges: ProjectTopologyEdge[] = []
  const apps: string[] = []
  const pick = (): string => apps[Math.floor(rand() * apps.length)] ?? ''
  const status = { label: 'running', variant: 'success' as const }
  for (let i = 0; i < appCount; i++) {
    const id = `app:a${i}`
    apps.push(id)
    nodes.push({ id, kind: 'app', label: `app-${i}`, status })
  }
  for (let i = 0; i < edgeCount; i++) {
    const id = `domain:d${i}`
    nodes.push({ id, kind: 'domain', label: `d${i}.example.test` })
    edges.push({
      from: id,
      to: pick(),
      kind: 'routing',
    })
  }
  for (let i = 0; i < dataCount; i++) {
    const id = `database:db${i}`
    nodes.push({ id, kind: 'database', label: `db-${i}`, status })
    edges.push({
      from: pick(),
      to: id,
      kind: 'database_binding',
    })
  }
  const extra = apps.length * 2 - edgeCount - dataCount
  for (let i = 0; i < extra; i++) {
    const from = pick()
    const to = pick()
    if (from !== to) edges.push({ from, to, kind: 'depends_on' })
  }
  return { nodes, edges }
}
