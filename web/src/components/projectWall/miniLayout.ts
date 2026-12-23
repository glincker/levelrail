import { bandOf } from '../../lib/infraCanvasLayout'
import type {
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../../types/projectTopology'

export const MAP_WIDTH = 320
export const MAP_HEIGHT = 128
const LANES = ['edge', 'service', 'data'] as const
const PER_LANE = 6
const SHOWN = new Set(['app', 'database', 'domain', 'load_balancer'])

export interface MiniTile {
  node: ProjectTopologyNode
  x: number
  y: number
}

// Own compact layout: the canvas one is far too wide to read at card size.
export function miniLayout(graph: ProjectTopologyGraph) {
  const lanes = LANES.map((band) =>
    graph.nodes.filter((n) => SHOWN.has(n.kind) && bandOf(n.kind) === band),
  ).filter((l) => l.length > 0)
  const count = lanes.reduce((sum, l) => sum + l.length, 0)
  const size = lanes.length < 3 && count <= 4 ? 44 : 32
  const tiles: MiniTile[] = []
  let hidden = 0
  lanes.forEach((lane, row) => {
    const shown = lane.slice(0, PER_LANE)
    hidden += lane.length - shown.length
    shown.forEach((node, i) => {
      tiles.push({
        node,
        x: (MAP_WIDTH * (i + 0.5)) / shown.length - size / 2,
        y: (MAP_HEIGHT * (row + 0.5)) / lanes.length - size / 2,
      })
    })
  })
  const byId = new Map(tiles.map((t) => [t.node.id, t]))
  const links = graph.edges.flatMap((e) => {
    const a = byId.get(e.from)
    const b = byId.get(e.to)
    return a && b && a !== b ? [{ key: `${e.from}>${e.to}`, a, b }] : []
  })
  return {
    tiles,
    links,
    hidden,
    size,
    labelled: count <= 4 && lanes.length < 3,
  }
}

// ref: 521187bc19c8
