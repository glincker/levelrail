import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import type { AppListEntry } from '../../types/appDetail'
import { AppsTable } from './AppsTable'

const app = {
  name: 'web',
  node_id: 'local',
  image: 'nginx:1.27',
  port: 80,
  domains: [],
  status: { label: 'Healthy', variant: 'success' },
} as unknown as AppListEntry

function stub(configured: boolean) {
  const fetchMock = vi.fn((url: string) => {
    const body = String(url).includes('/usage/report')
      ? {
          configured,
          currency: 'USD',
          resources: [{ key: 'web', kind: 'app', name: 'web', total: 12.5 }],
        }
      : []
    return Promise.resolve({
      ok: true,
      status: 200,
      json: () => Promise.resolve(body),
    } as unknown as Response)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function table() {
  return renderInRouter(
    <AppsTable
      apps={[app]}
      staticNames={new Set()}
      selected={[]}
      onSelect={() => {}}
    />,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppsTable cost column', () => {
  it('shows month to date per app from one report request', async () => {
    const fetchMock = stub(true)
    await table()
    expect((await screen.findAllByText(/12\.50/)).length).toBeGreaterThan(0)
    expect(
      fetchMock.mock.calls.filter(([u]) => String(u).includes('/usage/report')),
    ).toHaveLength(1)
  })

  it('has no column when prices are not configured', async () => {
    stub(false)
    await table()
    expect(screen.queryByText('Cost MTD')).toBeNull()
  })
})
