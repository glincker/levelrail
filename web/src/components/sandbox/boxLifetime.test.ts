import { describe, expect, it } from 'vitest'
import { snapshotDue } from './boxLifetime'

const life = (minutes: number) => ({ minutes, percent: 0 })

describe('snapshotDue', () => {
  it('is due only below the server threshold', () => {
    expect(snapshotDue(life(9), 600)).toBe(true)
    expect(snapshotDue(life(10), 600)).toBe(false)
    expect(snapshotDue(life(10), 1200)).toBe(true)
  })

  it('stays quiet without a threshold, an expiry or time left', () => {
    expect(snapshotDue(life(5), undefined)).toBe(false)
    expect(snapshotDue(null, 600)).toBe(false)
    expect(snapshotDue(life(0), 600)).toBe(false)
  })
})
