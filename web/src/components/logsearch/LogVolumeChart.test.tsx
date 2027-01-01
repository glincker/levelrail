import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { LogVolumeChart } from './LogVolumeChart'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('LogVolumeChart', () => {
  it('lists counts and sets the range from the keyboard', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              from: '2026-12-30T10:00:00.000Z',
              to: '2026-12-30T10:02:00.000Z',
              bucket_seconds: 60,
              total: 3,
              buckets: [
                {
                  start: '2026-12-30T10:00:00.000Z',
                  total: 3,
                  levels: { error: 2, info: 1 },
                },
              ],
            }),
          ),
        ),
      ),
    )
    const onSelect = vi.fn()
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <LogVolumeChart
            params={{
              q: '',
              level: '',
              sources: ['app'],
              fromIso: '2026-12-30T10:00:00.000Z',
              toIso: '2026-12-30T10:02:00.000Z',
            }}
            onSelect={onSelect}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(await screen.findByRole('table')).toHaveTextContent('3')
    const bar = screen.getByRole('button')
    bar.focus()
    await userEvent.keyboard('{Enter}')
    expect(onSelect).toHaveBeenCalledWith(
      '2026-12-30T10:00:00.000Z',
      '2026-12-30T10:01:00.000Z',
    )
  })

  it('offers a retry when the counts fail to load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'volume unavailable' }), {
          status: 500,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider
          client={
            new QueryClient({ defaultOptions: { queries: { retry: false } } })
          }
        >
          <LogVolumeChart
            params={{
              q: '',
              level: '',
              sources: ['app'],
              fromIso: '2026-12-30T10:00:00.000Z',
              toIso: '2026-12-30T10:02:00.000Z',
            }}
            onSelect={vi.fn()}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
