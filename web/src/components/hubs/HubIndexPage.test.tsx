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

describe('hub registry', () => {
  it('lists Cloudflare with a unique id and route under /hubs', () => {
    expect(HUBS.map((h) => h.id)).toEqual(['cloudflare'])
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
