import { describe, expect, it } from 'vitest'
import { topologyDependents } from './topologyDependents'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
  ProjectTopologyNodeKind,
} from '../types/projectTopology'

const node = (
  id: string,
  kind: ProjectTopologyNodeKind,
): [string, ProjectTopologyNode] => [id, { id, kind, label: id }]

const nodes = new Map([
  node('db', 'database'),
  node('api', 'app'),
  node('web', 'app'),
  node('shop.test', 'domain'),
  node('ingress', 'ingress'),
])

describe('topologyDependents', () => {
  it('walks backwards, direct first, and survives loops', () => {
    const edges: ProjectTopologyEdge[] = [
      { from: 'api', to: 'db', kind: 'database_binding' },
      { from: 'web', to: 'api', kind: 'depends_on' },
      { from: 'api', to: 'web', kind: 'depends_on' },
      { from: 'shop.test', to: 'web', kind: 'routing' },
      { from: 'ingress', to: 'shop.test', kind: 'routing' },
    ]
    expect(
      topologyDependents(nodes, edges, 'db').map((d) => [d.node.id, d.direct]),
    ).toEqual([
      ['api', true],
      ['shop.test', false],
      ['web', false],
    ])
  })

  it('ignores edges that are not a dependency', () => {
    expect(
      topologyDependents(
        nodes,
        [{ from: 'api', to: 'db', kind: 'egress_allow' }],
        'db',
      ),
    ).toEqual([])
  })
})
