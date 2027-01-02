// Meshes built in code. Each vertex carries a corner and a normal; the shader
// grows them by the part's size and edge radius, so one mesh fits every part.
import { add, cross, length, normalize, scale, sub, type Vec3 } from './math'

export interface Mesh {
  /** corner xyz, normal xyz */
  vertices: Float32Array
  indices: Uint16Array
}

/** Rounded box; with a radius equal to its half size it is a sphere. */
export function boxMesh(rounding: number): Mesh {
  const verts: number[] = []
  const index: number[] = []
  const steps: { a: number; s: number }[] = []
  for (const s of [-1, 1])
    for (let i = 0; i <= rounding; i++) {
      const k = (i / rounding) * (Math.PI / 4)
      steps.push({ a: s < 0 ? k - Math.PI / 4 : k, s })
    }
  const n = steps.length
  const faces: [Vec3, Vec3, Vec3][] = [
    [
      [1, 0, 0],
      [0, 1, 0],
      [0, 0, 1],
    ],
    [
      [0, 1, 0],
      [0, 0, 1],
      [1, 0, 0],
    ],
    [
      [0, 0, 1],
      [1, 0, 0],
      [0, 1, 0],
    ],
  ]
  for (const sign of [1, -1])
    for (const [u, v, w] of faces) {
      const base = verts.length / 6
      for (const sv of steps)
        for (const su of steps) {
          const corner = add(
            add(scale(u, su.s * sign), scale(v, sv.s)),
            scale(w, sign),
          )
          const normal = normalize(
            add(
              add(scale(u, Math.tan(su.a) * sign), scale(v, Math.tan(sv.a))),
              scale(w, sign),
            ),
          )
          verts.push(...corner, ...normal)
        }
      for (let y = 0; y < n - 1; y++)
        for (let x = 0; x < n - 1; x++) {
          const i = base + y * n + x
          index.push(i, i + 1, i + n + 1, i, i + n + 1, i + n)
        }
    }
  return { vertices: new Float32Array(verts), indices: new Uint16Array(index) }
}

/** Upright cylinder with rounded rims. */
export function cylinderMesh(sides: number, rounding: number): Mesh {
  const verts: number[] = []
  const index: number[] = []
  const rows: { y: number; r: number; ny: number; nr: number }[] = [
    { y: -1, r: 0, ny: -1, nr: 0 },
  ]
  for (const s of [-1, 1])
    for (let i = 0; i <= rounding; i++) {
      const a = (i / rounding) * (Math.PI / 2) - (s < 0 ? Math.PI / 2 : 0)
      rows.push({ y: s, r: 1, ny: Math.sin(a), nr: Math.cos(a) })
    }
  rows.push({ y: 1, r: 0, ny: 1, nr: 0 })
  for (const row of rows)
    for (let i = 0; i <= sides; i++) {
      const a = (i / sides) * Math.PI * 2
      verts.push(
        Math.sin(a) * row.r,
        row.y,
        Math.cos(a) * row.r,
        Math.sin(a) * row.nr,
        row.ny,
        Math.cos(a) * row.nr,
      )
    }
  const n = sides + 1
  for (let y = 0; y < rows.length - 1; y++)
    for (let x = 0; x < sides; x++) {
      const i = y * n + x
      index.push(i, i + 1, i + n + 1, i, i + n + 1, i + n)
    }
  return { vertices: new Float32Array(verts), indices: new Uint16Array(index) }
}

const PUFFS: [number, number, number, number][] = [
  [0, 0.02, 0, 0.52],
  [-0.5, -0.1, 0.05, 0.36],
  [0.52, -0.12, 0.03, 0.34],
  [-0.2, 0.28, -0.04, 0.4],
  [0.26, 0.16, 0.06, 0.38],
  [-0.78, -0.24, 0, 0.22],
  [0.8, -0.25, 0, 0.21],
  [0.05, -0.1, 0.24, 0.36],
]

function cloudDistance(p: Vec3) {
  let d = 9
  for (const [x, y, z, r] of PUFFS) {
    const e = length(sub(p, [x, y, z])) - r
    const h = Math.max(0.11 - Math.abs(d - e), 0) / 0.11
    d = Math.min(d, e) - h * h * 0.0275
  }
  // A flattish underside is what makes puffs read as a cloud.
  const f = -0.4 - p[1]
  const h = Math.max(0.16 - Math.abs(d - f), 0) / 0.16
  return Math.max(d, f) + h * h * 0.04
}

/** A sphere pushed out onto a blend of puffs: smooth, closed and light. */
export function cloudMesh(cols: number, rows: number): Mesh {
  const verts: number[] = []
  const index: number[] = []
  for (let y = 0; y <= rows; y++)
    for (let x = 0; x <= cols; x++) {
      const a = (x / cols) * Math.PI * 2
      const b = (y / rows - 0.5) * Math.PI
      const dir: Vec3 = [
        Math.sin(a) * Math.cos(b),
        Math.sin(b),
        Math.cos(a) * Math.cos(b),
      ]
      let lo = 0
      let hi = 1.3
      for (let i = 0; i < 22; i++) {
        const mid = (lo + hi) / 2
        if (cloudDistance(scale(dir, mid)) < 0) lo = mid
        else hi = mid
      }
      const p = scale(dir, lo)
      const e = 0.012
      const g = (v: Vec3) =>
        cloudDistance(add(p, scale(v, e))) - cloudDistance(sub(p, scale(v, e)))
      verts.push(...p, ...normalize([g([1, 0, 0]), g([0, 1, 0]), g([0, 0, 1])]))
    }
  const n = cols + 1
  for (let y = 0; y < rows; y++)
    for (let x = 0; x < cols; x++) {
      const i = y * n + x
      index.push(i, i + 1, i + n + 1, i, i + n + 1, i + n)
    }
  return { vertices: new Float32Array(verts), indices: new Uint16Array(index) }
}

/** Tube along a sampled curve. Vertex: position, normal, distance, link. */
export function tube(
  points: Vec3[],
  total: number,
  radius: number,
  link: number,
  base: number,
) {
  const sides = 10
  const verts: number[] = []
  const index: number[] = []
  points.forEach((p, i) => {
    const t = normalize(
      sub(
        points[Math.min(i + 1, points.length - 1)] as Vec3,
        points[Math.max(i - 1, 0)] as Vec3,
      ),
    )
    const side = normalize(cross(t, [0.01, 1, 0.02]))
    const up = cross(side, t)
    for (let s = 0; s <= sides; s++) {
      const a = (s / sides) * Math.PI * 2
      const n = add(scale(side, Math.cos(a)), scale(up, Math.sin(a)))
      verts.push(
        ...add(p, scale(n, radius)),
        ...n,
        (total * i) / (points.length - 1),
        link,
      )
      if (i < points.length - 1 && s < sides) {
        const k = base + i * (sides + 1) + s
        index.push(k, k + sides + 2, k + 1, k, k + sides + 1, k + sides + 2)
      }
    }
  })
  return { verts, index, count: verts.length / 8 }
}

// Hand written coastlines: land as longitude ranges, one row per 5 degrees
// from 80 north down to 55 south. Rough on purpose, the globe shows dots.
const LAND: number[][] = [
  [-95, -65, -60, -22, 15, 25, 55, 62, 95, 104],
  [-120, -82, -58, -20, 55, 60, 95, 112],
  [-160, -142, -128, -82, -54, -24, 20, 30, 68, 178],
  [-166, -88, -78, -64, -52, -39, -23, -15, 12, 40, 44, 178],
  [-162, -95, -77, -66, -47, -44, 6, 12, 15, 18, 23, 163],
  [-132, -82, -78, -60, -7, -2, 9, 13, 22, 137, 157, 161],
  [-127, -57, -4, 1, 3, 142, 155, 158],
  [-124, -66, -1, 29, 35, 39, 42, 50, 53, 141],
  [-124, -75, -9, 0, 14, 18, 20, 24, 27, 49, 54, 123, 126, 129, 139, 142],
  [-121, -77, -6, 10, 36, 119, 127, 129, 133, 140],
  [-115, -94, -92, -82, -10, 34, 35, 48, 51, 121, 130, 132],
  [-112, -98, -82, -80, -15, 36, 38, 50, 52, 57, 67, 89, 91, 119, 120, 122],
  [-105, -96, -90, -87, -78, -75, -73, -69, -17, 37, 41, 57, 73, 86, 94, 110],
  [-94, -84, -17, 39, 43, 51, 74, 80, 98, 108, 120, 122],
  [-85, -83, -75, -63, -15, 45, 47, 51, 76, 79, 104, 107, 123, 126],
  [-77, -53, -9, 47, 80, 82, 96, 98, 101, 103, 115, 118],
  [-80, -51, 9, 43, 99, 104, 109, 117, 120, 122, 131, 134],
  [-80, -36, 12, 39, 103, 106, 119, 122, 135, 146],
  [-77, -37, 13, 40, 108, 114, 141, 149],
  [-75, -39, 12, 41, 46, 50, 125, 136, 142, 145],
  [-70, -41, 13, 35, 44, 49, 119, 148],
  [-70, -48, 15, 35, 44, 47, 114, 153],
  [-71, -51, 17, 31, 115, 153],
  [-72, -58, 18, 26, 116, 120, 136, 150, 173, 175],
  [-73, -62, 144, 148, 175, 177],
  [-74, -66, 167, 171],
  [-75, -68],
  [-72, -67],
]

export const LAND_W = 144
export const LAND_H = 72

/** Land coverage map, 0 to 255, row 0 at the south pole. */
export function landMap() {
  const out = new Uint8Array(LAND_W * LAND_H)
  const inRow = (row: number, lon: number) => {
    const r = LAND[row]
    if (!r) return row > 29 ? 1 : 0
    for (let i = 0; i < r.length; i += 2)
      if (lon >= (r[i] ?? 0) - 1 && lon <= (r[i + 1] ?? 0) + 1) return 1
    return 0
  }
  for (let y = 0; y < LAND_H; y++)
    for (let x = 0; x < LAND_W; x++) {
      const lat = ((y + 0.5) / LAND_H) * 180 - 90
      const lon = ((x + 0.5) / LAND_W) * 360 - 180
      const row = (80 - lat) / 5
      const a = Math.floor(row)
      const f = row - a
      out[y * LAND_W + x] =
        255 * (inRow(a, lon) * (1 - f) + inRow(a + 1, lon) * f)
    }
  return out
}

// ref: 161cb4214846
