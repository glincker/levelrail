import { describe, expect, it } from 'vitest'
import {
  COARSE_HIT_PX,
  COARSE_HIT_Y,
  coarseHitSize,
  coarseRectHeight,
} from './canvasHitArea'

describe('canvasHitArea', () => {
  it('grows a small control to the touch target at the phone floor', () => {
    expect(coarseHitSize(12, 0.5)).toBe(COARSE_HIT_PX / 0.5)
  })
  it('keeps the visual size when zoomed in past the target', () => {
    expect(coarseHitSize(20, 2)).toBe(22)
    expect(coarseHitSize(60, 1)).toBe(60)
  })
  it('ignores a bad scale', () => {
    expect(coarseHitSize(12, 0)).toBe(12)
  })
  it('only applies under a coarse pointer and reads the scale variable', () => {
    expect(COARSE_HIT_Y).toContain('--canvas-scale')
    expect(
      COARSE_HIT_Y.split(' ').every((c) => c.startsWith('pointer-coarse:')),
    ).toBe(true)
    expect(coarseRectHeight(32)).toMatch(/^pointer-coarse:/)
  })
})
