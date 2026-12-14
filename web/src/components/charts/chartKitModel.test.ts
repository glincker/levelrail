import { describe, expect, it } from 'vitest'
import { allZero, integerTicks, xTicks, zeroFill } from './chartKitModel'

describe('chartKitModel', () => {
  it('zero fills every day of the range', () => {
    const rows = zeroFill(
      [{ t: '2026-12-07T00:00:00Z', requests: 3 }],
      ['requests'],
      { since: '2026-12-06T10:00:00Z', until: '2026-12-09T10:00:00Z' },
      'day',
    )
    expect(rows.map((r) => r.requests)).toEqual([0, 3, 0, 0])
  })

  it('keeps ticks within the cap and starting at the first bucket', () => {
    const rows = zeroFill(
      [],
      [],
      {
        since: '2026-11-14T00:00:00Z',
        until: '2026-12-14T00:00:00Z',
      },
      'day',
    )
    const ticks = xTicks(rows)
    expect(ticks.length).toBeLessThanOrEqual(8)
    expect(ticks[0]).toBe(rows[0]?.ts)
  })

  it('only yields integer y ticks', () => {
    expect(integerTicks(1.5)).toEqual([0, 1, 2])
    expect(integerTicks(0)).toEqual([0, 1])
    for (const v of [7, 23, 1234]) {
      expect(integerTicks(v).every(Number.isInteger)).toBe(true)
    }
  })

  it('detects all zero data', () => {
    expect(allZero([{ ts: 1, requests: 0 }], ['requests'])).toBe(true)
    expect(allZero([{ ts: 1, requests: 2 }], ['requests'])).toBe(false)
  })
})
