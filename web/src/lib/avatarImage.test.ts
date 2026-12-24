import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  CENTERED,
  clampView,
  loadAvatarSource,
  resolveTokens,
} from './avatarImage'

afterEach(() => vi.unstubAllGlobals())

describe('clampView', () => {
  it('moves only along the long side at zoom 1', () => {
    const v = clampView(400, 200, { zoom: 1, x: 9, y: 9 })
    expect(v.x).toBe(0.5)
    expect(v.y).toBeCloseTo(0)
  })

  it('gives more room when zoomed and bounds the zoom', () => {
    expect(clampView(200, 200, { zoom: 2, x: -9, y: 0.1 })).toEqual({
      zoom: 2,
      x: -0.5,
      y: 0.1,
    })
    expect(clampView(200, 200, { ...CENTERED, zoom: 99 }).zoom).toBe(4)
  })
})

describe('loadAvatarSource', () => {
  it('shrinks a large photo and frees the original', async () => {
    const close = vi.fn()
    const decode = vi
      .fn()
      .mockResolvedValueOnce({ width: 6000, height: 4096, close })
      .mockResolvedValueOnce({ width: 1500, height: 1024 })
    vi.stubGlobal('createImageBitmap', decode)
    const out = await loadAvatarSource(new Blob(['x']))
    expect(out.height).toBe(1024)
    expect(decode.mock.calls[1]?.[1]).toMatchObject({
      resizeWidth: 1500,
      resizeHeight: 1024,
    })
    expect(close).toHaveBeenCalled()
  })
})

describe('resolveTokens', () => {
  it('writes the color values into the saved picture', () => {
    const el = document.createElement('div')
    el.style.setProperty('--avatar-ink', 'white')
    document.body.append(el)
    expect(resolveTokens('<text fill="var(--avatar-ink)"/>', el)).toBe(
      '<text fill="white"/>',
    )
    expect(() => resolveTokens('fill="var(--missing)"', el)).toThrow()
    el.remove()
  })
})
