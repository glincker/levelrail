import { describe, expect, it } from 'vitest'
import {
  LATENCY_CRITICAL_MS,
  LATENCY_WARN_MS,
  edgeLatencyMap,
} from './edgeLatency'
import type { ServiceMapEdge } from '../types/serviceMap'

function edge(over: Partial<ServiceMapEdge>): ServiceMapEdge {
  return {
    from: 'web',
    to: 'api',
    calls: 10,
    errors: 0,
    error_share: 0,
    p95_ms: 80,
    state: 'ok',
    ...over,
  }
}

describe('edgeLatencyMap', () => {
  it('keys edges by canvas node ids and rounds values', () => {
    const m = edgeLatencyMap([edge({ p95_ms: 80.4, error_share: 0.024 })])
    expect(m.get('app:web>app:api')).toEqual({
      p95Ms: 80,
      errorPercent: 2,
      level: 'ok',
    })
  })

  it('grades slow edges by the thresholds', () => {
    const m = edgeLatencyMap([
      edge({ p95_ms: LATENCY_WARN_MS }),
      edge({ from: 'a', p95_ms: LATENCY_CRITICAL_MS }),
    ])
    expect(m.get('app:web>app:api')?.level).toBe('warn')
    expect(m.get('app:a>app:api')?.level).toBe('critical')
  })

  it('is empty without data', () => {
    expect(edgeLatencyMap([]).size).toBe(0)
    expect(edgeLatencyMap([edge({ calls: 0 }), edge({ p95_ms: 0 })]).size).toBe(
      0,
    )
  })
})
