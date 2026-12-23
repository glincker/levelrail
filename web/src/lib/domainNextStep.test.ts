import { describe, expect, it } from 'vitest'
import { domainNextStep } from './domainNextStep'

describe('domainNextStep', () => {
  it('sends a domain whose DNS is wrong or unverified to diagnose', () => {
    expect(domainNextStep({ status: 'propagating' })).toBe('diagnose')
    expect(domainNextStep({ status: 'resolves_elsewhere' })).toBe('diagnose')
  })

  it('asks for a certificate when DNS is ok and none is active yet', () => {
    expect(domainNextStep({ status: 'connected' })).toBe('get_certificate')
    expect(
      domainNextStep({
        status: 'connected',
        proxy_certificate: { not_after: '2027-01-01', status: 'expired' },
      }),
    ).toBe('get_certificate')
  })

  it('opens the site when DNS is ok and the certificate is active', () => {
    expect(
      domainNextStep({
        status: 'connected',
        proxy_certificate: { not_after: '2027-06-01', status: 'healthy' },
      }),
    ).toBe('open_site')
  })

  it('returns none when the check fields are missing', () => {
    expect(domainNextStep(undefined)).toBe('none')
    expect(domainNextStep(null)).toBe('none')
    expect(domainNextStep({})).toBe('none')
  })
})
