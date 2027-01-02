import { fireEvent, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { AppUsageCard } from './AppUsageCard'
import { DiskMap } from './DiskMap'
import { stackApps } from './stackApps'

const at = '2026-01-01T00:00:00Z'
const app = (name: string, memory: number, limit = 0) => ({
  app: name,
  memory_bytes: memory,
  cpu_percent: 1,
  memory_limit_bytes: limit,
  cpu: [{ timestamp: at, value: 1 }],
  memory: [{ timestamp: at, value: memory }],
})

function stubFetch(body: unknown) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status: 200 })),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('server usage', () => {
  it('folds apps past the limit into one other series', () => {
    const { series, rows } = stackApps(
      [app('a', 1), app('b', 5), app('c', 2)],
      'memory',
      1,
      'Other',
    )
    expect(series.map((s) => s.label)).toEqual(['b', 'Other'])
    expect(rows[0]).toMatchObject({ s0: 5, other: 3 })
  })

  it('offers a limit on the biggest user', async () => {
    stubFetch({ apps: [app('big', 900), app('small', 1)] })
    await renderInRouter(<AppUsageCard nodeId="local" />)
    const link = await screen.findByRole('link', { name: 'Set a limit' })
    expect(link.getAttribute('href')).toBe('/apps/big/resources')
  })

  it('removes only the chosen app images after confirming', async () => {
    const fetchMock = stubFetch({
      apps: [
        {
          app: 'web',
          image_bytes: 2048,
          volume_bytes: 0,
          log_bytes: 0,
          total_bytes: 2048,
          reclaim_image_ids: ['sha256:old'],
          reclaim_image_bytes: 2048,
          logs_over_budget: false,
        },
      ],
      build_cache_bytes: 0,
      build_cache_reclaimable_bytes: 0,
      unavailable: [],
    })
    await renderInRouter(<DiskMap />)
    fireEvent.click(await screen.findByRole('button', { name: /old images/ }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reclaim' }))
    await vi.waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/images/remove',
        expect.objectContaining({
          body: JSON.stringify({ ids: ['sha256:old'] }),
        }),
      ),
    )
  })
})
