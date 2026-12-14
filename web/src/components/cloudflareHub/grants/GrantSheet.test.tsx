import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { Grant, GrantAction } from '../../../queries/cloudflareGrants'
import { GrantSheet } from './GrantSheet'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })

const actions: GrantAction[] = [
  { name: 'cloudflare.view', tier: 'read', areas: [] },
  { name: 'cloudflare.dns.write', tier: 'write', areas: ['dns'] },
  { name: 'cloudflare.tunnels.write', tier: 'write', areas: ['tunnels'] },
]

const grant: Grant = {
  id: 'g1',
  team_id: 't1',
  team_name: 'Platform',
  scope: 'zone:z1/area:dns',
  actions: [],
  expires_at: null,
  created_by: 'u1',
  created_at: '2026-12-01T00:00:00Z',
}

function stubMe(me: unknown, delayed = false) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.includes('/grants/me')) {
        return delayed
          ? new Promise<Response>(() => {})
          : Promise.resolve(json(me))
      }
      return Promise.resolve(json([]))
    }),
  )
}

const renderSheet = () =>
  renderWithQueryI18n(
    <GrantSheet
      grant={grant}
      actions={actions}
      zones={[]}
      onOpenExisting={vi.fn()}
      onClose={vi.fn()}
    />,
  )

describe('GrantSheet action filter', () => {
  it('offers only what the caller holds on the scope, parent scopes included', async () => {
    stubMe({
      root: false,
      effective: [
        { scope: 'zone:z1', actions: ['cloudflare.dns.write'] },
        { scope: 'zone:z2', actions: ['cloudflare.view'] },
      ],
    })
    renderSheet()
    expect(
      await screen.findByRole('checkbox', { name: 'Change DNS' }),
    ).toBeTruthy()
    expect(screen.queryByRole('checkbox', { name: 'View' })).toBeNull()
    expect(
      screen.queryByRole('checkbox', { name: 'Manage tunnels' }),
    ).toBeNull()
  })

  it('shows no actions while the caller access is loading', async () => {
    stubMe(null, true)
    renderSheet()
    await waitFor(() => expect(screen.queryAllByRole('checkbox')).toEqual([]))
  })
})
