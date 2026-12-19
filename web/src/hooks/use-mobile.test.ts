import { renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { useIsMobile } from './use-mobile'

function setWidth(w: number) {
  Object.defineProperty(window, 'innerWidth', {
    value: w,
    configurable: true,
    writable: true,
  })
  window.matchMedia = ((q: string) => ({
    matches: false,
    media: q,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
}

describe('useIsMobile', () => {
  afterEach(() => setWidth(1024))

  it('seeds from the breakpoint argument on first render', () => {
    setWidth(700)
    expect(renderHook(() => useIsMobile(640)).result.current).toBe(false)
    expect(renderHook(() => useIsMobile(1100)).result.current).toBe(true)
    setWidth(1000)
    expect(renderHook(() => useIsMobile(1100)).result.current).toBe(true)
    expect(renderHook(() => useIsMobile()).result.current).toBe(false)
  })
})
