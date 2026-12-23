import { isAsleepStatus } from './appStatus'
import { engineBrand } from './engineBrand'
import { isBrandIconName, type BrandIconName } from '@/components/BrandIcon'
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
// Below this zoom a 20px domain pill is under 12px on screen: too small to tap, so it turns into a dot.
export const BADGE_TAP_MIN_SCALE = Number(
  import.meta.env.VITE_CANVAS_BADGE_TAP_MIN_SCALE ?? 0.6,
)
// Wheel zoom commits to React this long after the last event.
export const SETTLE_MS = Number(import.meta.env.VITE_CANVAS_SETTLE_MS ?? 120)

export type CanvasLod = 'full' | 'compact' | 'dot'

export function lodOf(scale: number): CanvasLod {
  if (scale < LOD_DOT_SCALE) return 'dot'
  if (scale < LOD_COMPACT_SCALE) return 'compact'
  return 'full'
}

// A database bound to one app docks as a small tile under the card.
export const DOCK_GAP = 8
export const DOCK_HEIGHT = 28
export const DOCK_INSET = 12

// `below` is what already sits under the card (volume tray, deploy strip).
export function dockedPosition(app: Point, below: number): Point {
  return { x: app.x + DOCK_INSET, y: app.y + NODE_HEIGHT + below + DOCK_GAP }
}

const COL_GAP = 40
const ROW_GAP = 32
const BAND_GAP = 112
export const PER_ROW = 8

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
// Phone rows carry badge room and clear the group frames that wrap them; desktop passes none.
export interface PhoneLayout {
  groups: readonly (readonly string[])[]
}

export function bandLayout(
  graph: ProjectTopologyGraph,
  perRow: number = PER_ROW,
  phone?: PhoneLayout,
): {
  positions: CanvasPositions
  bands: BandSlot[]
} {
  const order = bandOrder(graph)
  const rowWidth = (n: number) => n * NODE_WIDTH + (n - 1) * COL_GAP
  let widest = 0
  for (const ids of order.values())
    widest = Math.max(widest, rowWidth(Math.min(ids.length, perRow)))
  const positions: CanvasPositions = {}
  const bands: BandSlot[] = []
  let y = 0
  for (const band of CANVAS_BANDS) {
    const ids = order.get(band)
    if (!ids) continue
    const rows = Math.ceil(ids.length / perRow)
    const gaps = rowGaps(ids, rows, perRow, phone)
    const rowY: number[] = []
    let acc = 0
    for (let r = 0; r < rows; r++) {
      rowY.push(acc)
      acc += NODE_HEIGHT + (gaps[r] ?? ROW_GAP)
    }
    ids.forEach((id, i) => {
      const row = Math.floor(i / perRow)
      const inRow = Math.min(perRow, ids.length - row * perRow)
      const offset = (widest - rowWidth(inRow)) / 2
      positions[id] = {
        x: offset + (i % perRow) * (NODE_WIDTH + COL_GAP),
        y: y + (rowY[row] ?? 0),
      }
    })
    const height = acc - (gaps[rows - 1] ?? ROW_GAP)
    bands.push({ band, y, height })
    y += height + BAND_GAP
  }
  return { positions, bands }
}

// Gap under each row. Phones lift it by the badge rise so a pill reads as its own
// card's, and a row ending a group frame leaves room for the frame foot.
function rowGaps(
  ids: readonly string[],
  rows: number,
  perRow: number,
  phone?: PhoneLayout,
): number[] {
  const gaps = Array.from({ length: rows }, () => ROW_GAP)
  if (!phone) return gaps
  const base = ROW_GAP + BADGE_RISE
  const lastRow = new Map<string, number>()
  ids.forEach((id, i) => lastRow.set(id, Math.floor(i / perRow)))
  const ends = new Set<number>()
  for (const g of phone.groups) {
    const rs = g.flatMap((id) => {
      const r = lastRow.get(id)
      return r === undefined ? [] : [r]
    })
    if (rs.length > 0) ends.add(Math.max(...rs))
  }
  const groupGap = GROUP_PAD + GROUP_FOOT + 8 + BADGE_RISE
  return gaps.map((_, r) => (ends.has(r) ? groupGap : base))
}

export function defaultPositions(
  graph: ProjectTopologyGraph,
  perRow: number = PER_ROW,
  phone?: PhoneLayout,
): CanvasPositions {
  return bandLayout(graph, perRow, phone).positions
}

// Phones wrap wide lanes so a lane fits the width at the readable floor scale.
export const PHONE_MIN_SCALE = Number(
  import.meta.env.VITE_CANVAS_NARROW_FIT_MIN_SCALE ?? 0.5,
)
const PHONE_SIDE_ROOM = 40

export function phoneNodesPerRow(width: number): number {
  const world = Math.max(0, width - PHONE_SIDE_ROOM) / PHONE_MIN_SCALE
  const cols = Math.floor((world + COL_GAP) / (NODE_WIDTH + COL_GAP))
  return Math.min(PER_ROW, Math.max(1, cols))
}

// Saved positions win per node; nodes added since the last save fall
// back to the computed default so a new app never lands at the origin.
export function mergePositions(
  graph: ProjectTopologyGraph,
  saved: CanvasPositions,
  perRow: number = PER_ROW,
  phone?: PhoneLayout,
): CanvasPositions {
  const base = defaultPositions(graph, perRow, phone)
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
// World room that cards do not own: lane labels on the left, badges above, docks below.
// BADGE_RISE is how far a domain badge row stands above its card (h-5 pill plus 8px).
export const BADGE_RISE = 28
export interface FitExtra {
  left: number
  top: number
  right: number
  bottom: number
}
// Fit may zoom past 100% only on wide screens, so a small graph fills the room
// instead of sitting in an island; the cap keeps card text from looking blown up.
export const FIT_MAX_SCALE = Number(
  import.meta.env.VITE_CANVAS_FIT_MAX_SCALE ?? 1.4,
)
export const FIT_UPSCALE_MIN_WIDTH = Number(
  import.meta.env.VITE_CANVAS_FIT_UPSCALE_MIN_WIDTH ?? 1280,
)

export function fitCeiling(width: number): number {
  return width >= FIT_UPSCALE_MIN_WIDTH ? Math.max(1, FIT_MAX_SCALE) : 1
}

const FIT_EXTRA: FitExtra = {
  left: 112,
  top: BADGE_RISE,
  right: 8,
  bottom: 48,
}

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
  extra: FitExtra = FIT_EXTRA,
): Viewport {
  const pts = Object.values(positions)
  if (pts.length === 0 || size.width === 0 || size.height === 0) {
    return { x: 0, y: 0, scale: 1 }
  }
  const minX = Math.min(...pts.map((p) => p.x)) - extra.left
  const minY = Math.min(...pts.map((p) => p.y)) - extra.top
  const maxX = Math.max(...pts.map((p) => p.x)) + NODE_WIDTH + extra.right
  const maxY = Math.max(...pts.map((p) => p.y)) + NODE_HEIGHT + extra.bottom
  const freeW = Math.max(1, size.width - inset.left - inset.right)
  const freeH = Math.max(1, size.height - inset.top - inset.bottom)
  const scale = clampScale(
    Math.min(
      freeW / (maxX - minX),
      freeH / (maxY - minY),
      fitCeiling(size.width),
    ),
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

// Phones fit at about half scale, so the frame shrinks to the content plus
// lane label, badge rise and toolbar room instead of the tall desktop frame.
export function canvasPhoneHeightClass(
  positions: CanvasPositions,
  inspecting: boolean,
): string {
  const ys = Object.values(positions).map((p) => p.y)
  if (inspecting || ys.length === 0) return ''
  const height = Math.max(...ys) - Math.min(...ys) + NODE_HEIGHT
  if (height <= 160) return 'max-sm:h-[16rem]'
  if (height <= 360) return 'max-sm:h-[21rem]'
  if (height <= 520) return 'max-sm:h-[26rem]'
  if (height <= 820) return 'max-sm:h-[34rem]'
  return ''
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

// Nodes with a position that sit outside the culling rect. An unmeasured
// canvas or an unplaced node never counts, so a fit view reports zero.
export function countOffscreen(
  nodes: readonly ProjectTopologyNode[],
  positions: CanvasPositions,
  rect: Rect,
  size: { width: number; height: number },
  skip: ReadonlySet<string>,
): number {
  if (size.width === 0 || size.height === 0) return 0
  let n = 0
  for (const node of nodes) {
    const p = positions[node.id]
    if (p && !skip.has(node.id) && !nodeIntersects(p, rect)) n++
  }
  return n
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
    const icon = node.facts?.icon
    if (icon && isBrandIconName(icon)) return icon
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

export interface GroupInput {
  id: string
  name: string
  members: { kind: string; name: string }[]
}

export interface GroupDef {
  id: string
  name: string
  memberIds: string[]
}

export interface GroupFrame {
  id: string
  name: string
  count: number
  rect: Rect
  collapsed: boolean
  health: CanvasHealth
}

export const GROUP_PAD = 20
export const GROUP_HEADER = 32
// Room under the last row for the deploy strip some apps carry.
export const GROUP_FOOT = 56
// Small pad when no member carries a strip.
export const GROUP_FOOT_PLAIN = 8
export const groupNodeId = (id: string) => `group:${id}`

// Members map to topology ids (kind:name); stale or hidden ones and empty groups drop out.
export function groupDefs(
  groups: readonly GroupInput[],
  graph: ProjectTopologyGraph,
): GroupDef[] {
  const present = new Set(graph.nodes.map((n) => n.id))
  const out: GroupDef[] = []
  for (const g of groups) {
    const memberIds = g.members
      .map((m) => `${m.kind}:${m.name}`)
      .filter((id) => present.has(id))
    if (memberIds.length > 0) out.push({ id: g.id, name: g.name, memberIds })
  }
  return out
}

// Services band order is node order, so listing group members together makes
// each group contiguous; data nodes still follow their first app.
export function orderForGroups(
  graph: ProjectTopologyGraph,
  defs: readonly GroupDef[],
): ProjectTopologyGraph {
  if (defs.length === 0) return graph
  const rank = new Map<string, number>()
  let order = 0
  for (const d of defs) for (const id of d.memberIds) rank.set(id, order++)
  const none = order
  const apps = graph.nodes.filter((n) => n.kind === 'app')
  const sorted = [...apps].sort(
    (a, b) => (rank.get(a.id) ?? none) - (rank.get(b.id) ?? none),
  )
  let next = 0
  return {
    ...graph,
    nodes: graph.nodes.map((n) => (n.kind === 'app' ? sorted[next++]! : n)),
  }
}

const HEALTH_BADNESS: Record<CanvasHealth, number> = {
  healthy: 0,
  idle: 1,
  asleep: 2,
  deploying: 3,
  failed: 4,
}

export function worstHealth(healths: readonly CanvasHealth[]): CanvasHealth {
  let worst: CanvasHealth = 'healthy'
  for (const h of healths)
    if (HEALTH_BADNESS[h] > HEALTH_BADNESS[worst]) worst = h
  return healths.length === 0 ? 'idle' : worst
}

// Frames come straight from node positions: padded bounding box when open,
// one node-sized card at the top left member when collapsed.
export function groupFrames(
  defs: readonly GroupDef[],
  positions: CanvasPositions,
  nodes: ReadonlyMap<string, ProjectTopologyNode>,
  collapsed: ReadonlySet<string>,
  stripIds: ReadonlySet<string> = new Set(),
): GroupFrame[] {
  const out: GroupFrame[] = []
  for (const d of defs) {
    const pts = d.memberIds.flatMap((id) =>
      positions[id] ? [positions[id]] : [],
    )
    if (pts.length === 0) continue
    const minX = Math.min(...pts.map((p) => p.x))
    const minY = Math.min(...pts.map((p) => p.y))
    const maxX = Math.max(...pts.map((p) => p.x)) + NODE_WIDTH
    const maxY = Math.max(...pts.map((p) => p.y)) + NODE_HEIGHT
    const isCollapsed = collapsed.has(d.id)
    const foot = d.memberIds.some((id) => stripIds.has(id))
      ? GROUP_FOOT
      : GROUP_FOOT_PLAIN
    const health = worstHealth(
      d.memberIds.flatMap((id) => {
        const n = nodes.get(id)
        return n ? [healthOf(n)] : []
      }),
    )
    out.push({
      id: d.id,
      name: d.name,
      count: d.memberIds.length,
      collapsed: isCollapsed,
      health,
      rect: isCollapsed
        ? { x: minX, y: minY, width: NODE_WIDTH, height: NODE_HEIGHT }
        : {
            x: minX - GROUP_PAD,
            y: minY - GROUP_PAD - GROUP_HEADER,
            width: maxX - minX + GROUP_PAD * 2,
            height: maxY - minY + GROUP_PAD * 2 + GROUP_HEADER + foot,
          },
    })
  }
  return out
}

// Edges into a collapsed member end at its group card; duplicates and
// edges inside one group disappear.
export function collapseEdges(
  edges: readonly ProjectTopologyEdge[],
  defs: readonly GroupDef[],
  collapsed: ReadonlySet<string>,
): ProjectTopologyEdge[] {
  const to = new Map<string, string>()
  for (const d of defs)
    if (collapsed.has(d.id))
      for (const id of d.memberIds) to.set(id, groupNodeId(d.id))
  if (to.size === 0) return [...edges]
  const seen = new Set<string>()
  const out: ProjectTopologyEdge[] = []
  for (const e of edges) {
    const from = to.get(e.from) ?? e.from
    const dest = to.get(e.to) ?? e.to
    if (from === dest) continue
    const key = `${from}>${dest}:${e.kind}`
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ ...e, from, to: dest })
  }
  return out
}

export function parseCollapsedGroups(
  raw: string | null,
  projectId: string,
): Set<string> {
  if (!raw) return new Set()
  try {
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== 'object' || parsed === null) return new Set()
    const list = (parsed as Record<string, unknown>)[projectId]
    if (!Array.isArray(list)) return new Set()
    return new Set(list.filter((v): v is string => typeof v === 'string'))
  } catch {
    return new Set()
  }
}
