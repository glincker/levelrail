import { describe, expect, it } from 'vitest'
import {
  restartsPerBucket,
  restartTimestamps,
  restartTotal,
} from './restartSamples'

const points = [
  { timestamp: '2026-01-01T10:05:00Z', value: 1, count: 3 },
  { timestamp: '2026-01-01T10:50:00Z', value: 1, count: 1 },
]

describe('restart samples', () => {
  it('sums the events each point stands for', () => {
    expect(restartTotal(points)).toBe(4)
    expect(restartTimestamps(points)).toHaveLength(4)
    expect(restartsPerBucket(points, 3_600_000).map((b) => b.v)).toEqual([4])
  })
})
