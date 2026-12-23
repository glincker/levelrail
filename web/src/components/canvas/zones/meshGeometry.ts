export interface Box {
  x: number
  y: number
  w: number
  h: number
}

// Cards sit on top, so a line has to run through open space: under a row, or between rows.
export function linkPath(a: Box, b: Box): string {
  const [left, right] = a.x <= b.x ? [a, b] : [b, a]
  const [top, low] = a.y <= b.y ? [a, b] : [b, a]
  if (low.y >= top.y + top.h) {
    const x1 = top.x + top.w / 2
    const x2 = low.x + low.w / 2
    const y1 = top.y + top.h
    const bend = (low.y - y1) / 2
    return `M${x1},${y1} C${x1},${y1 + bend} ${x2},${low.y - bend} ${x2},${low.y}`
  }
  // Leaving off centre keeps two lines from one card apart.
  const x1 = left.x + left.w * 0.7
  const x2 = right.x + right.w * 0.3
  const y1 = left.y + left.h
  const y2 = right.y + right.h
  const floor = Math.max(y1, y2) + 24 + Math.min(x2 - x1, 800) * 0.06
  return `M${x1},${y1} C${x1},${floor} ${x2},${floor} ${x2},${y2}`
}

// ref: 2d51e58c58f3
