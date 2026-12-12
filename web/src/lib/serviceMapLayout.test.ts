import { describe, expect, it } from 'vitest'
import { layoutServiceMap } from './serviceMapLayout'
import type { ServiceMapEdge } from '../types/serviceMap'

const edge = (from: string, to: string) => ({ from, to }) as ServiceMapEdge

describe('layoutServiceMap', () => {
  it('places callees to the right of callers', () => {
    const { nodes, columns } = layoutServiceMap([
      edge('web', 'api'),
      edge('api', 'db'),
    ])
    expect(columns).toBe(3)
    expect(Object.fromEntries(nodes.map((n) => [n.name, n.column]))).toEqual({
      web: 0,
      api: 1,
      db: 2,
    })
  })

  it('terminates on a cycle', () => {
    const { nodes, columns } = layoutServiceMap([
      edge('a', 'b'),
      edge('b', 'a'),
    ])
    expect(nodes).toHaveLength(2)
    expect(columns).toBeLessThanOrEqual(2)
  })
})
