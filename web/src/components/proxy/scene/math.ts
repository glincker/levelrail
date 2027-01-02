// Small vector and matrix helpers, so the scene needs no 3D library.
export type Vec3 = readonly [number, number, number]

export const add = (a: Vec3, b: Vec3): Vec3 => [
  a[0] + b[0],
  a[1] + b[1],
  a[2] + b[2],
]
export const sub = (a: Vec3, b: Vec3): Vec3 => [
  a[0] - b[0],
  a[1] - b[1],
  a[2] - b[2],
]
export const scale = (a: Vec3, s: number): Vec3 => [
  a[0] * s,
  a[1] * s,
  a[2] * s,
]
export const dot = (a: Vec3, b: Vec3) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
export const cross = (a: Vec3, b: Vec3): Vec3 => [
  a[1] * b[2] - a[2] * b[1],
  a[2] * b[0] - a[0] * b[2],
  a[0] * b[1] - a[1] * b[0],
]
export const length = (a: Vec3) => Math.hypot(a[0], a[1], a[2])
export const normalize = (a: Vec3): Vec3 => scale(a, 1 / (length(a) || 1))
export const clamp = (v: number, lo: number, hi: number) =>
  Math.min(hi, Math.max(lo, v))

export interface Basis {
  right: Vec3
  up: Vec3
  forward: Vec3
}

/** Camera axes for a view that orbits the origin; forward points into the scene. */
export function orbitBasis(yaw: number, pitch: number): Basis {
  const forward: Vec3 = [
    -Math.sin(yaw) * Math.cos(pitch),
    -Math.sin(pitch),
    -Math.cos(yaw) * Math.cos(pitch),
  ]
  const right = normalize(cross(forward, [0, 1, 0]))
  return { right, up: cross(right, forward), forward }
}

/** Column-major view matrix for WebGL. */
export function viewMatrix(eye: Vec3, { right, up, forward }: Basis) {
  return new Float32Array([
    right[0],
    up[0],
    -forward[0],
    0,
    right[1],
    up[1],
    -forward[1],
    0,
    right[2],
    up[2],
    -forward[2],
    0,
    -dot(right, eye),
    -dot(up, eye),
    dot(forward, eye),
    1,
  ])
}

/** Perspective matrix with a lens shift, so the fit never distorts the view. */
export function perspective(
  tanX: number,
  tanY: number,
  shiftX: number,
  shiftY: number,
  near: number,
  far: number,
) {
  const d = near - far
  return new Float32Array([
    1 / tanX,
    0,
    0,
    0,
    0,
    1 / tanY,
    0,
    0,
    -shiftX,
    -shiftY,
    (near + far) / d,
    -1,
    0,
    0,
    (2 * near * far) / d,
    0,
  ])
}

export function ortho(half: number, near: number, far: number) {
  const d = near - far
  return new Float32Array([
    1 / half,
    0,
    0,
    0,
    0,
    1 / half,
    0,
    0,
    0,
    0,
    2 / d,
    0,
    0,
    0,
    (near + far) / d,
    1,
  ])
}

export function multiply(a: Float32Array, b: Float32Array) {
  const out = new Float32Array(16)
  for (let c = 0; c < 4; c++)
    for (let r = 0; r < 4; r++) {
      let sum = 0
      for (let k = 0; k < 4; k++)
        sum += (a[k * 4 + r] ?? 0) * (b[c * 4 + k] ?? 0)
      out[c * 4 + r] = sum
    }
  return out
}

/** Smooth curve through the points, sampled at even steps along its length. */
export function sampleCurve(points: Vec3[], steps: number) {
  const dense: Vec3[] = []
  const at = (i: number) => points[clamp(i, 0, points.length - 1)] as Vec3
  for (let i = 0; i < points.length - 1; i++) {
    const [p0, p1, p2, p3] = [at(i - 1), at(i), at(i + 1), at(i + 2)]
    for (let s = 0; s < 24; s++) {
      const t = s / 24
      const k = (n: 0 | 1 | 2) =>
        0.5 *
        (2 * p1[n] +
          (p2[n] - p0[n]) * t +
          (2 * p0[n] - 5 * p1[n] + 4 * p2[n] - p3[n]) * t * t +
          (3 * p1[n] - p0[n] - 3 * p2[n] + p3[n]) * t * t * t)
      dense.push([k(0), k(1), k(2)])
    }
  }
  dense.push(at(points.length - 1))
  const acc = [0]
  for (let i = 1; i < dense.length; i++)
    acc.push(
      (acc[i - 1] ?? 0) + length(sub(dense[i] as Vec3, dense[i - 1] as Vec3)),
    )
  const total = acc[acc.length - 1] ?? 0
  const out: Vec3[] = []
  let j = 1
  for (let i = 0; i <= steps; i++) {
    const want = (total * i) / steps
    while (j < dense.length - 1 && (acc[j] ?? 0) < want) j++
    const from = acc[j - 1] ?? 0
    const span = (acc[j] ?? 0) - from || 1
    const a = dense[j - 1] as Vec3
    out.push(
      add(
        a,
        scale(sub(dense[j] as Vec3, a), clamp((want - from) / span, 0, 1)),
      ),
    )
  }
  return { points: out, length: total }
}

// ref: 16d019ebc5ff
