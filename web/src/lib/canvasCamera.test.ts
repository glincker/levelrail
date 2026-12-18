import { describe, expect, it } from 'vitest'
import {
  cubicBezier,
  focusViewport,
  lerpViewport,
  runTween,
} from './canvasCamera'

const size = { width: 1000, height: 600 }

describe('canvasCamera', () => {
  it('easing hits both ends and stays monotonic', () => {
    const e = cubicBezier(0.2, 0, 0, 1)
    expect(e(0)).toBe(0)
    expect(e(1)).toBe(1)
    let prev = 0
    for (let i = 1; i <= 10; i++) {
      const v = e(i / 10)
      expect(v).toBeGreaterThanOrEqual(prev)
      prev = v
    }
    expect(e(0.5)).toBeGreaterThan(0.5)
  })

  it('lerp reaches both ends and moves zoom in log space', () => {
    const a = { x: 0, y: 0, scale: 0.5 }
    const b = { x: -300, y: -100, scale: 2 }
    expect(lerpViewport(a, b, 0, size)).toEqual(a)
    const end = lerpViewport(a, b, 1, size)
    expect(end.x).toBeCloseTo(b.x)
    expect(end.scale).toBeCloseTo(b.scale)
    expect(lerpViewport(a, b, 0.5, size).scale).toBeCloseTo(1)
  })

  it('focus centres the rect and caps zoom to what fits', () => {
    const rect = { x: 100, y: 200, width: 220, height: 100 }
    const v = focusViewport(rect, size, undefined, 1.2)
    expect(v.scale).toBe(1.2)
    expect(rect.x * v.scale + v.x + (rect.width * v.scale) / 2).toBeCloseTo(500)
    expect(rect.y * v.scale + v.y + (rect.height * v.scale) / 2).toBeCloseTo(
      300,
    )
    const tight = focusViewport(
      rect,
      { width: 110, height: 600 },
      undefined,
      1.2,
    )
    expect(tight.scale).toBeCloseTo(0.5)
  })

  it('tween runs frames then done, and cancel stops it', () => {
    let t = 0
    const queue: Array<(n: number) => void> = []
    const frames: number[] = []
    let done = 0
    const base = {
      from: { x: 0, y: 0, scale: 1 },
      to: { x: -100, y: 0, scale: 1 },
      size,
      ms: 100,
      ease: (x: number) => x,
      onFrame: (v: { x: number }) => frames.push(v.x),
      onDone: () => {
        done++
      },
      now: () => t,
      raf: (cb: (n: number) => void) => queue.push(cb),
      caf: () => undefined,
    }
    const cancel = runTween(base)
    t = 50
    queue.shift()?.(t)
    expect(frames).toHaveLength(1)
    expect(frames[0]).toBeCloseTo(-50)
    t = 120
    queue.shift()?.(t)
    expect(done).toBe(1)

    const stop = runTween(base)
    stop()
    queue.shift()?.(t)
    expect(done).toBe(1)
    cancel()
  })
})
