import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { TelemetryStorageCard } from './TelemetryStorageCard'

vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

const storage = {
  budget_bytes: 1 << 30,
  budget_auto: true,
  enforce: false,
  live_bytes: 2 * (1 << 30),
  over_budget: true,
  days_until_full: 0,
  sources: [
    {
      source: 'logs',
      bytes: 1 << 30,
      rows: 10,
      trimmable: true,
      growth_bytes_per_day: 0,
    },
  ],
}

function reply(body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
}

afterEach(() => vi.unstubAllGlobals())

describe('TelemetryStorageCard', () => {
  it('warns without enforcement and previews what would go', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/preview')) {
          return reply({
            over_budget: true,
            need_bytes: 5,
            unmet_bytes: 0,
            cuts: [{ source: 'logs', rows: 4, bytes: 2048, apps: ['web'] }],
          })
        }
        if (url.includes('/settings/runtime')) return reply({ settings: [] })
        return reply(storage)
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TelemetryStorageCard />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText(/nothing is deleted until enforcement/i),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Trim now' })).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }))
    expect(await screen.findByText(/4 oldest rows/)).toBeInTheDocument()
    expect(screen.getByRole('switch')).not.toBeChecked()
    expect(
      screen.getByRole('link', { name: 'See log volume by app' }),
    ).toHaveAttribute('href', '/settings/observability')
  })
})
