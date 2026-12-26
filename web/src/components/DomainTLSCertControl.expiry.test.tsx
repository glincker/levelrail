import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainTLSCertControl } from './DomainTLSCertControl'
import {
  jsonResponse,
  renderWithProviders,
  stubFetch,
} from '../test/proxyTestUtils'

describe('DomainTLSCertControl expiry', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('flags an uploaded certificate that has expired', async () => {
    stubFetch({
      'GET /api/v1/apps/web/domains/app.example.com/tls-cert': () =>
        jsonResponse({
          domain: 'app.example.com',
          enabled: true,
          applied: true,
          expires_at: '2020-01-01T00:00:00Z',
        }),
    })
    renderWithProviders(
      <DomainTLSCertControl appName="web" domain="app.example.com" />,
    )
    expect(await screen.findByText('Expired')).toBeInTheDocument()
  })
})
