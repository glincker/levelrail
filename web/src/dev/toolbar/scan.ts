// DEV only: pure geometry for the overflow and whitespace debugger; thresholds never ship.
export const GAP_THRESHOLD_PX = 48
export const FILL_THRESHOLD = 0.7
export const MIN_CARD_HEIGHT_PX = 120

export interface Box {
  top: number
  bottom: number
}

// Indexes of boxes that follow a vertical gap larger than the threshold.
export function findGaps(boxes: Box[], threshold = GAP_THRESHOLD_PX): number[] {
  const sorted = boxes
    .map((b, i) => ({ ...b, i }))
    .sort((a, b) => a.top - b.top)
  const hits: number[] = []
  let reach = Number.NEGATIVE_INFINITY
  for (const box of sorted) {
    if (reach !== Number.NEGATIVE_INFINITY && box.top - reach > threshold)
      hits.push(box.i)
    reach = Math.max(reach, box.bottom)
  }
  return hits
}

// Share of the parent's height that its children actually cover, top to lowest child bottom.
export function fillRatio(parent: Box, children: Box[]): number {
  const height = parent.bottom - parent.top
  if (height <= 0 || children.length === 0) return 1
  const lowest = Math.max(...children.map((c) => c.bottom))
  return Math.min(1, Math.max(0, (lowest - parent.top) / height))
}

export function isSparse(parent: Box, children: Box[]): boolean {
  return (
    parent.bottom - parent.top >= MIN_CARD_HEIGHT_PX &&
    fillRatio(parent, children) < FILL_THRESHOLD
  )
}
