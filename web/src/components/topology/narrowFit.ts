import {
  fitViewport,
  type CanvasPositions,
  type Insets,
  type Viewport,
} from '../../lib/infraCanvasLayout'

// Narrow screens start on the first nodes at a readable size; the user pans for the rest.
export const NARROW_FIT_MIN_SCALE = 0.6
export const NARROW_FIT_NODES = 8

export function narrowFitViewport(
  positions: CanvasPositions,
  size: { width: number; height: number },
  inset?: Insets,
): Viewport {
  const head = Object.fromEntries(
    Object.entries(positions).slice(0, NARROW_FIT_NODES),
  )
  const fitted = fitViewport(head, size, inset)
  if (fitted.scale >= NARROW_FIT_MIN_SCALE) return fitted
  const pts = Object.values(head)
  if (pts.length === 0) return fitted
  const minX = Math.min(...pts.map((p) => p.x))
  const minY = Math.min(...pts.map((p) => p.y))
  const pad = inset ?? { left: 48, top: 48 }
  // Anchored top left: centring an overflowing graph would hide the first node.
  return {
    scale: NARROW_FIT_MIN_SCALE,
    x: pad.left - minX * NARROW_FIT_MIN_SCALE,
    y: pad.top - minY * NARROW_FIT_MIN_SCALE,
  }
}
