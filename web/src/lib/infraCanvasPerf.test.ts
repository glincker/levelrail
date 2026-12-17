import { describe, expect, it } from 'vitest'
import { fitViewport, mergePositions } from './infraCanvasLayout'
import { makeTopology } from './__fixtures__/topologyFixture'

// Budgets from the canvas perf plan: layout plus first fit per node count.
const BUDGET_MS = new Map([
  [50, 4],
  [300, 12],
])
const RUNS = 15

function median(xs: number[]): number {
  return [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)] ?? 0
}

describe('canvas layout budget', () => {
  it.each([50, 300])('lays out and fits %i nodes in budget', (n) => {
    const g = makeTopology(n)
    const size = { width: 1440, height: 900 }
    expect(g.nodes).toHaveLength(n)
    const run = () => {
      const t = performance.now()
      fitViewport(mergePositions(g, {}), size)
      return performance.now() - t
    }
    for (let i = 0; i < 5; i++) run()
    const ms = median(Array.from({ length: RUNS }, run))
    expect(ms).toBeLessThan(BUDGET_MS.get(n) ?? 0)
  })

  it('is deterministic for one seed', () => {
    expect(makeTopology(50)).toEqual(makeTopology(50))
  })
})
