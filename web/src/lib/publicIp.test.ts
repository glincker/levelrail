import { describe, expect, it } from 'vitest'
import { publicIpState } from './publicIp'

describe('publicIpState', () => {
  it('is loading while nothing has arrived', () => {
    expect(publicIpState(undefined, true)).toEqual({ status: 'loading' })
  })
  it('is unknown when the query settled without data', () => {
    expect(publicIpState(undefined, false)).toEqual({ status: 'unknown' })
  })
  it('prefers ipv4 and falls back to ipv6', () => {
    expect(
      publicIpState({ ipv4: '203.0.113.7', ipv6: '2001:db8::1' }, false),
    ).toEqual({ status: 'known', ip: '203.0.113.7' })
    expect(publicIpState({ ipv6: '2001:db8::1' }, false)).toEqual({
      status: 'known',
      ip: '2001:db8::1',
    })
  })
  it('is unknown when no address was detected', () => {
    expect(publicIpState({}, false)).toEqual({ status: 'unknown' })
  })
})
