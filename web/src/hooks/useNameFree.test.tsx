import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, waitFor, act } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { NAME_CHECK_DEBOUNCE_MS, useNameFree } from './useNameFree'

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient()
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}

describe('useNameFree', () => {
  const fetchMock = vi.fn()
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.stubGlobal('fetch', fetchMock)
    fetchMock.mockReset()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('reports taken when the resource exists, after the debounce', async () => {
    fetchMock.mockResolvedValue({ ok: true })
    const { result, rerender } = renderHook(
      ({ n }) => useNameFree('app', n, true),
      { wrapper, initialProps: { n: 'w' } },
    )
    fetchMock.mockClear()
    rerender({ n: 'web' })
    expect(fetchMock).not.toHaveBeenCalled()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(NAME_CHECK_DEBOUNCE_MS + 10)
    })
    await waitFor(() => expect(result.current).toBe(false))
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/apps/web', {
      signal: expect.any(AbortSignal) as AbortSignal,
    })
  })

  it('reports free on a 404', async () => {
    fetchMock.mockResolvedValue({ ok: false })
    const { result } = renderHook(() => useNameFree('database', 'db1', true), {
      wrapper,
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(NAME_CHECK_DEBOUNCE_MS + 10)
    })
    await waitFor(() => expect(result.current).toBe(true))
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/databases/db1', {
      signal: expect.any(AbortSignal) as AbortSignal,
    })
  })
})
