import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useCanvasLayoutSync } from './useCanvasLayoutSync'

const wrap = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={new QueryClient()}>
    {children}
  </QueryClientProvider>
)

function reply(status: number, body: unknown = {}) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    }),
  )
}

describe('useCanvasLayoutSync', () => {
  const fetchMock = vi.fn()
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('loads positions, sends one PATCH per drag session, resets with DELETE', async () => {
    fetchMock.mockImplementation((_u: string, init?: RequestInit) =>
      init?.method === 'PATCH' || init?.method === 'DELETE'
        ? reply(200)
        : reply(200, { positions: { 'app:a': { x: 1, y: 2 } } }),
    )
    const { result } = renderHook(
      () => useCanvasLayoutSync('p1', true, vi.fn()),
      { wrapper: wrap },
    )
    await waitFor(() =>
      expect(result.current.server).toEqual({ 'app:a': { x: 1, y: 2 } }),
    )
    act(() => {
      result.current.queueMove('app:a', { x: 5, y: 5 })
      result.current.queueMove('app:b', { x: 6, y: 6 })
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000)
    })
    const patches = fetchMock.mock.calls.filter(
      (c) => (c[1] as RequestInit | undefined)?.method === 'PATCH',
    )
    expect(patches).toHaveLength(1)
    expect(JSON.parse((patches[0]?.[1] as RequestInit).body as string)).toEqual(
      {
        positions: { 'app:a': { x: 5, y: 5 }, 'app:b': { x: 6, y: 6 } },
      },
    )
    act(() => result.current.reset())
    expect(
      fetchMock.mock.calls.some(
        (c) => (c[1] as RequestInit | undefined)?.method === 'DELETE',
      ),
    ).toBe(true)
  })

  it('keeps positions local after a 403 and notes it once', async () => {
    fetchMock.mockImplementation((_u: string, init?: RequestInit) =>
      init?.method === 'PATCH'
        ? reply(403, { error: 'forbidden' })
        : reply(200, { positions: {} }),
    )
    const notice = vi.fn()
    const { result } = renderHook(
      () => useCanvasLayoutSync('p1', true, notice),
      { wrapper: wrap },
    )
    for (let i = 0; i < 2; i++) {
      act(() => result.current.queueMove('app:a', { x: i, y: i }))
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5000)
      })
    }
    expect(notice).toHaveBeenCalledTimes(1)
    expect(notice).toHaveBeenCalledWith('readOnly')
    const patches = fetchMock.mock.calls.filter(
      (c) => (c[1] as RequestInit | undefined)?.method === 'PATCH',
    )
    expect(patches).toHaveLength(1)
  })
})
