import type { CanvasPositions, Point } from './infraCanvasLayout'

// Debounce for the layout PATCH, seeded from the build env.
export const CANVAS_LAYOUT_SAVE_MS = Number(
  import.meta.env.VITE_CANVAS_LAYOUT_SAVE_MS ?? 600,
)

export type LayoutPatch = Record<string, Point | null>

export interface SaveBatcher {
  add: (id: string, to: Point | null) => void
  flush: () => void
  cancel: () => void
}

// Collects moved nodes and sends them as one patch after the quiet period,
// so a drag session never costs more than one request.
export function createSaveBatcher(
  send: (patch: LayoutPatch) => void,
  ms: number = CANVAS_LAYOUT_SAVE_MS,
): SaveBatcher {
  let pending: LayoutPatch = {}
  let timer: ReturnType<typeof setTimeout> | undefined
  const flush = () => {
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    if (Object.keys(pending).length === 0) return
    const out = pending
    pending = {}
    send(out)
  }
  return {
    add(id, to) {
      pending[id] = to
      if (timer !== undefined) clearTimeout(timer)
      timer = setTimeout(flush, ms)
    },
    flush,
    cancel() {
      if (timer !== undefined) clearTimeout(timer)
      timer = undefined
      pending = {}
    },
  }
}

// Existing browser positions seed an empty server row once, never overwrite one.
export function shouldUploadLocal(
  server: CanvasPositions,
  local: CanvasPositions,
): boolean {
  return Object.keys(server).length === 0 && Object.keys(local).length > 0
}

// ref: 7f9adda7d8b3
