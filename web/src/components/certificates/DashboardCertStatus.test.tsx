import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DashboardCertStatus } from './DashboardCertStatus'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DashboardCertStatus', () => {
  it('shows a load error with retry instead of nothing', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <DashboardCertStatus />
      </QueryClientProvider>,
    )

    const retry = await screen.findByRole('button', {
      name: /routeError\.unreachable\.retry|try again|retry/i,
    })
    const before = fetchMock.mock.calls.length
    await user.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})
