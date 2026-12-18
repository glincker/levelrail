// Camera motion knobs: build-time env with shipped defaults, one place for every duration and curve.
export const CAMERA_FOCUS_MS = Number(
  import.meta.env.VITE_CANVAS_FOCUS_MS ?? 280,
)
export const CAMERA_ENTER_MS = Number(
  import.meta.env.VITE_CANVAS_ENTER_MS ?? 360,
)
// Zoom a focused card settles at, before it is capped to what fits.
export const CAMERA_FOCUS_SCALE = Number(
  import.meta.env.VITE_CANVAS_FOCUS_SCALE ?? 1.2,
)
// World px the expanded panel adds under a card, used to frame card plus panel.
export const EXPAND_PANEL_HEIGHT = 96
export const CAMERA_EASE: readonly [number, number, number, number] = [
  0.2, 0, 0, 1,
]

// ref: 7f775bfe876b
