import { describe, expect, it } from 'vitest'
import { parseShellMode, resolveShellMode } from './viewMode'

describe('resolveShellMode', () => {
  it('prefers url, then account, then device, then classic', () => {
    const base = { canvasAvailable: true }
    expect(
      resolveShellMode({ ...base, url: 'canvas', account: 'classic' }),
    ).toBe('canvas')
    expect(
      resolveShellMode({ ...base, account: 'canvas', device: 'classic' }),
    ).toBe('canvas')
    expect(resolveShellMode({ ...base, device: 'canvas' })).toBe('canvas')
    expect(resolveShellMode(base)).toBe('classic')
  })
  it('is classic when the canvas flag is off', () => {
    expect(resolveShellMode({ url: 'canvas', canvasAvailable: false })).toBe(
      'classic',
    )
  })
  it('rejects unknown values', () => {
    expect(parseShellMode('dashboard')).toBeUndefined()
  })
})
