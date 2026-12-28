import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { createElement, type ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useInbox } from './inbox'

function wrapper({ children }: { children: ReactNode }) {
  return createElement(
    QueryClientProvider,
    { client: new QueryClient() },
    children,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useInbox paging', () => {
  it('follows next_cursor even when a page is short', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.includes('before=')
              ? [{ id: 'b' }]
              : [{ id: 'a', next_cursor: 'c1' }],
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useInbox(false), { wrapper })
    await waitFor(() => {
      expect(result.current.hasNextPage).toBe(true)
    })
    await act(async () => {
      await result.current.fetchNextPage()
    })
    await waitFor(() => {
      expect(result.current.hasNextPage).toBe(false)
    })
    expect(fetchMock.mock.calls.at(-1)?.[0]).toContain('before=c1')
  })
})
