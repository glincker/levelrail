import { renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { useMountedOnce } from './lazyDialog'

describe('useMountedOnce', () => {
  it('stays false until opened and true after close', () => {
    const { result, rerender } = renderHook(
      ({ open }) => useMountedOnce(open),
      {
        initialProps: { open: false },
      },
    )
    expect(result.current).toBe(false)
    rerender({ open: true })
    expect(result.current).toBe(true)
    rerender({ open: false })
    expect(result.current).toBe(true)
  })
})
