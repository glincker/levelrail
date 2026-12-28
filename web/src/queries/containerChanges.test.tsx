import { renderHook } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { appKeys } from './apps'
import { useApplyLockdown } from './containerChanges'

describe('useApplyLockdown', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('marks only this app stale so a later save keeps the lock-down', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({})))),
    )
    const client = createTestQueryClient()
    client.setQueryData(appKeys.detail('demo'), {})
    client.setQueryData(appKeys.detail('other'), {})
    const { result } = renderHook(() => useApplyLockdown('demo'), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    })

    await result.current.mutateAsync({ tmpfs: ['/tmp'], volumes: [] })

    expect(client.getQueryState(appKeys.detail('demo'))?.isInvalidated).toBe(
      true,
    )
    expect(client.getQueryState(appKeys.detail('other'))?.isInvalidated).toBe(
      false,
    )
  })
})
