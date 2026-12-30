import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { provisionKeys, useCachedProvision } from './databaseProvision'

describe('useCachedProvision', () => {
  it('reads the progress attempt without fetching', () => {
    const fetched = vi.fn()
    vi.stubGlobal('fetch', fetched)
    const client = new QueryClient()
    client.setQueryData(provisionKeys.one('main'), { status: 'in_progress' })
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    )
    const { result } = renderHook(() => useCachedProvision('main'), { wrapper })
    expect(result.current?.status).toBe('in_progress')
    expect(fetched).not.toHaveBeenCalled()
    vi.unstubAllGlobals()
  })
})
