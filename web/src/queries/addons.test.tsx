import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetAddonCache } from '../i18n/addons'
import { clearStoredUsername, setStoredUsername } from '../lib/authStore'
import { useAddons } from './addons'

function wrap() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return function Wrap({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  }
}

describe('useAddons', () => {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response('', { status: 404 })),
  )

  beforeEach(() => {
    fetchMock.mockClear()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    resetAddonCache()
    clearStoredUsername()
  })

  it('does not query while signed out', async () => {
    clearStoredUsername()
    const { result } = renderHook(() => useAddons(), { wrapper: wrap() })
    await Promise.resolve()
    expect(result.current.fetchStatus).toBe('idle')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('queries once when signed in and treats a 404 as settled', async () => {
    setStoredUsername('ada')
    const { result } = renderHook(() => useAddons(), { wrapper: wrap() })
    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true)
    })
    expect(result.current.data).toBeNull()
    expect(result.current.isStale).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
