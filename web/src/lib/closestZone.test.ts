import { describe, expect, it } from 'vitest'
import { suggestInZone } from './closestZone'

describe('suggestInZone', () => {
  const zones = ['example.org', 'lrail.io']

  it('moves a mistyped host to the closest zone', () => {
    expect(suggestInZone('app.lrail.com', zones)?.domain).toBe('app.lrail.io')
  })

  it('says nothing for a host already in a zone, or without zones', () => {
    expect(suggestInZone('app.lrail.io', zones)).toBeNull()
    expect(suggestInZone('app.lrail.com', [])).toBeNull()
  })
})
