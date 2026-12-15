import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useSlowAfter } from './useSlowAfter'

afterEach(() => vi.useRealTimers())

describe('useSlowAfter', () => {
  it('flips after the cap while active and resets when idle', () => {
    vi.useFakeTimers()
    const { result, rerender } = renderHook(({ on }) => useSlowAfter(on, 100), {
      initialProps: { on: true },
    })
    expect(result.current).toBe(false)
    act(() => {
      vi.advanceTimersByTime(100)
    })
    expect(result.current).toBe(true)
    rerender({ on: false })
    expect(result.current).toBe(false)
  })
})
