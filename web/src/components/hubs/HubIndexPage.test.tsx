import type { ReactNode } from 'react'
import { cleanup, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { HubIndexPage } from './HubIndexPage'
import { HUBS } from '@/lib/hubRegistry'
import { findHub, type HubsResponse } from '@/queries/hubs'
import { hubStatusFromHealth } from '@/lib/hubRegistry'

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="#x">{children}</a>,
}))

function stubHubs(status: number, body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => {
      await Promise.resolve()
      return new Response(JSON.stringify(body), { status })
    }),
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('HubIndexPage states', () => {
  it('renders the list from the API with a connected badge and feature count', async () => {
    stubHubs(200, {
      hubs: [
        {
          id: 'cloudflare',
          connected: true,
          status: 'ok',
          features: ['dns', 'tunnels'],
        },
      ],
    })
    renderWithQueryI18n(<HubIndexPage />)
    expect(await screen.findByText('Connected')).toBeTruthy()
    expect(screen.getByText('Features: 2')).toBeTruthy()
  })

  it('shows the Connect action for a hub that is not connected', async () => {
    stubHubs(200, {
      hubs: [{ id: 'cloudflare', connected: false, status: 'disconnected' }],
    })
    renderWithQueryI18n(<HubIndexPage />)
    expect(await screen.findByText('Not connected')).toBeTruthy()
    expect(screen.getByText('Connect')).toBeTruthy()
  })

  it('falls back to the registry list on 404 without a load error', async () => {
    stubHubs(404, {})
    renderWithQueryI18n(<HubIndexPage />)
    expect(await screen.findByText('Cloudflare')).toBeTruthy()
    expect(screen.queryByText(/could not be loaded/)).toBeNull()
  })
})

describe('HubIndexPage summary counters', () => {
  it('shows counters for the keys present in summary', async () => {
    stubHubs(200, {
      hubs: [
        {
          id: 'cloudflare',
          connected: true,
          status: 'ok',
          checked_at: new Date(Date.now() - 180_000).toISOString(),
          summary: {
            zones: 3,
            dns_records: 12,
            tunnels: 2,
            tunnels_healthy: 1,
            drift_open: 4,
            future_key: 9,
          },
        },
      ],
    })
    renderWithQueryI18n(<HubIndexPage />)
    expect(await screen.findByText('Zones: 3')).toBeTruthy()
    expect(screen.getByText('DNS records: 12')).toBeTruthy()
    expect(screen.getByText('Tunnels: 1 of 2 healthy')).toBeTruthy()
    expect(screen.getByText('Open drift: 4')).toBeTruthy()
    expect(screen.getByText(/^Checked /)).toBeTruthy()
  })

  it('renders a non-root row with no counters, features or checked line', async () => {
    stubHubs(200, {
      hubs: [{ id: 'cloudflare', connected: true, status: 'ok' }],
    })
    renderWithQueryI18n(<HubIndexPage />)
    expect(await screen.findByText('Connected')).toBeTruthy()
    expect(
      screen.queryByText(/Zones:|DNS records:|Tunnels:|Open drift:/),
    ).toBeNull()
    expect(screen.queryByText(/^Checked /)).toBeNull()
    expect(screen.queryByText(/Features:/)).toBeNull()
  })

  it('shows the fixed error text on a degraded card', async () => {
    stubHubs(200, {
      hubs: [
        {
          id: 'cloudflare',
          connected: true,
          status: 'degraded',
          error: 'upstream unreachable',
        },
      ],
    })
    renderWithQueryI18n(<HubIndexPage />)
    expect(await screen.findByText('Degraded')).toBeTruthy()
    expect(screen.getByText('upstream unreachable')).toBeTruthy()
  })
})

describe('hub registry', () => {
  it('lists each provider with a unique id and route under /hubs', () => {
    expect(HUBS.map((h) => h.id)).toEqual([
      'cloudflare',
      'hetzner',
      'digitalocean',
      'aws',
      'instabox',
    ])
    for (const hub of HUBS) expect(hub.to).toBe(`/hubs/${hub.id}`)
  })

  it('maps API rows to status, and a missing row or 404 to no match', () => {
    const data: HubsResponse = {
      hubs: [{ id: 'cloudflare', connected: false, status: 'disconnected' }],
    }
    const row = findHub(data, 'cloudflare')
    expect(row && hubStatusFromHealth(row)).toBe('not-connected')
    expect(findHub(null, 'cloudflare')).toBeUndefined()
    expect(
      hubStatusFromHealth({ id: 'x', connected: true, status: 'ok' }),
    ).toBe('connected')
  })
})
