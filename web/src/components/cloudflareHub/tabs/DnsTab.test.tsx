import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import DnsTab from './DnsTab'

afterEach(() => vi.unstubAllGlobals())

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}

describe('DnsTab', () => {
  it('shows the empty state when no Cloudflare zone exists', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              provider: 'cloudflare',
              providers: [],
              capabilities: {},
              zones: [],
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        ),
      ),
    )
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    expect(await screen.findByText('No Cloudflare zones found')).toBeTruthy()
  })
})
