import { isAsleepStatus } from './appStatus'
import { engineBrand } from './engineBrand'
import type { BrandIconName } from '@/components/BrandIcon'
import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
  ProjectTopologyNodeKind,
} from '../types/projectTopology'

export interface Point {
  x: number
  y: number
}

export interface Rect {
  x: number
  y: number
  width: number
  height: number
}

export interface Viewport {
  x: number
  y: number
  scale: number
}

export type CanvasPositions = Record<string, Point>
export type CanvasHealth =
  'healthy' | 'deploying' | 'failed' | 'idle' | 'asleep'

export const NODE_WIDTH = 232
export const NODE_HEIGHT = 56
export const MIN_SCALE = 0.15
export const MAX_SCALE = 2.5

const COLUMN_GAP = 96
const ROW_GAP = 44
const ROWS_PER_COLUMN = 12
const COLUMN_ORDER: ProjectTopologyNodeKind[] = [
  'domain',
  'load_balancer',
  'app',
  'database',
  'volume',
  'node',
]

// Stacks each kind into columns of at most ROWS_PER_COLUMN so a 200 node
// project spreads sideways instead of producing one endless column.
export function defaultPositions(graph: ProjectTopologyGraph): CanvasPositions {
  const out: CanvasPositions = {}
  let cursorX = 0
  for (const kind of COLUMN_ORDER) {
    const nodes = graph.nodes.filter((n) => n.kind === kind)
    nodes.forEach((n, i) => {
      const col = Math.floor(i / ROWS_PER_COLUMN)
      const row = i % ROWS_PER_COLUMN
      out[n.id] = {
        x: cursorX + col * (NODE_WIDTH + 32),
        y: row * (NODE_HEIGHT + ROW_GAP),
      }
    })
    if (nodes.length > 0) {
      const cols = Math.ceil(nodes.length / ROWS_PER_COLUMN)
      cursorX += cols * (NODE_WIDTH + 32) + COLUMN_GAP
    }
  }
  return out
}

// Saved positions win per node; nodes added since the last save fall
// back to the computed default so a new app never lands at the origin.
export function mergePositions(
  graph: ProjectTopologyGraph,
  saved: CanvasPositions,
): CanvasPositions {
  const base = defaultPositions(graph)
  const taken: Point[] = []
  for (const n of graph.nodes) {
    const s = saved[n.id]
    if (!s) continue
    base[n.id] = s
    taken.push(s)
  }
  if (taken.length === 0) return base
  // A node moved by hand can sit on a new node's default slot, so step down.
  for (const n of graph.nodes) {
    const p = base[n.id]
    if (saved[n.id] || !p) continue
    let y = p.y
    while (taken.some((o) => overlaps(o, p.x, y))) y += NODE_HEIGHT + ROW_GAP
    base[n.id] = { x: p.x, y }
    taken.push({ x: p.x, y })
  }
  return base
}

function overlaps(other: Point, x: number, y: number): boolean {
  return (
    Math.abs(other.x - x) < NODE_WIDTH && Math.abs(other.y - y) < NODE_HEIGHT
  )
}

export function clampScale(scale: number): number {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, scale))
}

// Zooms around a screen-space anchor so the point under the cursor
// stays put.
export function zoomAt(view: Viewport, nextScale: number, anchor: Point) {
  const scale = clampScale(nextScale)
  const ratio = scale / view.scale
  return {
    scale,
    x: anchor.x - (anchor.x - view.x) * ratio,
    y: anchor.y - (anchor.y - view.y) * ratio,
  }
}

export function fitViewport(
  positions: CanvasPositions,
  size: { width: number; height: number },
): Viewport {
  const pts = Object.values(positions)
  if (pts.length === 0 || size.width === 0 || size.height === 0) {
    return { x: 0, y: 0, scale: 1 }
  }
  const minX = Math.min(...pts.map((p) => p.x))
  const minY = Math.min(...pts.map((p) => p.y))
  const maxX = Math.max(...pts.map((p) => p.x)) + NODE_WIDTH
  const maxY = Math.max(...pts.map((p) => p.y)) + NODE_HEIGHT
  const pad = 48
  const scale = clampScale(
    Math.min(
      (size.width - pad * 2) / (maxX - minX),
      (size.height - pad * 2) / (maxY - minY),
      1,
    ),
  )
  // Anchored top left, so a few nodes sit next to the toolbar, not mid canvas.
  return { scale, x: pad - minX * scale, y: pad - minY * scale }
}

// Static classes (no inline height): the canvas is only as tall as its nodes
// need, up to the full height used by big graphs and the open inspector.
export function canvasHeightClass(
  positions: CanvasPositions,
  inspecting: boolean,
): string {
  const ys = Object.values(positions).map((p) => p.y)
  const height = ys.length ? Math.max(...ys) - Math.min(...ys) + NODE_HEIGHT : 0
  if (!inspecting && height <= 160) return 'h-[22rem]'
  if (!inspecting && height <= 360) return 'h-[32rem]'
  return 'h-[70vh] min-h-[32rem]'
}

// The world-space rectangle currently on screen, padded so nodes just
// outside the edge do not pop in while panning.
export function visibleWorldRect(
  view: Viewport,
  size: { width: number; height: number },
  margin = 120,
): Rect {
  return {
    x: -view.x / view.scale - margin,
    y: -view.y / view.scale - margin,
    width: size.width / view.scale + margin * 2,
    height: size.height / view.scale + margin * 2,
  }
}

export function nodeIntersects(p: Point, rect: Rect): boolean {
  return (
    p.x + NODE_WIDTH >= rect.x &&
    p.x <= rect.x + rect.width &&
    p.y + NODE_HEIGHT >= rect.y &&
    p.y <= rect.y + rect.height
  )
}

export function healthOf(node: ProjectTopologyNode): CanvasHealth {
  const s = node.status
  if (!s) return 'idle'
  if (isAsleepStatus(s)) return 'asleep'
  if (s.variant === 'success') return 'healthy'
  if (s.variant === 'destructive') return 'failed'
  return s.label === 'Reconciling' ? 'deploying' : 'idle'
}

export function neighbours(
  edges: ProjectTopologyEdge[],
  id: string,
): { id: string; kind: ProjectTopologyEdge['kind']; outgoing: boolean }[] {
  const out: {
    id: string
    kind: ProjectTopologyEdge['kind']
    outgoing: boolean
  }[] = []
  for (const e of edges) {
    if (e.from === id) out.push({ id: e.to, kind: e.kind, outgoing: true })
    else if (e.to === id)
      out.push({ id: e.from, kind: e.kind, outgoing: false })
  }
  return out
}

function isPoint(v: unknown): v is Point {
  if (typeof v !== 'object' || v === null) return false
  const o = v as Record<string, unknown>
  return Number.isFinite(o.x) && Number.isFinite(o.y)
}

export function parseSavedPositions(raw: string | null): CanvasPositions {
  if (!raw) return {}
  try {
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== 'object' || parsed === null) return {}
    const out: CanvasPositions = {}
    for (const [k, v] of Object.entries(parsed)) {
      if (isPoint(v)) out[k] = { x: v.x, y: v.y }
    }
    return out
  } catch {
    return {}
  }
}

export function positionsStorageKey(projectId: string): string {
  return `infra-canvas:${projectId}`
}

// Only databases carry a known engine (from the database list); apps and
// other kinds have no brand data on the wire, so they keep the kind glyph.
export function brandOfNode(
  node: ProjectTopologyNode,
  engineByName: ReadonlyMap<string, string>,
): BrandIconName | null {
  if (node.kind !== 'database') return null
  const engine = node.engine ?? engineByName.get(node.label)
  return engine ? engineBrand(engine) : null
}

const INFRA_KINDS: ReadonlySet<ProjectTopologyNodeKind> = new Set([
  'load_balancer',
  'node',
])

export interface CanvasView {
  graph: ProjectTopologyGraph
  trays: ReadonlyMap<string, ProjectTopologyNode[]>
  infraHidden: number
}

// Mounted volumes become trays under their app instead of nodes plus
// edges; load balancers and nodes stay out of the way unless asked for.
export function buildCanvasView(
  full: ProjectTopologyGraph,
  showInfra: boolean,
): CanvasView {
  const byId = new Map(full.nodes.map((n) => [n.id, n]))
  const trays = new Map<string, ProjectTopologyNode[]>()
  const trayed = new Set<string>()
  for (const e of full.edges) {
    if (e.kind !== 'volume_attachment') continue
    const app = byId.get(e.from)
    const vol = byId.get(e.to)
    if (app?.kind !== 'app' || vol?.kind !== 'volume') continue
    const list = trays.get(app.id) ?? []
    if (!list.some((v) => v.id === vol.id)) list.push(vol)
    trays.set(app.id, list)
    trayed.add(vol.id)
  }
  const dropped = new Set(trayed)
  let infraHidden = 0
  if (!showInfra) {
    for (const n of full.nodes) {
      if (INFRA_KINDS.has(n.kind)) {
        dropped.add(n.id)
        infraHidden += 1
      }
    }
  }
  if (dropped.size === 0) return { graph: full, trays, infraHidden }
  return {
    graph: {
      ...full,
      nodes: full.nodes.filter((n) => !dropped.has(n.id)),
      edges: full.edges.filter(
        (e) => !dropped.has(e.from) && !dropped.has(e.to),
      ),
    },
    trays,
    infraHidden,
  }
}
