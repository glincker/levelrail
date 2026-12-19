import { describe, expect, it } from 'vitest'
import {
  buildBuckets,
  HEALTH_STATE_CLASS,
  mergeBuckets,
  summarize,
} from './healthBuckets'
import type { ProbeSample } from '../queries/selfHeal'

const now = Date.parse('2026-12-18T12:00:00Z')
const probe = (
  minsAgo: number,
  outcome: ProbeSample['outcome'],
): ProbeSample => ({
  at: new Date(now - minsAgo * 60_000).toISOString(),
  kind: 'liveness',
  target: '/healthz',
  outcome,
  latency_ms: 5,
})

describe('buildBuckets', () => {
  it('marks failing buckets down, mixed degraded and empty unknown', () => {
    const buckets = buildBuckets(
      [
        probe(10, 'pass'),
        probe(70, 'fail'),
        probe(130, 'pass'),
        probe(131, 'fail'),
      ],
      [],
      now,
    )
    expect(buckets).toHaveLength(48)
    const s = summarize(buckets)
    expect(s.counts.up).toBe(1)
    expect(s.counts.down).toBe(1)
    expect(s.counts.degraded).toBe(1)
    expect(s.incidents).toBe(2)
    expect(s.counts.unknown).toBe(45)
  })
  it('ignores probes older than 24 hours', () => {
    const s = summarize(buildBuckets([probe(60 * 25, 'fail')], [], now))
    expect(s.uptime).toBeNull()
  })
})

describe('uptime and merge', () => {
  it('excludes unknown from the denominator and counts down minutes', () => {
    const buckets = buildBuckets(
      [probe(10, 'pass'), probe(40, 'pass'), probe(100, 'fail')],
      [],
      now,
    )
    const s = summarize(buckets)
    expect(s.uptime).toBe(66)
    expect(s.incidents).toBe(1)
    expect(s.downMinutes).toBe(30)
  })
  it('merges adjacent equal buckets and keeps the total span', () => {
    const runs = mergeBuckets(buildBuckets([probe(10, 'pass')], [], now))
    expect(runs.map((r) => r.state)).toEqual(['unknown', 'up'])
    expect(runs.reduce((n, r) => n + r.span, 0)).toBe(48)
  })
})

describe('HEALTH_STATE_CLASS', () => {
  it('uses theme tone tokens so the bars are never transparent', () => {
    expect(HEALTH_STATE_CLASS.up).toBe('bg-tone-success-solid')
    expect(HEALTH_STATE_CLASS.degraded).toBe('bg-tone-warning-solid')
    expect(HEALTH_STATE_CLASS.down).toBe('bg-tone-danger-solid')
  })
})
