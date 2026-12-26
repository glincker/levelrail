import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CertUsedBy } from './CertUsedBy'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CertUsedBy', () => {
  it('shows a load error with retry when the domain list fails', async () => {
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
        <CertUsedBy
          hosts={['www.example.com']}
          dashboardHost={undefined}
          label="1 host"
        />
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('button'))
    expect(
      await screen.findByRole('button', {
        name: /routeError\.unreachable\.retry|try again|retry/i,
      }),
    ).toBeInTheDocument()
    expect(screen.getByText('www.example.com')).toBeInTheDocument()
  })
})
