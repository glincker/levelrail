import { healthOf } from './infraCanvasLayout'
import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../types/projectTopology'

export const LAYER_IDS = [
  'data',
  'domains',
  'network',
  'jobs',
  'pipelines',
  'hosts',
] as const
export type LayerId = (typeof LAYER_IDS)[number]

export const LAYERS_KEY = 'levelrail-canvas-layers'
export const LAYERS_PARAM = 'layers'
const STORE_VERSION = 1
// Token in ?layers= that also turns Show empty on.
const EMPTY_TOKEN = 'empty'

export interface LayerState {
  layers: Record<LayerId, boolean>
  // null follows the mode: shown in Edit, hidden in Locked and Wall.
  showEmpty: boolean | null
  // Request latency pills on rails; absent means on.
  latency?: boolean
}

export const DEFAULT_LAYERS: Record<LayerId, boolean> = {
  data: true,
  domains: true,
  network: true,
  jobs: false,
  pipelines: false,
  hosts: false,
}

export function defaultLayerState(): LayerState {
  return { layers: { ...DEFAULT_LAYERS }, showEmpty: null }
}

// Services (apps) are always shown, so they have no layer.
const KIND_LAYER: Readonly<Record<string, LayerId>> = {
  database: 'data',
  volume: 'data',
  domain: 'domains',
  ingress: 'network',
  tunnel: 'network',
  firewall: 'network',
  external: 'network',
  cron: 'jobs',
  pipeline: 'pipelines',
  load_balancer: 'hosts',
  node: 'hosts',
}

export function layerOfKind(kind: string): LayerId | null {
  return KIND_LAYER[kind] ?? null
}

export function isLayerId(value: string): value is LayerId {
  return (LAYER_IDS as readonly string[]).includes(value)
}

export function latencyOn(state: LayerState): boolean {
  return state.latency !== false
}

export function showEmptyFor(state: LayerState, editing: boolean): boolean {
  return state.showEmpty ?? editing
}

// ?layers=jobs,data,empty lists exactly what is on; unknown names are dropped.
export function parseLayersParam(raw: string | null): LayerState | null {
  if (raw === null) return null
  const names = raw
    .split(',')
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean)
  const known = names.filter((n) => isLayerId(n) || n === EMPTY_TOKEN)
  if (known.length === 0) return null
  const layers = { ...DEFAULT_LAYERS }
  for (const id of LAYER_IDS) layers[id] = known.includes(id)
  return { layers, showEmpty: known.includes(EMPTY_TOKEN) ? true : null }
}

export function serializeLayers(state: LayerState): string {
  const on: string[] = LAYER_IDS.filter((id) => state.layers[id])
  if (state.showEmpty) on.push(EMPTY_TOKEN)
  return on.join(',')
}

export function parseStoredLayers(raw: string | null): LayerState | null {
  if (!raw) return null
  try {
    const v: unknown = JSON.parse(raw)
    if (typeof v !== 'object' || v === null) return null
    const rec = v as Record<string, unknown>
    if (rec.v !== STORE_VERSION) return null
    const src = rec.layers
    if (typeof src !== 'object' || src === null) return null
    const layers = { ...DEFAULT_LAYERS }
    for (const id of LAYER_IDS) {
      const flag = (src as Record<string, unknown>)[id]
      if (typeof flag === 'boolean') layers[id] = flag
    }
    return {
      layers,
      showEmpty: typeof rec.showEmpty === 'boolean' ? rec.showEmpty : null,
      ...(typeof rec.latency === 'boolean' ? { latency: rec.latency } : {}),
    }
  } catch {
    return null
  }
}

export function stringifyLayers(state: LayerState): string {
  return JSON.stringify({ v: STORE_VERSION, ...state })
}

const ROUTE_EDGES: ReadonlySet<string> = new Set(['routing'])

// Empty is a placeholder nobody runs yet. Failing, deploying, asleep and draft
// nodes are never empty, and a missing fact is never read as empty.
export function isEmptyNode(
  node: ProjectTopologyNode,
  edges: readonly ProjectTopologyEdge[],
): boolean {
  if (node.draft) return false
  const health = healthOf(node)
  if (health === 'failed' || health === 'deploying' || health === 'asleep')
    return false
  if (node.kind === 'app') return node.facts?.deployed === false
  if (node.kind === 'domain')
    return !edges.some((e) => ROUTE_EDGES.has(e.kind) && e.from === node.id)
  if (node.kind === 'volume')
    return !edges.some(
      (e) => e.kind === 'volume_attachment' && e.to === node.id,
    )
  return false
}

export interface LayerFilter {
  graph: ProjectTopologyGraph
  hiddenIds: string[]
  failingIds: string[]
}

// Drops nodes of off layers and, unless shown, empty ones. Edges to a dropped
// node vanish. Hidden failures are reported so the chip can surface them.
export function filterByLayers(
  full: ProjectTopologyGraph,
  state: LayerState,
  editing: boolean,
): LayerFilter {
  const showEmpty = showEmptyFor(state, editing)
  const dropped = new Set<string>()
  const failingIds: string[] = []
  for (const n of full.nodes) {
    const layer = layerOfKind(n.kind)
    const off = layer !== null && !state.layers[layer]
    if (off || (!showEmpty && isEmptyNode(n, full.edges))) {
      dropped.add(n.id)
      if (healthOf(n) === 'failed') failingIds.push(n.id)
    }
  }
  if (dropped.size === 0) return { graph: full, hiddenIds: [], failingIds }
  return {
    graph: {
      ...full,
      nodes: full.nodes.filter((n) => !dropped.has(n.id)),
      edges: full.edges.filter(
        (e) => !dropped.has(e.from) && !dropped.has(e.to),
      ),
    },
    hiddenIds: [...dropped],
    failingIds,
  }
}

// The chip shows every hidden node: all layers on and Show empty on.
export function revealAll(state: LayerState): LayerState {
  const layers = { ...state.layers }
  for (const id of LAYER_IDS) layers[id] = true
  return { layers, showEmpty: true }
}

// ref: bb1cf84bf2d4
