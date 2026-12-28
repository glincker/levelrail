import { afterEach, describe, expect, it, vi } from 'vitest'
import { setAppBadge } from './appBadge'

afterEach(() => vi.unstubAllGlobals())

describe('setAppBadge', () => {
  it('sets and clears the badge', () => {
    const set = vi.fn(() => Promise.resolve())
    const clear = vi.fn(() => Promise.resolve())
    vi.stubGlobal('navigator', { setAppBadge: set, clearAppBadge: clear })
    setAppBadge(3)
    setAppBadge(0)
    expect(set).toHaveBeenCalledWith(3)
    expect(clear).toHaveBeenCalledTimes(1)
  })

  it('does nothing where unsupported', () => {
    vi.stubGlobal('navigator', {})
    expect(() => {
      setAppBadge(2)
    }).not.toThrow()
  })
})
