import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { HostReadinessCard } from './HostReadinessCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

describe('HostReadinessCard', () => {
  it('offers a retry when the checks fail to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    render(
      <AllI18n>
        <QueryClientProvider
          client={
            new QueryClient({ defaultOptions: { queries: { retry: false } } })
          }
        >
          <HostReadinessCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByRole('button', { name: /retry/i }),
    ).toBeInTheDocument()
    vi.unstubAllGlobals()
  })

  it('shows the fix for a warning and hides checks that do not apply', async () => {
    const client = new QueryClient()
    client.setQueryData(['doctor', 'host-readiness'], {
      platform: 'linux',
      results: [
        {
          check: 'clock_sync',
          status: 'warn',
          message: 'clock is not synced',
          fix: 'enable timesyncd',
        },
        { check: 'mac_only', status: 'not_applicable', message: '' },
      ],
    })
    render(
      <AllI18n>
        <QueryClientProvider client={client}>
          <HostReadinessCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(await screen.findByText('enable timesyncd')).toBeInTheDocument()
    expect(screen.queryByText('mac_only')).not.toBeInTheDocument()
  })
})
