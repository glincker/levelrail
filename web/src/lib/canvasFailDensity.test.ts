import { describe, expect, it } from 'vitest'
import type { ProjectTopologyNode } from '../types/projectTopology'
import { failDense, failDenseNodes } from './canvasFailDensity'

describe('failDense', () => {
  it('is quiet below or at the ratio', () => {
    expect(failDense(1, 4, 0.5)).toBe(false)
    expect(failDense(2, 4, 0.5)).toBe(false)
  })
  it('turns on above the ratio', () => {
    expect(failDense(3, 4, 0.5)).toBe(true)
    expect(failDense(4, 4, 0.5)).toBe(true)
  })
  it('ignores an empty map', () => {
    expect(failDense(0, 0, 0.5)).toBe(false)
  })
})

describe('failDenseNodes', () => {
  const node = (id: string, failed: boolean | null) =>
    ({
      id,
      kind: 'app',
      label: id,
      status:
        failed === null
          ? undefined
          : {
              label: failed ? 'Failed' : 'Running',
              variant: failed ? 'destructive' : 'success',
            },
    }) as unknown as ProjectTopologyNode
  it('ignores nodes without a status', () => {
    const nodes = [
      node('a', true),
      node('b', false),
      node('h1', null),
      node('h2', null),
      node('h3', null),
      node('h4', null),
    ]
    expect(failDenseNodes(nodes, 0.4)).toBe(true)
    expect(failDenseNodes(nodes, 0.5)).toBe(false)
  })
  it('is on when every reporting node failed among hosts', () => {
    const nodes = [node('a', true), node('b', true), node('h', null)]
    expect(failDenseNodes(nodes, 0.5)).toBe(true)
  })
})
