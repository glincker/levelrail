import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { OwnCertCoverageCard } from './OwnCertCoverageCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('OwnCertCoverageCard', () => {
  it('shows a load error with retry when coverage fails', async () => {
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
        <OwnCertCoverageCard />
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
