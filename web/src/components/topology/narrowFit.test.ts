import { describe, expect, it } from 'vitest'
import { NODE_WIDTH } from '../../lib/infraCanvasLayout'
import {
  NARROW_FIT_MIN_SCALE,
  NARROW_FIT_NODES,
  narrowFitViewport,
} from './narrowFit'

const grid = (n: number) =>
  Object.fromEntries(
    Array.from({ length: n }, (_, i) => [
      `n${i}`,
      { x: (i % 4) * (NODE_WIDTH + 40), y: Math.floor(i / 4) * 120 },
    ]),
  )
const size = { width: 390, height: 700 }

describe('narrowFitViewport', () => {
  it('never starts below the readable minimum scale', () => {
    const v = narrowFitViewport(grid(30), size)
    expect(v.scale).toBe(NARROW_FIT_MIN_SCALE)
  })

  it('anchors the first node at the inset when it overflows', () => {
    const v = narrowFitViewport(grid(30), size, {
      top: 60,
      right: 10,
      bottom: 10,
      left: 12,
    })
    expect(v.x).toBeCloseTo(12)
    expect(v.y).toBeCloseTo(60)
  })

  it('ignores nodes past the first batch', () => {
    const head = narrowFitViewport(grid(NARROW_FIT_NODES), size)
    expect(narrowFitViewport(grid(40), size)).toEqual(head)
  })

  it('keeps the normal fit when it is already readable', () => {
    const v = narrowFitViewport(grid(1), size)
    expect(v.scale).toBeGreaterThanOrEqual(NARROW_FIT_MIN_SCALE)
  })
})
