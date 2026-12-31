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
  domains: ['web.example.com'],
  status: { label: 'Healthy', variant: 'success' },
} as unknown as AppListEntry

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppsTable TLS column', () => {
  it('does not say No domain for a domain without a certificate', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve([]),
        } as unknown as Response),
      ),
    )
    await renderInRouter(
      <AppsTable
        apps={[app]}
        staticNames={new Set()}
        selected={[]}
        onSelect={() => {}}
      />,
    )
    expect(
      (await screen.findAllByText('No certificate yet')).length,
    ).toBeGreaterThan(0)
    expect(screen.queryByText('No domain')).toBeNull()
  })
})
