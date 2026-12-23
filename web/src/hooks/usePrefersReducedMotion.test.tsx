import { afterEach, describe, expect, it } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { usePrefersReducedMotion } from './usePrefersReducedMotion'

afterEach(() => document.documentElement.removeAttribute('data-motion'))

describe('usePrefersReducedMotion', () => {
  it('follows the app data-motion setting live', async () => {
    const { result } = renderHook(() => usePrefersReducedMotion())
    expect(result.current).toBe(false)
    await act(async () => {
      document.documentElement.setAttribute('data-motion', 'on')
      await Promise.resolve()
    })
    expect(result.current).toBe(true)
  })
})
