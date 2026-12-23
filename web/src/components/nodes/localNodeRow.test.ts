import { describe, expect, it } from 'vitest'
import type { NodeResource } from '../../types/nodeDetail'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import { withLocalNodeRow } from './localNodeRow'

const usage = (over: Partial<NodeResourceUsage>): NodeResourceUsage => ({
  node_id: 'local',
  name: 'vps3',
  is_local: true,
  ...over,
})

describe('withLocalNodeRow', () => {
  it('adds the local host when the list is empty', () => {
    const rows = withLocalNodeRow([], [usage({})])
    expect(rows).toHaveLength(1)
    expect(rows[0]).toMatchObject({
      id: 'local',
      is_local: true,
      synthetic: true,
    })
  })

  it('keeps the list when a local node already exists or none is reported', () => {
    const real = { id: 'nd_1', is_local: true } as NodeResource
    expect(withLocalNodeRow([real], [usage({})])).toEqual([real])
    expect(withLocalNodeRow([], [usage({ is_local: false })])).toEqual([])
    expect(withLocalNodeRow([], [usage({ node_id: 'local_abc' })])).toEqual([])
  })
})

describe('withLocalNodeRow heartbeat', () => {
  it('stamps the local row as seen now', () => {
    const rows = withLocalNodeRow([], [usage({})])
    const seen = Date.parse(rows[0]?.last_seen_at ?? '')
    expect(Math.abs(Date.now() - seen)).toBeLessThan(5000)
  })
})
