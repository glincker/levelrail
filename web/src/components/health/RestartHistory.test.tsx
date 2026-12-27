import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { appRestartsQueryOptions } from '../../queries/restartHistory'
import { RestartHistory } from './RestartHistory'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))

describe('RestartHistory', () => {
  it('names the cause and offers the memory fix after an out of memory kill', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity } },
    })
    client.setQueryData(appRestartsQueryOptions('web').queryKey, [
      {
        at: new Date().toISOString(),
        container: 'web-a',
        exit_code: 137,
        oom_killed: true,
      },
    ])
    render(
      <QueryClientProvider client={client}>
        <RestartHistory app="web" />
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/137/)).toBeInTheDocument()
    expect(screen.getByRole('link')).toBeInTheDocument()
  })

  it('shows the load error with a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: false,
          status: 500,
          statusText: 'Server Error',
          json: () => Promise.resolve({ error: 'boom' }),
          text: () => Promise.resolve('{"error":"boom"}'),
          headers: new Headers({ 'Content-Type': 'application/json' }),
        } as unknown as Response),
      ),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <RestartHistory app="web" />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
    vi.unstubAllGlobals()
  })
})
