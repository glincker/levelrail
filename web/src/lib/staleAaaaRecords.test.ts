import { describe, expect, it } from 'vitest'
import { staleAaaaRecords } from './staleAaaaRecords'

const record = (name: string, type: string, value: string) => ({
  name,
  type,
  value,
  ttl_seconds: 300,
})

describe('staleAaaaRecords', () => {
  it('picks only the AAAA records of this domain with a stale address', () => {
    const res = {
      domain: 'shop.example.com',
      provider: 'cloudflare',
      zone: 'example.com.',
      records: [
        record('shop', 'AAAA', '2001:db8:9:0::1'),
        record('shop', 'AAAA', '2001:db8:1::1'),
        record('other', 'AAAA', '2001:db8:9::1'),
        record('shop', 'A', '192.0.2.1'),
      ],
    }
    expect(
      staleAaaaRecords(res, 'shop.example.com', ['2001:db8:9::1']),
    ).toEqual([res.records[0]])
  })
})
