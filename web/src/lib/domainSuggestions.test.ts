import { describe, expect, it } from 'vitest'
import {
  buildDomainSuggestions,
  matchDomainSuggestions,
  recordFor,
  resolveVerdict,
} from './domainSuggestions'

describe('domain suggestions', () => {
  const all = buildDomainSuggestions({
    current: 'old.example.com',
    visitingHost: 'panel.example.com',
    publicHost: '203.0.113.7',
    fallbackDomainsEnabled: true,
    zones: [{ name: 'example.com', provider: 'cloudflare' }],
    routedDomains: ['app.example.com', 'shop.other.org', 'localhost'],
  })

  it('offers only names the sources support, without duplicates', () => {
    expect(all.map((s) => s.value)).toEqual([
      'panel.example.com',
      '203-0-113-7.sslip.io',
      '.example.com',
      '.other.org',
    ])
  })

  it('completes a bare name against every suffix', () => {
    const got = matchDomainSuggestions(all, 'dash').map((s) => s.value)
    expect(got).toEqual(['dash.example.com', 'dash.other.org'])
  })

  it('judges resolution against this server and builds the record', () => {
    const answers = [
      {
        server: '1.1.1.1',
        source: 'resolver' as const,
        ttl: 60,
        values: ['198.51.100.1'],
      },
    ]
    expect(resolveVerdict(answers, ['203.0.113.7']).verdict).toBe('elsewhere')
    expect(resolveVerdict([], ['203.0.113.7']).verdict).toBe('missing')
    expect(recordFor('a.example.com', ['203.0.113.7'])).toEqual({
      type: 'A',
      name: 'a.example.com',
      value: '203.0.113.7',
    })
  })
})
