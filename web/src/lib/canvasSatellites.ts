import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
  ProjectTopologyNodeFacts,
} from '../types/projectTopology'
import type { CanvasLod } from './infraCanvasLayout'

// Per user and project: domains the user popped out into their own card.
export const POPPED_KEY_PREFIX = 'levelrail-canvas-popped'
export const SATELLITE_MAX = Number(
  import.meta.env.VITE_CANVAS_SATELLITE_MAX ?? 3,
)

export const poppedKey = (projectId: string) =>
  `${POPPED_KEY_PREFIX}:${projectId}`

export type CertState = 'valid' | 'expiring' | 'failed' | 'none'

// Cert state of a domain badge; a missing fact reads as none, never as valid.
export function certState(f: ProjectTopologyNodeFacts | undefined): CertState {
  switch (f?.cert_status) {
    case 'healthy':
      return 'valid'
    case 'expiring_soon':
      return 'expiring'
    case 'expired':
      return 'failed'
    default:
      return 'none'
  }
}

// Names at full zoom, icons only at compact, nothing at overview.
export type SatelliteMode = 'names' | 'icons' | 'hidden'

export function satelliteMode(lod: CanvasLod): SatelliteMode {
  if (lod === 'full') return 'names'
  return lod === 'compact' ? 'icons' : 'hidden'
}

export interface Satellites {
  // App id to the domains drawn as badges on it, in graph order.
  badges: ReadonlyMap<string, ProjectTopologyNode[]>
  badgeOf: ReadonlyMap<string, string>
  // App id to the database docked under it.
  docked: ReadonlyMap<string, ProjectTopologyNode[]>
  dockedOf: ReadonlyMap<string, string>
}

const NONE: Satellites = {
  badges: new Map(),
  badgeOf: new Map(),
  docked: new Map(),
  dockedOf: new Map(),
}

// Counts use the unfiltered edges so a hidden app still makes a database shared.
// A domain is a badge only with one routing edge to one app, no multi-host cert,
// and not popped out; every other domain keeps its own card.
export function classifySatellites(
  graph: ProjectTopologyGraph,
  full: ProjectTopologyGraph,
  popped: ReadonlySet<string>,
): Satellites {
  const byId = new Map(graph.nodes.map((n) => [n.id, n]))
  const kindOf = new Map(full.nodes.map((n) => [n.id, n.kind]))
  const touching = new Map<string, ProjectTopologyEdge[]>()
  for (const e of full.edges) {
    // The ingress box points at every domain; that is not a second route.
    if (kindOf.get(e.from) === 'ingress' || kindOf.get(e.to) === 'ingress')
      continue
    for (const id of [e.from, e.to]) {
      const list = touching.get(id)
      if (list) list.push(e)
      else touching.set(id, [e])
    }
  }
  const badges = new Map<string, ProjectTopologyNode[]>()
  const badgeOf = new Map<string, string>()
  const docked = new Map<string, ProjectTopologyNode[]>()
  const dockedOf = new Map<string, string>()
  for (const n of graph.nodes) {
    const edges = touching.get(n.id) ?? []
    if (n.kind === 'domain') {
      const only = edges.length === 1 ? edges[0] : undefined
      if (only?.kind !== 'routing' || only.from !== n.id) continue
      // A wildcard cert shared by sibling hosts is normal, not a reason for a card.
      const shared =
        !n.facts?.cert_wildcard && (n.facts?.cert_shared_count ?? 1) > 1
      if (popped.has(n.id) || shared) continue
      if (byId.get(only.to)?.kind !== 'app') continue
      const list = badges.get(only.to) ?? []
      list.push(n)
      badges.set(only.to, list)
      badgeOf.set(n.id, only.to)
    } else if (n.kind === 'database') {
      const apps = new Set<string>()
      for (const e of edges) {
        if (e.kind !== 'database_binding') continue
        apps.add(e.from === n.id ? e.to : e.from)
      }
      const [app] = apps
      if (apps.size !== 1 || !app || byId.get(app)?.kind !== 'app') continue
      const list = docked.get(app) ?? []
      list.push(n)
      docked.set(app, list)
      dockedOf.set(n.id, app)
    }
  }
  if (badgeOf.size === 0 && dockedOf.size === 0) return NONE
  return { badges, badgeOf, docked, dockedOf }
}

// Layout graph without satellites: no gaps for them, no rail to a badge or dock.
export function stripSatellites(
  graph: ProjectTopologyGraph,
  s: Satellites,
): ProjectTopologyGraph {
  if (s === NONE) return graph
  return {
    ...graph,
    nodes: graph.nodes.filter(
      (n) => !s.badgeOf.has(n.id) && !s.dockedOf.has(n.id),
    ),
    edges: graph.edges.filter((e) => {
      if (s.badgeOf.has(e.from) || s.badgeOf.has(e.to)) return false
      const dock = s.dockedOf.has(e.from) ? e.from : e.to
      return !(e.kind === 'database_binding' && s.dockedOf.has(dock))
    }),
  }
}

// The stored list is untrusted: anything but strings is dropped.
export function parsePopped(raw: string | null): Set<string> {
  if (!raw) return new Set()
  try {
    const v: unknown = JSON.parse(raw)
    if (!Array.isArray(v)) return new Set()
    return new Set(v.filter((x): x is string => typeof x === 'string'))
  } catch {
    return new Set()
  }
}

export function stringifyPopped(popped: ReadonlySet<string>): string {
  return JSON.stringify([...popped])
}

export function togglePopped(
  popped: ReadonlySet<string>,
  id: string,
): Set<string> {
  const next = new Set(popped)
  if (!next.delete(id)) next.add(id)
  return next
}

// ref: f84559f870c1
