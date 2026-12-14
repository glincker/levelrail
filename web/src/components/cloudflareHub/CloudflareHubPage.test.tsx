import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { createTokenUrl, expiryState } from '@/lib/cloudflareHub'
import { CloudflareHubPage } from './CloudflareHubPage'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => vi.unstubAllGlobals())

const body = {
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
      {
        feature: 'dns',
        enabled: true,
        evidence: 'granted',
        missing_scope: '',
        edit_url: '',
        edit_proven: false,
      },
      {
        feature: 'r2',
        enabled: false,
        evidence: 'probe_denied',
        missing_scope: 'Account: Workers R2 Storage: Edit',
        edit_url: 'https://dash.cloudflare.com/acc1/api-tokens',
        edit_proven: false,
      },
    ],
  },
  help: {
    token_url: 'https://dash.cloudflare.com/profile/api-tokens',
    recommended_permissions: [],
  },
}

describe('lib', () => {
  it('flags a token that expires soon and builds the prefilled url', () => {
    const now = Date.parse('2026-12-13T00:00:00Z')
    expect(expiryState('2026-12-20T00:00:00Z', now, 14).state).toBe('soon')
    expect(expiryState('2026-12-01T00:00:00Z', now, 14).state).toBe('expired')
    expect(expiryState(undefined, now).state).toBe('none')
    expect(createTokenUrl(undefined)).toContain('permissionGroupKeys=')
  })
})

describe('CloudflareHubPage', () => {
  it('shows the missing scope of a feature that is not ready', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        ),
      ),
    )
    renderWithQueryI18n(<CloudflareHubPage />)
    expect(
      await screen.findByText('Account: Workers R2 Storage: Edit'),
    ).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Recheck' })).toBeTruthy()
  })
})
