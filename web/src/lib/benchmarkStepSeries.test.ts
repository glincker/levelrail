import { describe, expect, it } from 'vitest'
import type { BenchmarkResult } from '../queries/benchmarks'
import { stepSeries } from './benchmarkFormat'

const result = (scenario: string, metrics: Record<string, number>) =>
  ({ scenario, metrics }) as unknown as BenchmarkResult

describe('stepSeries', () => {
  it('collects throughput and latency per concurrency in numeric order', () => {
    const series = stepSeries(
      result('ingress-concurrency', {
        c10_rps: 900,
        c2_rps: 300,
        c2_p95_ms: 4,
        c2_errors: 0,
      }),
    )
    expect(series?.kind).toBe('concurrency')
    expect(series?.points.map((p) => p.step)).toEqual([2, 10])
    expect(series?.points[0]).toMatchObject({ rps: 300, p95: 4 })
  })

  it('reads steady rate steps and ignores other scenarios', () => {
    expect(
      stepSeries(result('ingress-steady', { step100_rps: 99 }))?.kind,
    ).toBe('rate')
    expect(
      stepSeries(result('deploy-latency', { deploy_cold_ms: 1 })),
    ).toBeNull()
  })
})
