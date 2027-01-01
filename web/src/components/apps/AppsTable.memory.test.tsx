import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { formatBytes } from '../../lib/format'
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

function stub(status: number) {
  const fetchMock = vi.fn((url: string) => {
    const usage = String(url).includes('/apps/resource-usage')
    const code = usage ? status : 200
    const body = usage
      ? [
          {
            name: 'web',
            memory_usage_bytes: 52428800,
            memory_limit_bytes: 268435456,
          },
        ]
      : []
    return Promise.resolve({
      ok: code === 200,
      status: code,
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

describe('AppsTable memory column', () => {
  it('shows used and limit per app', async () => {
    stub(200)
    await table()
    const text = `${formatBytes(52428800)} / ${formatBytes(268435456)}`
    expect((await screen.findAllByText(text)).length).toBeGreaterThan(0)
  })

  it('has no column when telemetry is not configured', async () => {
    const fetchMock = stub(501)
    await table()
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([u]) =>
          String(u).includes('/apps/resource-usage'),
        ),
      ).toBe(true)
    })
    expect(screen.queryByText('Memory')).toBeNull()
  })
})
