import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import i18n from '../../i18n'
import en from '../../locales/en/reclaimableMemory.json'
import { ReclaimableMemoryCard } from './ReclaimableMemoryCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))

i18n.addResourceBundle('en', 'reclaimableMemory', en)

const fetchMock = vi.fn<typeof fetch>()

function renderCard() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <ReclaimableMemoryCard />
    </QueryClientProvider>,
  )
}

describe('ReclaimableMemoryCard', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  it('lists candidates and why others were left alone', async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          host_total_bytes: 4 * 1024 ** 3,
          host_available_bytes: 1024 ** 3,
          expected_bytes: 100 * 1024 ** 2,
          candidates: [
            {
              app: 'web',
              memory_bytes: 200 * 1024 ** 2,
              expected_bytes: 100 * 1024 ** 2,
            },
          ],
          skipped: [
            { app: 'db', reason: 'database' },
            {
              app: 'api',
              reason: 'limit_applied',
              applied: {
                previous_memory_bytes: 512 * 1024 ** 2,
                memory_bytes: 250 * 1024 ** 2,
                applied_at: '2027-01-01T00:00:00Z',
              },
            },
          ],
        }),
      ),
    )
    renderCard()
    expect(
      await screen.findByText('Up to 100 MiB could be reclaimed'),
    ).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
    expect(screen.getByText('Databases are left alone')).toBeInTheDocument()
    // Restore only where a limit is applied, even for an app no longer a candidate.
    expect(
      screen.getByRole('button', { name: 'Restore the memory limit of api' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Restore the memory limit of web' }),
    ).not.toBeInTheDocument()
  })

  it('applies a limit after showing the old and new one', async () => {
    const mib = 1024 ** 2
    fetchMock.mockImplementation((input, init) => {
      const url = input instanceof Request ? input.url : input.toString()
      const body =
        init?.method === 'POST'
          ? {
              app: 'web',
              previous_memory_bytes: 512 * mib,
              memory_bytes: 250 * mib,
              applied_live: true,
            }
          : url.endsWith('/apps/web')
            ? { name: 'web', resources: { memory_bytes: 512 * mib } }
            : {
                host_total_bytes: 1024 * mib,
                host_available_bytes: 512 * mib,
                expected_bytes: 100 * mib,
                candidates: [
                  {
                    app: 'web',
                    memory_bytes: 200 * mib,
                    expected_bytes: 100 * mib,
                  },
                ],
                skipped: [],
              }
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    const user = userEvent.setup()
    renderCard()
    await user.click(
      await screen.findByRole('button', {
        name: 'Set a memory limit for web',
      }),
    )
    expect(
      await screen.findByText('Current limit: 512 MiB'),
    ).toBeInTheDocument()
    expect(screen.getByText('New limit: about 250 MiB')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Set limit' }))
    expect(
      await screen.findByText(
        'web: memory limit changed from 512 MiB to 250 MiB.',
      ),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/reclaim-limit',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ margin_percent: 25 }),
      }),
    )
  })

  it('stays hidden on a server without the report', async () => {
    fetchMock.mockResolvedValue(new Response('{}', { status: 404 }))
    renderCard()
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByText('Reclaimable memory')).not.toBeInTheDocument()
  })
})
