import {
  BADGE_RISE,
  fitViewport,
  NODE_HEIGHT,
  PHONE_MIN_SCALE,
  type FitExtra,
  type CanvasPositions,
  type Insets,
  type Viewport,
} from '../../lib/infraCanvasLayout'

// Narrow screens never go below a readable scale; the graph is anchored top left and panned.
export const NARROW_FIT_MIN_SCALE = PHONE_MIN_SCALE
export const NARROW_FIT_NODES = 8
// Lane labels sit above their lane on a phone, so no left gutter is needed.
export const NARROW_LABEL_RISE = 22
const NARROW_EXTRA: FitExtra = {
  left: 8,
  top: BADGE_RISE + NARROW_LABEL_RISE,
  right: 8,
  bottom: 16,
}

export function narrowFitViewport(
  positions: CanvasPositions,
  size: { width: number; height: number },
  inset?: Insets,
): Viewport {
  const all = Object.entries(positions).slice(0, NARROW_FIT_NODES)
  // Frame only the rows that fit in the viewport at the floor scale; the rest is a pan away.
  const freeH = size.height - (inset?.top ?? 48) - (inset?.bottom ?? 48)
  const firstY = Math.min(...all.map(([, p]) => p.y))
  const fits = all.filter(
    ([, p]) =>
      (p.y + NODE_HEIGHT - firstY + NARROW_EXTRA.top + NARROW_EXTRA.bottom) *
        NARROW_FIT_MIN_SCALE <=
      freeH,
  )
  const head = Object.fromEntries(
    fits.length > 0 ? fits : all.filter(([, p]) => p.y === firstY),
  )
  const fitted = fitViewport(head, size, inset, NARROW_EXTRA)
  const pts = Object.values(head)
  if (pts.length === 0) return fitted
  const scale = Math.max(fitted.scale, NARROW_FIT_MIN_SCALE)
  const minX = Math.min(...pts.map((p) => p.x))
  const minY = Math.min(...pts.map((p) => p.y))
  const pad = inset ?? { left: 48, top: 48 }
  // Top anchored so short content leaves no empty bands; left anchored when it
  // overflows, since centring would hide the first node.
  return {
    scale,
    x:
      fitted.scale >= NARROW_FIT_MIN_SCALE
        ? fitted.x
        : pad.left + NARROW_EXTRA.left - minX * scale,
    y: pad.top + NARROW_EXTRA.top - minY * scale,
  }
}

// ref: f84559f870c1
