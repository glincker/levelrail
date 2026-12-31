import { describe, expect, it } from 'vitest'
import type { NodeResourceUsage } from '@/types/fleetResourceUsage'
import type { NodeResource } from '@/types/nodeDetail'
import { nextNodeSort, sortNodes } from './nodeListFilter'

const node = (id: string, lastSeen?: string) =>
  ({ id, name: id, last_seen_at: lastSeen }) as NodeResource
const nodes = [
  node('b'),
  node('c', '2026-12-02T00:00:00Z'),
  node('a', '2026-12-01T00:00:00Z'),
]
const usage = new Map<string, NodeResourceUsage>([
  ['a', { node_id: 'a', name: 'a', is_local: false, cpu_percent: 50 }],
  ['c', { node_id: 'c', name: 'c', is_local: false, cpu_percent: 10 }],
])
const ids = (list: readonly NodeResource[]) => list.map((n) => n.id).join('')

describe('sortNodes', () => {
  it.each([
    ['name', 'asc', 'abc'],
    ['usage', 'asc', 'cab'],
    ['usage', 'desc', 'acb'],
    ['lastSeen', 'asc', 'acb'],
    ['lastSeen', 'desc', 'cab'],
  ] as const)('%s %s keeps unknown values last', (key, dir, want) => {
    expect(ids(sortNodes(nodes, { key, dir }, usage))).toBe(want)
  })

  it('cycles back to the server order', () => {
    const asc = nextNodeSort(null, 'name')
    const desc = nextNodeSort(asc, 'name')
    expect(desc).toEqual({ key: 'name', dir: 'desc' })
    expect(nextNodeSort(desc, 'name')).toBeNull()
  })
})
