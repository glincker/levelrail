import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { DatabasesI18n } from '../../test/databasesI18n'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import { DatabaseSizeTrend } from './DatabaseSizeTrend'

function renderTrend(engine: string) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <DatabasesI18n>
        <DatabaseSizeTrend
          database={{ name: 'orders', engine } as DatabaseListEntry}
        />
      </DatabasesI18n>
    </QueryClientProvider>,
  )
}

describe('DatabaseSizeTrend', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('totals tables and indexes and shows the change', async () => {
    const points = (a: number, b: number) => [
      { at: '2026-12-01T00:00:00Z', bytes: a },
      { at: '2026-12-02T00:00:00Z', bytes: b },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          json: () =>
            Promise.resolve({
              series: [
                { schema: 'p', table: 't', points: points(1024, 2048) },
                {
                  schema: 'p',
                  table: 't',
                  index: 'i',
                  points: points(0, 1024),
                },
              ],
            }),
        }),
      ),
    )
    renderTrend('postgres')
    expect(await screen.findByText('3.0 KiB')).toBeInTheDocument()
    expect(screen.getByText('+2.0 KiB in 7 days')).toBeInTheDocument()
  })

  it('does not ask engines without growth samples', () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    renderTrend('redis')
    expect(screen.getByText('-')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
