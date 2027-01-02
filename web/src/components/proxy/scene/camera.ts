// Camera for the proxy scene: fits the whole layout into the canvas, leaving
// pixel margins for the HTML labels, and projects points for those labels.
import {
  dot,
  multiply,
  orbitBasis,
  perspective,
  scale,
  sub,
  viewMatrix,
  type Vec3,
} from './math'

export interface Insets {
  top: number
  right: number
  bottom: number
  left: number
}

const DISTANCE = 27
const CENTRE: Vec3 = [-0.6, 0.6, 0]

export interface Fit {
  tanX: number
  tanY: number
  shiftX: number
  shiftY: number
}

/** Perspective slope of a point as seen from the eye: x and y over depth. */
function slope(p: Vec3, yaw: number, pitch: number) {
  const basis = orbitBasis(yaw, pitch)
  const rel = sub(p, sub(CENTRE, scale(basis.forward, DISTANCE)))
  const depth = dot(rel, basis.forward)
  return [dot(rel, basis.right) / depth, dot(rel, basis.up) / depth] as const
}

export function fitCamera(
  bounds: Vec3[],
  yaw: number,
  pitch: number,
  width: number,
  height: number,
  inset: Insets,
): Fit {
  const seen = bounds.map((p) => slope(p, yaw, pitch))
  const xs = seen.map((s) => s[0])
  const ys = seen.map((s) => s[1])
  const [x0, x1] = [Math.min(...xs), Math.max(...xs)]
  const [y0, y1] = [Math.min(...ys), Math.max(...ys)]
  const roomX = Math.max(width - inset.left - inset.right, 40)
  const roomY = Math.max(height - inset.top - inset.bottom, 40)
  const zoom = Math.min(roomX / (x1 - x0), roomY / (y1 - y0))
  const tanX = width / 2 / zoom
  const tanY = height / 2 / zoom
  const midX = ((inset.left + roomX / 2) / width) * 2 - 1
  const midY = 1 - ((inset.top + roomY / 2) / height) * 2
  return {
    tanX,
    tanY,
    shiftX: midX - (x0 + x1) / 2 / tanX,
    shiftY: midY - (y0 + y1) / 2 / tanY,
  }
}

export interface Camera {
  eye: Vec3
  right: Vec3
  up: Vec3
  viewProj: Float32Array
  /** Canvas position of a point, in CSS pixels. */
  place: (p: Vec3) => readonly [number, number]
}

export function makeCamera(
  fit: Fit,
  yaw: number,
  pitch: number,
  width: number,
  height: number,
): Camera {
  const basis = orbitBasis(yaw, pitch)
  const eye = sub(CENTRE, scale(basis.forward, DISTANCE))
  const lens = perspective(fit.tanX, fit.tanY, fit.shiftX, fit.shiftY, 8, 60)
  return {
    eye,
    right: basis.right,
    up: basis.up,
    viewProj: multiply(lens, viewMatrix(eye, basis)),
    place: (p) => {
      const [x, y] = slope(p, yaw, pitch)
      return [
        ((x / fit.tanX + fit.shiftX + 1) / 2) * width,
        ((1 - y / fit.tanY - fit.shiftY) / 2) * height,
      ]
    },
  }
}

// ref: 9f6f15ebadac
