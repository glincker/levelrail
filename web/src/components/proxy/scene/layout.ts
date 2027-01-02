// Turns the map data into a 3D layout: which machine stands where, the parts
// it is built from and the cables between them. Pure, so tests can read it.
import type { MapTarget } from '../proxyModel'
import { add, sampleCurve, type Vec3 } from './math'

export const MAX_NODES = 4
export const GROUP_PROXY = 4
export const GROUP_WORLD = 5
/** The two cables from the internet: ports 80 and 443. */
export const LINK_IN = 4
export const LINKS = 6

export const PATTERN = {
  plain: 0,
  vent: 1,
  globe: 2,
  glow: 3,
  page: 4,
  chart: 5,
  strip: 6,
  badge: 7,
  brushed: 8,
  cable: 10,
} as const

export type NodeKind = 'server' | 'site' | 'cloud' | 'console'
export type MeshName = 'box' | 'ball' | 'cylinder' | 'cloud'

export interface Part {
  mesh: MeshName
  at: Vec3
  half: Vec3
  radius: number
  color: Vec3
  metal: number
  rough: number
  /** Light given off. Glow parts take their colour from the group's health. */
  emit: number
  pattern: number
  group: number
}

export interface SceneNode {
  /** Null for a stand-in shown while the proxy has no destinations. */
  target: MapTarget | null
  kind: NodeKind
  at: Vec3
  /** The back row wears its label on top, the front row below. */
  back: boolean
}

export interface Cable {
  link: number
  points: Vec3[]
  length: number
}

export interface SceneLayout {
  nodes: SceneNode[]
  hidden: number
  parts: Part[]
  cables: Cable[]
  /** x, z, half width, half depth of everything that touches the floor. */
  feet: { at: Vec3; half: Vec3; group: number }[]
  /** Points that must stay inside the frame. */
  bounds: Vec3[]
  labels: { internet: Vec3; proxy: Vec3; nodes: Vec3[] }
}

export function nodeKind(target: MapTarget): NodeKind {
  if (target.external) return 'cloud'
  if (target.id === 'dashboard') return 'console'
  return target.id.startsWith('app:') ? 'server' : 'site'
}

/** First targets in order; a traced one outside the cut takes the last place. */
export function pickTargets(targets: MapTarget[], activeId: string) {
  const shown = targets.slice(0, MAX_NODES)
  const active = targets.find((x) => x.id === activeId)
  if (active && !shown.includes(active)) shown[MAX_NODES - 1] = active
  return shown
}

const GRAPHITE: Vec3 = [0.055, 0.06, 0.07]
const STEEL: Vec3 = [0.5, 0.52, 0.55]
const BLACK: Vec3 = [0.012, 0.013, 0.016]
const WHITE: Vec3 = [0.82, 0.84, 0.87]

/** Where things stand. A narrow frame tucks the globe behind the appliance. */
const WIDE = {
  world: [-6.9, 0, 0] as Vec3,
  proxy: [-2.5, 0, 0] as Vec3,
  columns: [2.7, 6.6],
  row: 1.3,
}
const TIGHT: typeof WIDE = {
  world: [-3.2, 0, -2.5],
  proxy: [-1.2, 0, 0.5],
  columns: [2.3, 4.75],
  row: 1.45,
}
const LEAN = 0.22
const STANDINS: NodeKind[] = ['server', 'cloud']
const PROXY_HALF: Vec3 = [1.75, 0.5, 1.2]

type Look = Partial<Omit<Part, 'at' | 'half' | 'group'>>

function builder(parts: Part[], origin: Vec3, group: number) {
  return (at: Vec3, half: Vec3, look: Look = {}) => {
    parts.push({
      mesh: 'box',
      radius: 0.02,
      color: GRAPHITE,
      metal: 0.9,
      rough: 0.38,
      emit: 0,
      pattern: PATTERN.plain,
      ...look,
      at: add(origin, at),
      half,
      group,
    })
  }
}
type Put = ReturnType<typeof builder>

const led = (put: Put, at: Vec3, emit = 3, size = 0.022) =>
  put(at, [size, size, size], {
    mesh: 'ball',
    radius: size,
    emit,
    pattern: PATTERN.glow,
    metal: 0,
  })

/** Dock every destination stands on, with a light band in its health colour. */
function plinth(put: Put, half: Vec3) {
  const [x, , z] = half
  put([0, 0.05, 0], [x, 0.05, z], { radius: 0.045, rough: 0.3 })
  put([0, 0.115, 0], [x - 0.05, 0.022, z - 0.05], {
    radius: 0.02,
    emit: 1.5,
    pattern: PATTERN.glow,
    metal: 0,
  })
  put([0, 0.17, 0], [x - 0.01, 0.04, z - 0.01], { radius: 0.035, rough: 0.3 })
}

function server(put: Put) {
  for (let i = 0; i < 3; i++) {
    const y = 0.4 + i * 0.37
    put([0, y, 0], [0.74, 0.165, 0.6], {
      radius: 0.035,
      color: [0.1, 0.108, 0.122],
      rough: 0.34,
    })
    put([0, y, 0.6], [0.7, 0.13, 0.012], {
      radius: 0.01,
      color: BLACK,
      rough: 0.5,
    })
    for (let b = 0; b < 4; b++) {
      const x = -0.535 + b * 0.255
      put([x, y, 0.625], [0.112, 0.1, 0.022], {
        radius: 0.014,
        color: [0.32, 0.335, 0.36],
        rough: 0.3,
      })
      put([x + 0.028, y, 0.648], [0.068, 0.062, 0.004], {
        radius: 0.003,
        color: [0.03, 0.033, 0.038],
        rough: 0.6,
        pattern: PATTERN.vent,
      })
      put([x - 0.075, y, 0.655], [0.014, 0.07, 0.012], {
        radius: 0.011,
        color: STEEL,
        rough: 0.22,
      })
    }
    led(put, [0.52, y + 0.045, 0.622])
    led(put, [0.52, y - 0.045, 0.622], 1.4)
    put([0.615, y, 0.63], [0.045, 0.045, 0.02], {
      mesh: 'ball',
      radius: 0.02,
      color: STEEL,
      rough: 0.2,
    })
  }
}

/** A browser window standing upright, for a plain address on this server. */
function site(put: Put) {
  put([0, 0.235, 0.05], [0.44, 0.05, 0.16], {
    radius: 0.04,
    color: STEEL,
    rough: 0.25,
  })
  put([0, 0.86, 0], [0.84, 0.6, 0.045], {
    radius: 0.042,
    color: STEEL,
    rough: 0.2,
  })
  put([0, 0.86, 0.04], [0.8, 0.56, 0.012], {
    radius: 0.01,
    color: WHITE,
    metal: 0,
    rough: 0.16,
    emit: 0.5,
    pattern: PATTERN.page,
  })
}

function monitor(put: Put) {
  put([0, 0.225, 0.02], [0.4, 0.022, 0.27], {
    radius: 0.02,
    color: STEEL,
    rough: 0.25,
  })
  put([0, 0.46, -0.1], [0.11, 0.27, 0.028], {
    radius: 0.025,
    color: STEEL,
    rough: 0.25,
  })
  put([0, 1, 0], [0.9, 0.53, 0.045], {
    radius: 0.042,
    color: GRAPHITE,
    rough: 0.28,
  })
  put([0, 1, 0.04], [0.86, 0.49, 0.01], {
    radius: 0.008,
    color: BLACK,
    metal: 0,
    rough: 0.12,
    emit: 1,
    pattern: PATTERN.chart,
  })
}

function cloud(put: Put) {
  put([0, 0.23, 0], [0.34, 0.03, 0.34], {
    mesh: 'cylinder',
    radius: 0.02,
    color: STEEL,
    rough: 0.2,
  })
  put([0, 0.262, 0], [0.24, 0.012, 0.24], {
    mesh: 'cylinder',
    radius: 0.008,
    emit: 2,
    pattern: PATTERN.glow,
    metal: 0,
  })
  put([0, 0.84, 0], [0.84, 0.84, 0.84], {
    mesh: 'cloud',
    radius: 0,
    color: [0.5, 0.55, 0.63],
    metal: 0,
    rough: 0.42,
  })
}

const MODELS: Record<NodeKind, (put: Put) => void> = {
  server,
  site,
  cloud,
  console: monitor,
}

function world(put: Put) {
  put([0, 0.07, 0], [1.02, 0.07, 1.02], {
    mesh: 'cylinder',
    radius: 0.05,
    rough: 0.3,
  })
  put([0, 0.155, 0], [0.9, 0.02, 0.9], {
    mesh: 'cylinder',
    radius: 0.015,
    emit: 1.6,
    pattern: PATTERN.glow,
    metal: 0,
  })
  put([0, 0.215, 0], [0.84, 0.05, 0.84], {
    mesh: 'cylinder',
    radius: 0.04,
    color: STEEL,
    rough: 0.22,
  })
  put([0, 0.3, 0], [0.42, 0.06, 0.42], {
    mesh: 'cylinder',
    radius: 0.05,
    color: GRAPHITE,
  })
  put([0, 1.42, 0], [1.1, 1.1, 1.1], {
    mesh: 'ball',
    radius: 1.1,
    color: [0.012, 0.045, 0.085],
    metal: 0,
    rough: 0.22,
    pattern: PATTERN.globe,
  })
}

/** The edge appliance: two rack units with vents, port cages and a badge. */
function appliance(put: Put, outputs: number[]) {
  const [w, h, d] = PROXY_HALF
  const y = h + 0.13
  for (const x of [-1, 1])
    for (const z of [-1, 1])
      put([x * (w - 0.3), 0.07, z * (d - 0.3)], [0.13, 0.07, 0.13], {
        mesh: 'cylinder',
        radius: 0.03,
        color: BLACK,
        metal: 0,
        rough: 0.7,
      })
  put([0, y, 0], [w, h, d], {
    radius: 0.07,
    color: [0.075, 0.082, 0.094],
    rough: 0.36,
    pattern: PATTERN.brushed,
  })
  // Seam between the lid and the chassis.
  put([0, y + 0.3, 0], [w + 0.004, 0.008, d + 0.004], {
    radius: 0.006,
    color: BLACK,
    rough: 0.7,
  })
  // Front panel, rack ears and handles.
  put([0, y, d], [w + 0.14, h - 0.02, 0.035], {
    radius: 0.03,
    color: [0.1, 0.108, 0.122],
    rough: 0.3,
  })
  for (const x of [-1, 1]) {
    put([x * (w - 0.02), y, d + 0.15], [0.035, 0.27, 0.035], {
      radius: 0.034,
      color: STEEL,
      rough: 0.18,
    })
    for (const k of [-1, 1])
      put([x * (w - 0.02), y + k * 0.24, d + 0.085], [0.03, 0.03, 0.08], {
        radius: 0.029,
        color: STEEL,
        rough: 0.18,
      })
  }
  // Intake grille.
  put([-0.88, y + 0.08, d + 0.034], [0.66, 0.27, 0.012], {
    radius: 0.01,
    color: [0.045, 0.05, 0.058],
    rough: 0.45,
    pattern: PATTERN.vent,
  })
  // Port cages, two rows of six, each with its own link light.
  for (let row = 0; row < 2; row++)
    for (let i = 0; i < 6; i++) {
      const x = 0.1 + i * 0.235
      const py = y + 0.19 - row * 0.25
      put([x, py, d + 0.045], [0.1, 0.082, 0.03], {
        radius: 0.014,
        color: STEEL,
        rough: 0.24,
      })
      put([x, py - 0.005, d + 0.073], [0.076, 0.056, 0.006], {
        radius: 0.004,
        color: BLACK,
        rough: 0.8,
        metal: 0,
      })
      led(
        put,
        [x, py + 0.108, d + 0.04],
        (i * 7 + row * 5) % 4 ? 2.6 : 0.5,
        0.015,
      )
    }
  // Light strip that shows requests passing through.
  put([0, y - 0.38, d + 0.034], [w - 0.16, 0.026, 0.014], {
    radius: 0.012,
    emit: 2.2,
    metal: 0,
    pattern: PATTERN.strip,
  })
  // Lid: vent slots at the back and the badge plate at the front.
  for (let i = 0; i < 9; i++)
    put([-0.88 + i * 0.22, y + h, -0.72], [0.035, 0.006, 0.26], {
      radius: 0.005,
      color: BLACK,
      metal: 0,
      rough: 0.9,
    })
  put([0, y + h + 0.01, 0.36], [0.55, 0.03, 0.55], {
    radius: 0.028,
    color: WHITE,
    metal: 0,
    rough: 0.2,
    pattern: PATTERN.badge,
  })
  // Sockets: two in on the left, one out per destination on the right.
  for (const z of [-0.3, 0.3])
    put([-w - 0.03, y - 0.05, z], [0.05, 0.12, 0.12], {
      radius: 0.03,
      color: STEEL,
      rough: 0.2,
    })
  for (const z of outputs)
    put([w + 0.03, y - 0.05, z], [0.05, 0.12, 0.12], {
      radius: 0.03,
      color: STEEL,
      rough: 0.2,
    })
}

const FOOT: Record<NodeKind, Vec3> = {
  server: [0.95, 0, 0.8],
  site: [0.98, 0, 0.6],
  cloud: [0.95, 0, 0.72],
  console: [0.95, 0, 0.6],
}
const TALL: Record<NodeKind, number> = {
  server: 1.35,
  site: 1.5,
  cloud: 1.45,
  console: 1.56,
}

const CABLE_Y = 0.055

function cable(link: number, route: Vec3[]): Cable {
  const { points, length } = sampleCurve(route, 90)
  return { link, points, length }
}

/** Two rows by two columns; a destination without a partner stands between. */
function spot(i: number, n: number, place: typeof WIDE) {
  const column = i >> 1
  const alone = i === n - 1 && i % 2 === 0
  const z = alone ? 0 : i % 2 ? place.row : -place.row
  // Leaning a column keeps it upright on screen from the camera's angle.
  const at: Vec3 = [(place.columns[column] ?? 0) + z * LEAN, 0, z]
  return { at, back: z < 0, rank: Math.sign(z) * (2 - column) }
}

export function buildLayout(
  targets: MapTarget[],
  activeId: string,
  narrow = false,
): SceneLayout {
  const place = narrow ? TIGHT : WIDE
  const { world: W, proxy: P } = place
  const shown = pickTargets(targets, activeId)
  const cast = shown.length
    ? shown.map((target) => ({ target, kind: nodeKind(target) }))
    : STANDINS.map((kind) => ({ target: null, kind }))
  const n = cast.length
  const spots = cast.map((_, i) => spot(i, n, place))
  const nodes = cast.map((one, i): SceneNode => ({
    ...one,
    at: spots[i]?.at ?? W,
    back: spots[i]?.back ?? false,
  }))
  // Sockets follow the order the cables leave in, so none of them cross.
  const ranks = spots.map((s) => s.rank)
  const order = [...ranks].sort((a, b) => a - b)
  const outputs = ranks.map(
    (rank) => P[2] + (order.indexOf(rank) - (n - 1) / 2) * 0.46,
  )
  const parts: Part[] = []
  world(builder(parts, W, GROUP_WORLD))
  appliance(
    builder(parts, P, GROUP_PROXY),
    outputs.map((z) => z - P[2]),
  )
  nodes.forEach((node, i) => {
    const put = builder(parts, node.at, i)
    plinth(put, FOOT[node.kind])
    MODELS[node.kind](put)
  })

  const y = PROXY_HALF[1] + 0.08
  const inX = P[0] - PROXY_HALF[0] - 0.06
  const outX = P[0] + PROXY_HALF[0] + 0.06
  const cables = [-1, 1].map((side, i) => {
    const z = P[2] + side * 0.3
    const start: Vec3[] = narrow
      ? [
          [W[0] - 0.55 + side * -0.16, 0.1, W[2] + 0.76],
          [W[0] - 0.62 + side * -0.16, CABLE_Y, W[2] + 1.3],
          [inX - 0.5 + side * -0.14, CABLE_Y, P[2] - 0.55],
        ]
      : [
          [W[0] + 0.94, 0.1, side * 0.3],
          [W[0] + 1.25, CABLE_Y, side * 0.36],
          [inX - 0.62, CABLE_Y, side * 0.42],
        ]
    return cable(LINK_IN + i, [
      ...start,
      [inX - 0.24, y * 0.62, z],
      [inX, y, z],
    ])
  })
  nodes.forEach((node, i) => {
    const out = outputs[i] ?? 0
    const [x, , z] = node.at
    const end = x - FOOT[node.kind][0]
    // The far column is reached through the aisle between the rows.
    const aisle = (out - P[2]) * 0.9
    const middle: Vec3[] =
      i > 1
        ? [
            [outX + 0.75, CABLE_Y, aisle],
            [(place.columns[0] ?? 0) + 0.5, CABLE_Y, aisle],
          ]
        : [[outX + 0.5, CABLE_Y, out + (z - out) * 0.2]]
    cables.push(
      cable(i, [
        [outX, y, out],
        [outX + 0.22, y * 0.62, out],
        ...middle,
        [end - 0.3, CABLE_Y, z],
        [end + 0.06, 0.1, z],
      ]),
    )
  })

  return {
    nodes,
    hidden: targets.length - shown.length,
    parts,
    cables,
    feet: [
      { at: W, half: [1, 0, 1], group: GROUP_WORLD },
      { at: P, half: [PROXY_HALF[0], 0, PROXY_HALF[2]], group: GROUP_PROXY },
      ...nodes.map((node, i) => ({
        at: node.at,
        half: FOOT[node.kind],
        group: i,
      })),
    ],
    bounds: [
      add(W, [-1.1, 1.42, 0]),
      add(W, [0, 2.5, 0]),
      add(W, [0, 0, 1]),
      add(P, [0, 0, PROXY_HALF[2] + 0.3]),
      add(P, [-PROXY_HALF[0], 0, PROXY_HALF[2]]),
      ...nodes.flatMap((node): Vec3[] => [
        add(node.at, [0.95, 0.9, 0]),
        add(node.at, [0, TALL[node.kind], 0]),
        add(node.at, [0, 0, 0.8]),
      ]),
    ],
    labels: {
      internet: add(W, narrow ? [1.9, 1.5, 0] : [0, 0, 1.1]),
      proxy: add(P, [0, 0, PROXY_HALF[2] + 0.25]),
      nodes: nodes.map((node) =>
        add(
          node.at,
          node.back
            ? [0, TALL[node.kind] + 0.3, 0]
            : [0, 0, FOOT[node.kind][2] + 0.2],
        ),
      ),
    },
  }
}

// ref: 2230abff439a
