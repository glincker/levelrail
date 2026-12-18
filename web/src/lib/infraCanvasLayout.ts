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

export const NODE_WIDTH = 220
export const NODE_HEIGHT = 72
export const MIN_SCALE = 0.15
export const MAX_SCALE = 2.5

// Level of detail and pulse limits: build-time knobs with shipped defaults.
export const LOD_COMPACT_SCALE = Number(
  import.meta.env.VITE_CANVAS_LOD_COMPACT_SCALE ?? 0.5,
)
export const LOD_DOT_SCALE = Number(
  import.meta.env.VITE_CANVAS_LOD_DOT_SCALE ?? 0.25,
)
export const MAX_PULSES_VISIBLE = Number(
  import.meta.env.VITE_CANVAS_MAX_PULSES_VISIBLE ?? 60,
)
// Wheel zoom commits to React this long after the last event.
export const SETTLE_MS = Number(import.meta.env.VITE_CANVAS_SETTLE_MS ?? 120)

export type CanvasLod = 'full' | 'compact' | 'dot'

export function lodOf(scale: number): CanvasLod {
  if (scale < LOD_DOT_SCALE) return 'dot'
  if (scale < LOD_COMPACT_SCALE) return 'compact'
  return 'full'
}

const COL_GAP = 40
const ROW_GAP = 32
const BAND_GAP = 112
const PER_ROW = 8

// Levels top to bottom: what users hit, what runs, what stores. Hosts only show with infra on.
export const CANVAS_BANDS = ['edge', 'service', 'data', 'host'] as const
export type CanvasBand = (typeof CANVAS_BANDS)[number]

const BAND_OF: Record<ProjectTopologyNodeKind, CanvasBand> = {
  domain: 'edge',
  load_balancer: 'edge',
  ingress: 'edge',
  cron: 'service',
  pipeline: 'service',
  app: 'service',
  database: 'data',
  volume: 'data',
  node: 'host',
}

export function bandOf(kind: ProjectTopologyNodeKind): CanvasBand {
  return BAND_OF[kind]
}

export interface BandSlot {
  band: CanvasBand
  y: number
  height: number
}

// Edge and data nodes sort by the first app they touch, so rails stay short and mostly vertical.
function bandOrder(graph: ProjectTopologyGraph): Map<CanvasBand, string[]> {
  const appIndex = new Map<string, number>()
  graph.nodes.forEach((n) => {
    if (n.kind === 'app') appIndex.set(n.id, appIndex.size)
  })
  // One pass over the edges: lowest app index each node touches.
  const anchors = new Map<string, number>()
  const note = (id: string, other: string) => {
    const i = appIndex.get(other)
    if (i === undefined) return
    const cur = anchors.get(id)
    if (cur === undefined || i < cur) anchors.set(id, i)
  }
  for (const e of graph.edges) {
    note(e.from, e.to)
    note(e.to, e.from)
  }
  const anchor = (id: string): number =>
    anchors.get(id) ?? Number.MAX_SAFE_INTEGER
  const out = new Map<CanvasBand, string[]>()
  for (const band of CANVAS_BANDS) {
    const ids = graph.nodes.filter((n) => BAND_OF[n.kind] === band)
    const keyed = ids.map((n, i) => ({
      id: n.id,
      key: band === 'service' ? i : anchor(n.id),
      i,
    }))
    keyed.sort((a, b) => a.key - b.key || a.i - b.i)
    if (keyed.length > 0)
      out.set(
        band,
        keyed.map((k) => k.id),
      )
  }
  return out
}

// Rows per band, each row centred on the widest one so a band reads as a level.
export function bandLayout(graph: ProjectTopologyGraph): {
  positions: CanvasPositions
  bands: BandSlot[]
} {
  const order = bandOrder(graph)
  const rowWidth = (n: number) => n * NODE_WIDTH + (n - 1) * COL_GAP
  let widest = 0
  for (const ids of order.values())
    widest = Math.max(widest, rowWidth(Math.min(ids.length, PER_ROW)))
  const positions: CanvasPositions = {}
  const bands: BandSlot[] = []
  let y = 0
  for (const band of CANVAS_BANDS) {
    const ids = order.get(band)
    if (!ids) continue
    const rows = Math.ceil(ids.length / PER_ROW)
    ids.forEach((id, i) => {
      const row = Math.floor(i / PER_ROW)
      const inRow = Math.min(PER_ROW, ids.length - row * PER_ROW)
      const offset = (widest - rowWidth(inRow)) / 2
      positions[id] = {
        x: offset + (i % PER_ROW) * (NODE_WIDTH + COL_GAP),
        y: y + row * (NODE_HEIGHT + ROW_GAP),
      }
    })
    const height = rows * NODE_HEIGHT + (rows - 1) * ROW_GAP
    bands.push({ band, y, height })
    y += height + BAND_GAP
  }
  return { positions, bands }
}

export function defaultPositions(graph: ProjectTopologyGraph): CanvasPositions {
  return bandLayout(graph).positions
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
  // A node moved by hand can sit on a new node's default slot, so step along its level.
  for (const n of graph.nodes) {
    const p = base[n.id]
    if (saved[n.id] || !p) continue
    let x = p.x
    while (taken.some((o) => overlaps(o, x, p.y))) x += NODE_WIDTH + COL_GAP
    base[n.id] = { x, y: p.y }
    taken.push({ x, y: p.y })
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

export interface Insets {
  top: number
  right: number
  bottom: number
  left: number
}

const FIT_PAD = 48

// Centres the graph in the area the floating toolbars and sidebar leave free.
export function fitViewport(
  positions: CanvasPositions,
  size: { width: number; height: number },
  inset: Insets = {
    top: FIT_PAD,
    right: FIT_PAD,
    bottom: FIT_PAD,
    left: FIT_PAD,
  },
): Viewport {
  const pts = Object.values(positions)
  if (pts.length === 0 || size.width === 0 || size.height === 0) {
    return { x: 0, y: 0, scale: 1 }
  }
  const minX = Math.min(...pts.map((p) => p.x))
  const minY = Math.min(...pts.map((p) => p.y))
  const maxX = Math.max(...pts.map((p) => p.x)) + NODE_WIDTH
  const maxY = Math.max(...pts.map((p) => p.y)) + NODE_HEIGHT
  const freeW = Math.max(1, size.width - inset.left - inset.right)
  const freeH = Math.max(1, size.height - inset.top - inset.bottom)
  const scale = clampScale(
    Math.min(freeW / (maxX - minX), freeH / (maxY - minY), 1),
  )
  return {
    scale,
    x: inset.left + (freeW - (maxX - minX) * scale) / 2 - minX * scale,
    y: inset.top + (freeH - (maxY - minY) * scale) / 2 - minY * scale,
  }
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

// Databases carry an engine; apps carry their image name. Anything without a
// known brand keeps the kind glyph.
export function brandOfNode(
  node: ProjectTopologyNode,
  engineByName: ReadonlyMap<string, string>,
): BrandIconName | null {
  if (node.kind === 'app') {
    const image = node.facts?.image
    return image ? engineBrand(image) : null
  }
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
