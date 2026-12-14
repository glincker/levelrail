import { describe, expect, it } from 'vitest'
import {
  deriveSource,
  hubDnsLink,
  isCloudflareRow,
  parseMetaHeader,
  sourceParam,
} from './cloudflareSource'

describe('cloudflareSource', () => {
  it('ignores the filter until a connection exists', () => {
    expect(deriveSource('cloudflare', 'levelrail', false)).toBe('all')
  })
  it('prefers the URL, then the remembered value', () => {
    expect(deriveSource('levelrail', 'cloudflare', true)).toBe('levelrail')
    expect(deriveSource('bogus', 'cloudflare', true)).toBe('cloudflare')
  })
  it('sends nothing for all', () => {
    expect(sourceParam('all')).toBe('')
    expect(sourceParam('cloudflare')).toBe('?source=cloudflare')
  })
  it('labels rows by source or managed_by only', () => {
    expect(isCloudflareRow({ source: 'cloudflare' })).toBe(true)
    expect(isCloudflareRow({ managed_by: 'cloudflare' })).toBe(true)
    expect(isCloudflareRow({ source: 'levelrail' })).toBe(false)
  })
  it('builds the hub link and parses the meta header', () => {
    expect(hubDnsLink('z1')).toBe('/hubs/cloudflare?tab=dns&zone=z1')
    expect(parseMetaHeader('{"cloudflare":{"pending":true}}')?.pending).toBe(
      true,
    )
    expect(parseMetaHeader('nope')).toBeUndefined()
  })
})
