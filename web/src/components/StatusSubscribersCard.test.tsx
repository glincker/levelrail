import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { StatusSubscribersCard } from './StatusSubscribersCard'

const downloadCsv = vi.hoisted(() => vi.fn())
vi.mock('@/lib/csvExport', () => ({ downloadCsv }))

describe('StatusSubscribersCard', () => {
  it('offers a retry when the list cannot load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <StatusSubscribersCard />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(fetchMock.mock.calls.length).toBeGreaterThan(1)
    })
  })

  it('sends no delete before the confirm button', async () => {
    const fetchMock = vi.fn((_input: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : new Response(
              JSON.stringify({
                enabled: true,
                mail_ready: true,
                confirmed: 1,
                pending: 0,
                subscribers: [
                  {
                    id: 's1',
                    email: 'a@example.com',
                    status: 'confirmed',
                    created_at: '2026-10-30T00:00:00Z',
                  },
                ],
              }),
              { status: 200 },
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <StatusSubscribersCard />
        </AllI18n>
      </QueryClientProvider>,
    )
    const deletes = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')

    fireEvent.click(
      await screen.findByRole('button', { name: 'Remove a@example.com' }),
    )
    expect(deletes()).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    await waitFor(() => {
      expect(deletes()).toHaveLength(1)
    })
  })
})

describe('StatusSubscribersCard search', () => {
  it('exports only the rows the search leaves', async () => {
    const sub = (id: string, email: string) => ({
      id,
      email,
      status: 'confirmed',
      created_at: '2026-10-30T00:00:00Z',
    })
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        Response.json({
          enabled: true,
          mail_ready: true,
          confirmed: 2,
          pending: 0,
          subscribers: [sub('s1', 'a@example.com'), sub('s2', 'b@example.com')],
        }),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <StatusSubscribersCard />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.change(await screen.findByRole('searchbox'), {
      target: { value: 'b@' },
    })
    expect(screen.queryByText('a@example.com')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Export shown' }))
    expect(downloadCsv).toHaveBeenCalledWith('status-subscribers.csv', [
      ['Email', 'Status'],
      ['b@example.com', 'Confirmed'],
    ])
  })
})
