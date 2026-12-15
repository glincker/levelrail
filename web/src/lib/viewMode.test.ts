import { describe, expect, it } from 'vitest'
import { resolveViewMode } from './viewMode'

const base = { fallback: 'dashboard', canvasAvailable: true } as const

describe('resolveViewMode', () => {
  it('lets the URL beat account, device and default', () => {
    expect(
      resolveViewMode({
        ...base,
        url: 'canvas',
        account: 'dashboard',
        device: 'dashboard',
      }),
    ).toBe('canvas')
  })
  it('lets the account beat the device, and the device beat the default', () => {
    expect(
      resolveViewMode({ ...base, account: 'canvas', device: 'dashboard' }),
    ).toBe('canvas')
    expect(resolveViewMode({ ...base, device: 'canvas' })).toBe('canvas')
    expect(resolveViewMode(base)).toBe('dashboard')
  })
  it('uses the surface default when nothing is chosen', () => {
    expect(resolveViewMode({ ...base, fallback: 'canvas' })).toBe('canvas')
  })
  it('forces the dashboard when canvas is unavailable', () => {
    expect(
      resolveViewMode({
        ...base,
        canvasAvailable: false,
        url: 'canvas',
        account: 'canvas',
        device: 'canvas',
        fallback: 'canvas',
      }),
    ).toBe('dashboard')
  })
})
