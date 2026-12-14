import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import TokenTab from './TokenTab'

const hub: CloudflareHub = {
  connected: true,
  check: {
    status: 'active',
    valid: true,
    token_type: 'user',
    account_id: '',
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
        feature: 'token_roll',
        enabled: false,
        evidence: 'unknown',
        missing_scope: 'User: API Tokens: Edit',
        edit_url: '',
        edit_proven: false,
      },
    ],
  },
  help: {
    token_url: '',
    recommended_permissions: [
      { name: 'Zone: DNS: Edit', optional: false, features: ['dns'] },
    ],
  },
}

describe('TokenTab', () => {
  it('lists permissions and disables rotate without the roll scope', () => {
    vi.stubGlobal('fetch', vi.fn())
    renderWithQueryI18n(<TokenTab hub={hub} canWrite />)
    expect(screen.getByText('Granted')).toBeTruthy()
    expect(
      screen
        .getByRole('button', { name: 'Rotate token' })
        .hasAttribute('disabled'),
    ).toBe(true)
  })
})
