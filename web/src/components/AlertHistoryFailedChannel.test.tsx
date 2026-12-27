import { screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AlertHistoryTable } from './AlertHistoryTable'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('@tanstack/react-router', () => ({
  useRouter: () => ({}),
  Link: ({ children, to }: { children: ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const entry = {
  at: '2026-09-01T00:00:00Z',
  rule_id: 'r1',
  rule_name: 'High CPU',
  rule_kind: 'custom',
  event: 'resolved',
}

describe('AlertHistoryTable failed delivery', () => {
  it('leads to the channels page only for a failed send', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(
              url.includes('alert-history')
                ? [
                    {
                      ...entry,
                      id: 'h1',
                      outcome: 'failed',
                      channel_id: 'c1',
                      error: 'status 410',
                    },
                    { ...entry, id: 'h2', outcome: 'sent', channel_id: 'c1' },
                  ]
                : [],
            ),
        }),
      ),
    )
    renderWithQueryI18n(<AlertHistoryTable />)
    const links = await screen.findAllByRole('link', { name: 'Check channel' })
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', '/settings/notification-channels')
  })
})
