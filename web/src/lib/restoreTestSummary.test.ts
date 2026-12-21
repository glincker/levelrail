import { describe, expect, it } from 'vitest'
import { restoreTestSummary } from './restoreTestSummary'

const now = Date.parse('2026-12-20T12:00:00Z')
const hoursAgo = (h: number) => new Date(now - h * 3_600_000).toISOString()

describe('restoreTestSummary', () => {
  it('ranks never over failed over stale over fresh', () => {
    const res = restoreTestSummary(
      [
        {
          name: 'fresh',
          backupCount: 1,
          lastDrillAt: hoursAgo(1),
          lastDrillStatus: 'passed',
        },
        {
          name: 'stale',
          backupCount: 1,
          lastDrillAt: hoursAgo(500),
          lastDrillStatus: 'passed',
        },
        {
          name: 'failed',
          backupCount: 1,
          lastDrillAt: hoursAgo(2),
          lastDrillStatus: 'failed',
        },
        { name: 'never', backupCount: 1 },
      ],
      now,
      168,
    )
    expect(res.worst?.app).toBe('never')
    expect(res.worst?.state).toBe('never')
    expect(res.worst?.ageHours).toBeNull()
    expect(res.counts).toEqual({ never: 1, failed: 1, stale: 1, fresh: 1 })
    const noNever = restoreTestSummary(
      [
        { name: 'stale', backupCount: 1, lastDrillAt: hoursAgo(500) },
        {
          name: 'failed',
          backupCount: 1,
          lastDrillAt: hoursAgo(2),
          lastDrillStatus: 'failed',
        },
      ],
      now,
      168,
    )
    expect(noNever.worst?.app).toBe('failed')
  })

  it('picks the oldest among equals and excludes apps without backups', () => {
    const res = restoreTestSummary(
      [
        { name: 'a', backupCount: 1, lastDrillAt: hoursAgo(200) },
        { name: 'b', backupCount: 1, lastDrillAt: hoursAgo(400) },
        { name: 'none', backupCount: 0 },
      ],
      now,
      168,
    )
    expect(res.worst?.app).toBe('b')
    expect(res.counts.never).toBe(0)
  })

  it('returns a null worst for an empty list and tolerates bad dates', () => {
    expect(restoreTestSummary([], now, 168).worst).toBeNull()
    const res = restoreTestSummary(
      [{ name: 'x', backupCount: 1, lastDrillAt: 'nonsense' }],
      now,
      168,
    )
    expect(res.worst?.state).toBe('never')
  })
})
