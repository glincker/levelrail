import { describe, expect, it } from 'vitest'
import type { CertificateStatus } from '../../queries/certificates'
import type { Domain } from '../../queries/domains'
import { isExpiring, needsAttention } from './domainStats'

const domain = (over: Partial<Domain> = {}): Domain => ({
  domain: 'app.example.com',
  service_name: 'web',
  waf_enabled: false,
  has_redirect: false,
  maintenance_enabled: false,
  has_basic_auth: false,
  ...over,
})

const healthy: CertificateStatus = {
  domain: 'app.example.com',
  not_before: '',
  not_after: '2027-12-01T00:00:00Z',
  status: 'healthy',
  source: 'acme',
}

describe('domain stats', () => {
  it('leaves a healthy domain out of needs attention', () => {
    expect(needsAttention(domain({ tls_days_left: 60 }), healthy)).toBe(false)
    expect(needsAttention(domain())).toBe(false)
  })

  it('counts near expiry, expired and fallback domains', () => {
    expect(isExpiring(domain({ tls_days_left: 2 }))).toBe(true)
    expect(needsAttention(domain({ tls_days_left: -3 }))).toBe(true)
    expect(needsAttention(domain({ fallback: true }))).toBe(true)
  })

  it('ignores the short life of an internal certificate', () => {
    const internal = { ...healthy, issuer: 'Caddy Local Authority' }
    expect(isExpiring(domain({ tls_days_left: 0 }), internal)).toBe(false)
  })
})
