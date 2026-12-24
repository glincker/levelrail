import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PipelineAttentionStrip } from './PipelineAttentionStrip'
import { AllI18n } from '@/test/allI18n'

afterEach(() => vi.unstubAllGlobals())

describe('PipelineAttentionStrip', () => {
  it('offers to rerun recent failures', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json({
            runs: url.includes('status=failed')
              ? [
                  {
                    id: 'r1',
                    app: 'api',
                    pipeline: 'ci',
                    number: 1,
                    status: 'failed',
                    created_at: new Date(Date.now() - 60000).toISOString(),
                    approval_pending: false,
                    hold_pending: false,
                  },
                ]
              : [],
          }),
        ),
      ),
    )
    const router = createRouter({
      routeTree: createRootRoute({ component: PipelineAttentionStrip }),
      history: createMemoryHistory(),
    })
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByRole('button', { name: 'Rerun failed' }),
    ).toBeTruthy()
  })
})
