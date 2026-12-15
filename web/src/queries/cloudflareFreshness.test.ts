import { describe, expect, it } from 'vitest'
import { pickUpdatedAt, readFreshness } from './cloudflareFreshness'

const NOW = Date.parse('2026-12-14T12:00:00Z')
const hdr = (age?: string) =>
  new Headers(age === undefined ? {} : { 'X-Levelrail-Age': age })

describe('freshness source', () => {
  it('prefers meta.checked_at over the age header and the query time', () => {
    const f = readFreshness(
      { meta: { checked_at: '2026-12-14T11:58:00Z' } },
      hdr('30'),
      NOW,
    )
    expect(pickUpdatedAt(f, 1)).toBe(Date.parse('2026-12-14T11:58:00Z'))
  })

  it('uses the age header when meta is absent', () => {
    const f = readFreshness([], hdr('120'), NOW)
    expect(pickUpdatedAt(f, 1)).toBe(NOW - 120_000)
  })

  it('falls back to dataUpdatedAt, and flags a degraded answer', () => {
    const f = readFreshness(
      { sources: { cloudflare: 'unavailable' } },
      new Headers({ 'Retry-After': '20' }),
      NOW,
    )
    expect(pickUpdatedAt(f, 777)).toBe(777)
    expect(f.degraded).toBe(true)
    expect(f.retryAfterSec).toBe(20)
  })
})
