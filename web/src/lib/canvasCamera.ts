import type { Insets, Point, Rect, Viewport } from './infraCanvasLayout'
import { clampScale } from './infraCanvasLayout'

interface Size {
  width: number
  height: number
}

// CSS cubic-bezier solved for y at a given x, so JS tweens match CSS easing.
export function cubicBezier(
  x1: number,
  y1: number,
  x2: number,
  y2: number,
): (t: number) => number {
  const ax = 3 * x1 - 3 * x2 + 1
  const bx = 3 * x2 - 6 * x1
  const cx = 3 * x1
  const ay = 3 * y1 - 3 * y2 + 1
  const by = 3 * y2 - 6 * y1
  const cy = 3 * y1
  const sx = (s: number) => ((ax * s + bx) * s + cx) * s
  const sy = (s: number) => ((ay * s + by) * s + cy) * s
  return (x) => {
    if (x <= 0) return 0
    if (x >= 1) return 1
    let lo = 0
    let hi = 1
    let s = x
    for (let i = 0; i < 24; i++) {
      const v = sx(s)
      if (Math.abs(v - x) < 1e-5) break
      if (v < x) lo = s
      else hi = s
      s = (lo + hi) / 2
    }
    return sy(s)
  }
}

// Zoom moves in log space so a 0.5 to 2 move feels even, and the world point
// at the screen centre travels in a straight line.
export function lerpViewport(
  a: Viewport,
  b: Viewport,
  t: number,
  size: Size,
): Viewport {
  const scale = Math.exp(Math.log(a.scale) * (1 - t) + Math.log(b.scale) * t)
  const ca = {
    x: (size.width / 2 - a.x) / a.scale,
    y: (size.height / 2 - a.y) / a.scale,
  }
  const cb = {
    x: (size.width / 2 - b.x) / b.scale,
    y: (size.height / 2 - b.y) / b.scale,
  }
  const cx = ca.x + (cb.x - ca.x) * t
  const cy = ca.y + (cb.y - ca.y) * t
  return {
    scale,
    x: size.width / 2 - cx * scale,
    y: size.height / 2 - cy * scale,
  }
}

const NO_INSET: Insets = { top: 0, right: 0, bottom: 0, left: 0 }

// Centres a world rect in the free area, at the wanted zoom unless it would not fit.
export function focusViewport(
  rect: Rect,
  size: Size,
  inset: Insets = NO_INSET,
  wantedScale: number,
): Viewport {
  const freeW = Math.max(1, size.width - inset.left - inset.right)
  const freeH = Math.max(1, size.height - inset.top - inset.bottom)
  const scale = clampScale(
    Math.min(wantedScale, freeW / rect.width, freeH / rect.height),
  )
  return {
    scale,
    x: inset.left + (freeW - rect.width * scale) / 2 - rect.x * scale,
    y: inset.top + (freeH - rect.height * scale) / 2 - rect.y * scale,
  }
}

export interface TweenOptions {
  from: Viewport
  to: Viewport
  size: Size
  ms: number
  ease: (t: number) => number
  onFrame: (v: Viewport) => void
  onDone: (v: Viewport) => void
  now?: () => number
  raf?: (cb: (time: number) => void) => number
  caf?: (id: number) => void
}

// Drives a camera move off rAF. Returns a cancel that stops without a final frame.
export function runTween(o: TweenOptions): () => void {
  const now = o.now ?? (() => performance.now())
  const raf = o.raf ?? ((cb) => window.requestAnimationFrame(cb))
  const caf = o.caf ?? ((id) => window.cancelAnimationFrame(id))
  const start = now()
  let id = 0
  let live = true
  const step = () => {
    if (!live) return
    const t = o.ms <= 0 ? 1 : Math.min(1, (now() - start) / o.ms)
    if (t >= 1) {
      live = false
      o.onDone(o.to)
      return
    }
    o.onFrame(lerpViewport(o.from, o.to, o.ease(t), o.size))
    id = raf(step)
  }
  id = raf(step)
  return () => {
    live = false
    caf(id)
  }
}

export function rectCenter(r: Rect): Point {
  return { x: r.x + r.width / 2, y: r.y + r.height / 2 }
}

// ref: f930a19e4acf
