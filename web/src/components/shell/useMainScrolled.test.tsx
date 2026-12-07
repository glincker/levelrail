import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MAIN_SENTINEL_ATTR, useMainScrolled } from './useMainScrolled'

let notify: (intersecting: boolean) => void = () => {}

describe('useMainScrolled', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(cb: IntersectionObserverCallback) {
          notify = (isIntersecting) =>
            cb(
              [{ isIntersecting } as IntersectionObserverEntry],
              this as unknown as IntersectionObserver,
            )
        }
        observe() {}
        disconnect() {}
      },
    )
    document.body.innerHTML = `<div ${MAIN_SENTINEL_ATTR}></div>`
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('flips when the sentinel leaves and re-enters the viewport', () => {
    const { result } = renderHook(() => useMainScrolled())
    expect(result.current).toBe(false)
    act(() => notify(false))
    expect(result.current).toBe(true)
    act(() => notify(true))
    expect(result.current).toBe(false)
  })
})
