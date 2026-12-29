import { renderHook } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import i18n from 'i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { useApproveDeployApproval } from './deployApprovals'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('words a stale hold refusal with what moved', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        Response.json(
          {
            error:
              'not approved: the app changed since this was requested (env, image); the agent must send the request again',
            code: 'plan_stale',
          },
          { status: 409 },
        ),
      ),
    ),
  )
  vi.spyOn(i18n, 't').mockImplementation(
    ((key: string, opts: { moved: string }) =>
      `${key}: ${opts.moved}`) as typeof i18n.t,
  )
  const client = createTestQueryClient()
  const { result } = renderHook(() => useApproveDeployApproval(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  await expect(result.current.mutateAsync({ id: 'dpa1' })).rejects.toThrow(
    'stale.approve: env, image',
  )
})
