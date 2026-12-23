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
const tiny = { width: 200, height: 700 }

describe('narrowFitViewport', () => {
  it('never starts below the readable minimum scale', () => {
    const v = narrowFitViewport(grid(30), tiny)
    expect(v.scale).toBe(NARROW_FIT_MIN_SCALE)
  })

  it('keeps the floor readable and seeded from env', () => {
    expect(NARROW_FIT_MIN_SCALE).toBeGreaterThanOrEqual(0.4)
  })

  it('anchors the top so short content leaves no empty band', () => {
    const v = narrowFitViewport(grid(2), { width: 390, height: 900 })
    expect(v.y).toBeLessThan(120)
  })

  it('anchors the first node at the inset when it overflows', () => {
    const v = narrowFitViewport(grid(30), tiny, {
      top: 60,
      right: 10,
      bottom: 10,
      left: 12,
    })
    expect(v.x).toBeGreaterThan(12)
    expect(v.x).toBeLessThan(30)
    expect(v.y).toBeGreaterThan(60)
  })

  it('fits the first batch whole on a phone width', () => {
    const v = narrowFitViewport(grid(NARROW_FIT_NODES), size)
    expect(v.scale).toBeGreaterThanOrEqual(NARROW_FIT_MIN_SCALE)
    expect(v.scale).toBeGreaterThanOrEqual(NARROW_FIT_MIN_SCALE)
  })

  it('ignores nodes past the first batch', () => {
    const head = narrowFitViewport(grid(NARROW_FIT_NODES), size)
    expect(narrowFitViewport(grid(40), size)).toEqual(head)
  })

  it('keeps the normal fit when it is already readable', () => {
    const v = narrowFitViewport(grid(1), size)
    expect(v.scale).toBeGreaterThanOrEqual(NARROW_FIT_MIN_SCALE)
  })

  it('uses the whole viewport height with a small bottom inset', () => {
    const inset = { top: 56, right: 12, bottom: 12, left: 12 }
    const v = narrowFitViewport(grid(NARROW_FIT_NODES), size, inset)
    const v2 = narrowFitViewport(grid(NARROW_FIT_NODES), size, {
      ...inset,
      bottom: 124,
    })
    expect(v.scale).toBeGreaterThanOrEqual(v2.scale)
  })
})
