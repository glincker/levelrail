import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useSuppressBubble } from './getStartedBubble'
import { useGuideBubble } from './getStartedBubble'

vi.mock('@/hooks/useDemo', () => ({ useIsDemo: () => false }))
vi.mock('../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../hooks/useAuthUsername', () => ({ useAuthUsername: () => 'ops' }))
vi.mock('../queries/setupGuide', () => ({ useSetupGuide: () => ({}) }))

describe('useSuppressBubble', () => {
  it('suppresses the bubble only while an active caller is mounted', () => {
    const bubble = renderHook(() => useGuideBubble())
    expect(bubble.result.current.suppressed).toBe(false)
    const page = renderHook(() => {
      useSuppressBubble(true)
    })
    expect(bubble.result.current.suppressed).toBe(true)
    act(() => {
      page.unmount()
    })
    expect(bubble.result.current.suppressed).toBe(false)
  })
})
