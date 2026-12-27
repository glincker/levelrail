import { describe, expect, it } from 'vitest'
import { acmeFailureKey, acmeRetryAfter } from './acmeFailureKey'

describe('acmeFailureKey', () => {
  it.each([
    ['DNS problem: NXDOMAIN looking up A for x.example', 'dns'],
    ['no valid A records found for x.example', 'dns'],
    ['Timeout during connect (likely firewall problem)', 'no_response'],
    ['no_response', 'no_response'],
    [
      'too many certificates (5) already issued; retry after 2026-12-21',
      'rate_limit',
    ],
    ['urn:ietf:params:acme:error:rateLimited', 'rate_limit'],
    [
      'unauthorized: Invalid response from http://x/.well-known',
      'unauthorized',
    ],
    ['CAA record for x.example prevents issuance', 'caa'],
    [
      'dns-01: adding _acme-challenge TXT record: 403 Forbidden',
      'dns_permission',
    ],
    ['something odd', 'unknown'],
    ['', 'unknown'],
    [undefined, 'unknown'],
  ] as const)('%s -> %s', (raw, key) => {
    expect(acmeFailureKey(raw)).toBe(key)
  })

  it('reads the retry time when present', () => {
    expect(
      acmeRetryAfter(
        'too many certificates: retry after 2026-12-21 10:00:00 UTC: see docs',
      ),
    ).toBe('2026-12-21 10:00:00 UTC')
    expect(acmeRetryAfter('rate limited')).toBeUndefined()
  })
})
