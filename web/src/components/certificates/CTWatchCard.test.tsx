import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CTWatchCard } from './CTWatchCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

afterEach(() => vi.unstubAllGlobals())

describe('CTWatchCard', () => {
  it('shows why a manual check failed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? new Response(JSON.stringify({ error: 'search service down' }), {
                status: 502,
              })
            : new Response(
                JSON.stringify({
                  enabled: true,
                  interval: '24h',
                  checked: 0,
                  findings: [],
                }),
              ),
        ),
      ),
    )
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={qc}>
        <AllI18n>
          <CTWatchCard />
        </AllI18n>
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Check now' }),
    )
    expect(await screen.findByText(/search service down/)).toBeInTheDocument()
  })
})
