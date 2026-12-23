import { describe, expect, it } from 'vitest'
import { appUrlFrom, domainUrl } from './useAppUrl'

describe('appUrlFrom', () => {
  it('prefers the network fallback url over the dashboard host and port', () => {
    const url = appUrlFrom(
      { domains: [] },
      {
        running: true,
        host_port: 8080,
        fallback_url: 'http://1-2-3-4.sslip.io',
      },
      'dash.local',
    )
    expect(url).toBe('http://1-2-3-4.sslip.io')
  })
  it('uses the domain first', () => {
    expect(appUrlFrom({ domains: ['a.dev'] }, undefined, 'h')).toBe(
      'https://a.dev',
    )
  })
})

describe('domainUrl', () => {
  it('carries the public HTTPS port', () => {
    expect(domainUrl('a.dev', { public_https_port: 18443 })).toBe(
      'https://a.dev:18443',
    )
    expect(
      appUrlFrom({ domains: ['a.dev'] }, undefined, 'h', {
        public_https_port: 8443,
      }),
    ).toBe('https://a.dev:8443')
  })
  it('omits the default port and prefers 443 behind an upstream proxy', () => {
    expect(domainUrl('a.dev', { public_https_port: 443 })).toBe('https://a.dev')
    expect(
      domainUrl('a.dev', {
        tls_terminated_upstream: true,
        ingress_https_port: 8443,
      }),
    ).toBe('https://a.dev')
  })
})
