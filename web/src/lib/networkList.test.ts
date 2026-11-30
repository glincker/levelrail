import { describe, expect, it } from 'vitest'
import {
  TOKEN_NETWORKS_MAX,
  isValidNetwork,
  parseNetworkInput,
} from './networkList'

describe('isValidNetwork', () => {
  it.each([
    '10.0.0.0/8',
    '203.0.113.7',
    '0.0.0.0/0',
    '2001:db8::/32',
    '::1',
    '::',
    'fe80::1',
    '2001:db8:0:0:0:0:0:1/128',
    '::ffff:10.0.0.1',
  ])('accepts %s', (v) => {
    expect(isValidNetwork(v)).toBe(true)
  })

  it.each([
    '',
    '10.0.0',
    '10.0.0.256',
    '10.0.0.1/33',
    '10.0.0.1/08',
    '10.0.0.1/',
    '10.0.0.1/8/8',
    '010.0.0.1',
    '2001:db8::/129',
    '1:2:3:4:5:6:7',
    '1::2::3',
    ':::',
    'fe80::1%eth0',
    'example.com',
  ])('rejects %s', (v) => {
    expect(isValidNetwork(v)).toBe(false)
  })
})

describe('parseNetworkInput', () => {
  it('splits on commas, spaces and new lines and drops duplicates', () => {
    const r = parseNetworkInput('10.0.0.0/8, 192.168.1.5\n10.0.0.0/8  ')
    expect(r.entries).toEqual(['10.0.0.0/8', '192.168.1.5'])
    expect(r.invalid).toEqual([])
    expect(r.tooMany).toBe(false)
  })

  it('lists every invalid entry', () => {
    expect(parseNetworkInput('10.0.0.1, nope, 1.2.3.4/99').invalid).toEqual([
      'nope',
      '1.2.3.4/99',
    ])
  })

  it('treats blank input as no limit', () => {
    expect(parseNetworkInput('  ').entries).toEqual([])
  })

  it('flags more entries than the server allows', () => {
    const many = Array.from(
      { length: TOKEN_NETWORKS_MAX + 1 },
      (_, i) => `10.0.${String(Math.floor(i / 250))}.${String(i % 250)}`,
    ).join(',')
    expect(parseNetworkInput(many).tooMany).toBe(true)
  })
})
