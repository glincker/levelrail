import { describe, expect, it } from 'vitest'
import type { DnsRecord } from '../../../queries/cloudflareDnsEditor'
import type { Tunnel } from '../../../queries/cloudflareTunnels'
import { mapState, zoneFor } from './domainMapModel'

const rec = (name: string, content: string, proxied = false): DnsRecord => ({
  id: name,
  type: content.includes('.') && !/^\d/.test(content) ? 'CNAME' : 'A',
  name,
  content,
  ttl: 1,
  proxied,
  managed_by: null,
  modified_at: '',
})
const tunnel = (hostname: string): Tunnel => ({
  id: 't1',
  name: 'edge',
  status: 'healthy',
  created_at: '',
  managed: true,
  connectors: [],
  hostnames: [{ hostname, service: 'http://app:80' }],
})

describe('mapState', () => {
  const host = 'app.example.com'
  it.each([
    ['unknown', undefined, []],
    ['missing', [], []],
    ['missing', [], [tunnel(host)]],
    ['dnsOnly', [rec(host, '203.0.113.7')], []],
    ['proxied', [rec(host, '203.0.113.7', true)], []],
    ['wildcard', [rec('*.example.com', '203.0.113.7')], []],
    ['tunnel', [rec(host, 'x.cfargotunnel.com', true)], [tunnel(host)]],
    ['conflict', [rec(host, '203.0.113.7')], [tunnel(host)]],
  ] as const)('%s', (state, records, tunnels) => {
    expect(mapState(host, records, tunnels).state).toBe(state)
  })

  it('picks the most specific zone', () => {
    const zones = [{ name: 'example.com' }, { name: 'dev.example.com' }]
    expect(zoneFor('a.dev.example.com', zones)?.name).toBe('dev.example.com')
    expect(zoneFor('badexample.com', zones)).toBeUndefined()
  })
})
