import { describe, expect, it } from 'vitest'
import { filterRecords, groupByName } from './dnsGroups'
import type { DomainDnsRecord } from '../../types/domainDetail'

const rec = (id: string, type: string, name: string): DomainDnsRecord => ({
  id,
  type,
  name,
  content: `v-${id}`,
  source: 'cloudflare',
  managed_by: 'cloudflare',
  proxied: false,
  ttl: 1,
  drift: false,
})

describe('dnsGroups', () => {
  it('groups repeated names and keeps order', () => {
    const groups = groupByName([
      rec('1', 'A', 'cdn.x.com'),
      rec('2', 'TXT', 'x.com'),
      rec('3', 'A', 'cdn.x.com'),
    ])
    expect(groups.map((g) => [g.name, g.records.length])).toEqual([
      ['cdn.x.com', 2],
      ['x.com', 1],
    ])
  })

  it('filters by type chip and query', () => {
    const all = [rec('1', 'A', 'a.x.com'), rec('2', 'SRV', 'b.x.com')]
    expect(filterRecords(all, '', 'other')).toHaveLength(1)
    expect(filterRecords(all, 'b.x', 'all')[0]?.id).toBe('2')
  })
})
