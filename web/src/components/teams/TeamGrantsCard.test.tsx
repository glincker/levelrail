import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import TeamGrantsCard from './TeamGrantsCard'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const list = {
  grants: [
    {
      id: 'g1',
      team_id: 't1',
      team_name: 'Platform',
      scope: 'account/area:tunnels',
      actions: ['cloudflare.tunnels.write'],
      expires_at: null,
      created_by: 'root',
      created_at: '2026-12-01T00:00:00Z',
    },
  ],
  actions: [{ name: 'cloudflare.tunnels.write', tier: 'write', areas: [] }],
  never_grantable: [],
}

function stub(status: number, body: unknown) {
  const urls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      urls.push(url)
      return Promise.resolve(
        url.includes('/grants') ? json(body, status) : json({ zones: [] }),
      )
    }),
  )
  return urls
}

describe('TeamGrantsCard', () => {
  it('shows read-only chips and a link to the Grants tab', async () => {
    const urls = stub(200, list)
    renderWithQueryI18n(<TeamGrantsCard teamId="t1" />)
    expect(await screen.findByText('Manage tunnels')).toBeTruthy()
    expect(screen.getByText('Tunnels')).toBeTruthy()
    expect(
      screen.getByRole('link', { name: 'Manage grants' }).getAttribute('href'),
    ).toBe('/hubs/cloudflare?tab=grants')
    expect(urls[0]).toContain('team_id=t1')
  })

  it.each([403, 404, 501])('hides quietly on %i', async (status) => {
    const urls = stub(status, { error: 'nope' })
    const { container } = renderWithQueryI18n(<TeamGrantsCard teamId="t1" />)
    await waitFor(() => expect(urls.length).toBeGreaterThan(0))
    await waitFor(() => expect(container.textContent).toBe(''))
  })
})
