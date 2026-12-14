import { afterEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { useTunnelStatus } from './cloudflareTunnels'

vi.mock('@/lib/pollTier', () => ({ pollMs: () => 20 }))

afterEach(() => {
  vi.unstubAllGlobals()
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    value: 'visible',
  })
})

const setVisibility = (state: 'hidden' | 'visible') => {
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    value: state,
  })
  document.dispatchEvent(new Event('visibilitychange'))
}

describe('useTunnelStatus polling', () => {
  it('stops polling while the page is hidden and resumes when visible', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ connectors: [], checked_at: '' }), {
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    )
    const { unmount } = renderHook(() => useTunnelStatus('t1'), { wrapper })
    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThan(2))

    setVisibility('hidden')
    await new Promise((r) => setTimeout(r, 40))
    const frozen = fetchMock.mock.calls.length
    await new Promise((r) => setTimeout(r, 150))
    expect(fetchMock.mock.calls.length).toBe(frozen)

    setVisibility('visible')
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(frozen),
    )
    unmount()
  })
})
