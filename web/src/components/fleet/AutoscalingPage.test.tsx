import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AutoscalingPage } from './AutoscalingPage'
import { AllI18n } from '@/test/allI18n'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

const policy = (current: number) => ({
  current,
  effective_min: 1,
  effective_max: 4,
})

describe('AutoscalingPage', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('reads every policy in one request, those at maximum first', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/api/v1/apps-autoscale')
              ? { apps: { api: policy(2), web: policy(4) } }
              : [{ name: 'api' }, { name: 'web' }, { name: 'plain' }],
          ),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AutoscalingPage />
      </QueryClientProvider>,
      { wrapper: AllI18n },
    )
    await screen.findByText('web')
    expect(screen.getAllByRole('link').map((e) => e.textContent)).toEqual([
      'web',
      'api',
    ])
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
