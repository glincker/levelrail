// Touch hit areas inside the zoomed layer: a control must stay about 44 CSS px on screen at any zoom.
export const CANVAS_SCALE_VAR = '--canvas-scale'
export const COARSE_HIT_PX = Number(
  import.meta.env.VITE_CANVAS_COARSE_HIT_PX ?? 44,
)

// Layer-space size a control needs so it measures `target` px on screen, never below its visual size.
export function coarseHitSize(
  visual: number,
  scale: number,
  target: number = COARSE_HIT_PX,
): number {
  if (!(scale > 0)) return visual
  return Math.max(visual, target / scale)
}

const SIZE = `max(100%,calc(${COARSE_HIT_PX}px/var(${CANVAS_SCALE_VAR},1)))`
const BASE =
  "pointer-coarse:before:absolute pointer-coarse:before:left-1/2 pointer-coarse:before:top-1/2 pointer-coarse:before:content-[''] pointer-coarse:before:-translate-x-1/2 pointer-coarse:before:-translate-y-1/2"

// Invisible pseudo-element hit area on both axes; the host must be positioned.
export const COARSE_HIT = `${BASE} pointer-coarse:before:[width:${SIZE}] pointer-coarse:before:[height:${SIZE}]`
// Height only, for controls packed side by side in a row.
export const COARSE_HIT_Y = `${BASE} pointer-coarse:before:w-full pointer-coarse:before:[height:${SIZE}]`
// SVG header band: grow the transparent rect, keeping its visual minimum.
export const coarseRectHeight = (visual: number) =>
  `pointer-coarse:[height:max(${visual}px,calc(${COARSE_HIT_PX}px/var(${CANVAS_SCALE_VAR},1)))]`

// ref: b0c34d5fb9ff
