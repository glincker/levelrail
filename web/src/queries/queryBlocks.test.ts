import { describe, expect, it } from 'vitest'
import {
  addBlock,
  changesBlock,
  mergeBlocks,
  metricBlock,
  moveBlock,
} from './queryBlocks'

describe('query blocks', () => {
  it('adds once, moves and merges with fresh ids', () => {
    const m = metricBlock('web', 'cpu_percent')
    const c = changesBlock('web')
    let blocks = addBlock(addBlock(addBlock([], m), c), m)
    expect(blocks.map((b) => b.key)).toEqual([m.key, c.key])
    blocks = moveBlock(blocks, c.key, -1)
    expect(blocks[0]?.key).toBe(c.key)
    const out = mergeBlocks(
      [{ id: 'metric-chart-1', type: 'metric_chart', size: 'M' }],
      blocks,
    )
    expect(out.map((w) => w.id)).toEqual([
      'metric-chart-1',
      'deploy-timeline-1',
      'metric-chart-2',
    ])
  })
})
