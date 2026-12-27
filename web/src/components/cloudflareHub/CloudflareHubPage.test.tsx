import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import {
  createTokenUrl,
  expiryState,
  hubAction,
  permissionStatus,
} from '@/lib/cloudflareHub'
import type { CloudflareHub } from '../../queries/cloudflareHub'
import { CloudflareHubPage } from './CloudflareHubPage'

vi.mock('../../queries/cloudflareGrants', async (orig) => ({
  ...(await orig<typeof import('../../queries/cloudflareGrants')>()),
  useGrantsMe: () => ({ data: { root: true } }),
}))
vi.mock('@tanstack/react-router', () => ({
  useRouter: () => null,
  useMatches: () => [],
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const feat = (feature: string, enabled: boolean, scope = '') => ({
  feature,
  enabled,
  evidence: enabled ? ('granted' as const) : ('probe_denied' as const),
  missing_scope: scope,
  edit_url: scope ? 'https://dash.cloudflare.com/acc1/api-tokens' : '',
  edit_proven: false,
})

const connected: CloudflareHub = {
  connected: true,
  check: {
    status: 'active',
    valid: true,
    token_type: 'account',
    account_id: 'acc1',
    permissions_readable: true,
    permission_groups: [],
    edit_proven_note: '',
    checked_at: '2026-12-13T10:00:00Z',
    features: [
      feat('dns', true),
      feat('r2', false, 'Account: Workers R2 Storage: Edit'),
    ],
  },
  help: {
    token_url: 'https://dash.cloudflare.com/profile/api-tokens',
    recommended_permissions: [
      { name: 'Zone: DNS: Edit', optional: false, features: ['dns'] },
    ],
  },
}

function stub(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        // Inventory endpoints answer 501 (no store), which hides that UI.
        new Response(JSON.stringify(url.endsWith('/cloudflare') ? body : {}), {
          status: url.endsWith('/cloudflare') ? 200 : 501,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    ),
  )
}

describe('lib', () => {
  it('derives expiry, the header action and permission status', () => {
    const now = Date.parse('2026-12-13T00:00:00Z')
    expect(expiryState('2026-12-20T00:00:00Z', now, 14).state).toBe('soon')
    expect(expiryState(undefined, now).state).toBe('none')
    expect(createTokenUrl(undefined)).toContain('permissionGroupKeys=')
    expect(hubAction(connected, now)).toBe('fix')
    expect(hubAction({ ...connected, connected: false }, now)).toBe('connect')
    const p = { name: 'x', optional: false, features: ['r2'] }
    expect(permissionStatus(p, connected.check!)).toBe('missing')
  })
})

describe('CloudflareHubPage', () => {
  it('overview names the missing scope and the header offers to fix it', async () => {
    stub(connected)
    renderWithQueryI18n(<CloudflareHubPage />)
    expect(
      await screen.findByText(/Needs Account: Workers R2 Storage: Edit/),
    ).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Fix permissions' })).toBeTruthy()
    expect(screen.getByRole('tab', { name: 'Network' })).toBeTruthy()
  })

  it('not connected shows the three step flow with a Connect button', async () => {
    stub({ connected: false, help: connected.help })
    renderWithQueryI18n(<CloudflareHubPage />)
    expect(
      await screen.findByRole('link', { name: 'Create token' }),
    ).toBeTruthy()
    expect(
      screen.getAllByRole('button', { name: 'Connect' }).length,
    ).toBeGreaterThan(0)
  })

  it('selects the tab named by the tab param and its panel', async () => {
    stub(connected)
    renderWithQueryI18n(<CloudflareHubPage initialTab="activity" />)
    const tab = await screen.findByRole('tab', { name: 'Activity' })
    expect(tab).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tab', { name: 'Audit' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByRole('tabpanel')).toHaveAttribute(
      'aria-labelledby',
      'cf-tab-activity',
    )
  })

  it('survives a summary whose drift is an object (issue 2082)', async () => {
    const summary = { drift: { total: 2, by_kind: { dns: 2 } } }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.endsWith('/cloudflare')
          ? connected
          : url.endsWith('/inventory/summary')
            ? summary
            : null
        return Promise.resolve(
          new Response(JSON.stringify(body ?? {}), {
            status: body ? 200 : 501,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    renderWithQueryI18n(<CloudflareHubPage initialTab="activity" />)
    expect(await screen.findByRole('tab', { name: /Drift/ })).toHaveTextContent(
      '2',
    )
  })
})
