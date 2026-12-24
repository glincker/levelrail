import { describe, expect, it } from 'vitest'
import { countCrossings, suggestThreshold } from './suggestThreshold'

const MiB = 1024 * 1024
const HOUR = 3_600_000
const flat = (value: number, n = 60) =>
  Array.from({ length: n }, () => ({ value }))

describe('suggestThreshold', () => {
  it.each([
    ['steady cpu', 'cpu_percent', flat(30), undefined, 36],
    [
      'one spike kept by max',
      'cpu_percent',
      [...flat(10), { value: 12, max: 80 }],
      undefined,
      96,
    ],
    ['memory in MiB', 'memory_usage_bytes', flat(410 * MiB), undefined, 500],
    [
      'memory held below its limit',
      'memory_usage_bytes',
      flat(410 * MiB),
      512 * MiB,
      486,
    ],
  ] as const)('%s', (_name, metric, points, memoryLimit, limit) => {
    expect(
      suggestThreshold({ metric, points, rangeMs: HOUR, memoryLimit }),
    ).toMatchObject({ reason: null, limit })
  })

  it.each([
    ['noData', [], HOUR],
    ['noData', [{ value: NaN }], HOUR],
    ['zero', flat(0), HOUR],
    ['fewPoints', flat(5, 3), HOUR],
    ['shortRange', flat(5), HOUR - 1],
  ] as const)('suggests nothing: %s', (reason, points, rangeMs) => {
    expect(
      suggestThreshold({ metric: 'cpu_percent', points, rangeMs }),
    ).toMatchObject({ reason })
  })

  it('counts separate crossings', () => {
    const points = [1, 9, 9, 1, 9, 1].map((value) => ({ value }))
    expect(countCrossings(points, 5)).toBe(2)
    expect(countCrossings(points, 9)).toBe(0)
  })
})
