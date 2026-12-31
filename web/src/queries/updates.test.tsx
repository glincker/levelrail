import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useCheckForUpdates } from './updates'

function setup(body: object) {
  const fetchMock = vi.fn(() => Promise.resolve(Response.json(body)))
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient()
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  const { result } = renderHook(() => useCheckForUpdates(), { wrapper })
  return { fetchMock, check: result.current }
}

afterEach(() => vi.unstubAllGlobals())

describe('useCheckForUpdates', () => {
  it('asks the server to skip its release cache', async () => {
    const { fetchMock, check } = setup({ current_version: 'v1.0.0' })
    await expect(check()).resolves.toBe(true)
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/updates?refresh=true', {
      signal: expect.any(AbortSignal) as AbortSignal,
    })
  })

  it('reports a lookup the server could not complete', async () => {
    const { check } = setup({ current_version: 'v1.0.0', check_failed: true })
    await expect(check()).resolves.toBe(false)
  })
})
