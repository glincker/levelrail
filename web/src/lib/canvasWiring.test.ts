import { describe, expect, it } from 'vitest'
import {
  addServiceRef,
  draftFiles,
  effectiveGraph,
  hasPlanOps,
  resolveConnectionSteps,
  serviceRefUrl,
  draftPorts,
  type DraftOp,
} from './canvasDraft'
import { isOp } from './canvasDraftStorage'
import type { ProjectTopologyGraph } from '../types/projectTopology'

const live: ProjectTopologyGraph = {
  nodes: [{ id: 'app:web', kind: 'app', label: 'web' }],
  edges: [],
}

describe('template and service wiring ops', () => {
  const ops: DraftOp[] = [
    { id: '1', type: 'add-template', templateId: 'wikijs', name: 'wiki' },
    { id: '2', type: 'add-app', name: 'api', image: 'nginx:1', port: 8080 },
  ]

  it('draws a template as a draft app and a wire as an edge', () => {
    const wired = addServiceRef(ops, live, 'web', 'wiki', 'WIKI_URL', '3')
    const g = effectiveGraph(live, wired)
    expect(g.nodes.find((n) => n.id === 'app:wiki')?.draft).toBe(true)
    expect(g.edges).toContainEqual({
      from: 'app:web',
      to: 'app:wiki',
      kind: 'depends_on',
    })
  })

  it('refuses self wires, duplicates and unknown targets', () => {
    expect(addServiceRef(ops, live, 'web', 'web', 'X', '3')).toEqual(ops)
    expect(addServiceRef(ops, live, 'web', 'nope', 'X', '3')).toEqual(ops)
    const once = addServiceRef(ops, live, 'web', 'api', 'API_URL', '3')
    expect(addServiceRef(once, live, 'web', 'api', 'API_URL', '4')).toEqual(
      once,
    )
  })

  it('adds no IaC file, only apply steps with the target URL inputs', () => {
    const wired = addServiceRef(ops, live, 'web', 'api', 'API_URL', '3')
    expect(draftFiles(wired, 'p').map((f) => f.name)).toEqual([
      'canvas-app-api.yaml',
    ])
    expect(hasPlanOps([ops[0] as DraftOp])).toBe(false)
    const { steps } = resolveConnectionSteps(wired, {}, draftPorts(wired))
    expect(steps).toEqual([
      { kind: 'template', name: 'wiki', templateId: 'wikijs' },
      {
        kind: 'service-ref',
        app: 'web',
        target: 'api',
        envVar: 'API_URL',
        port: 8080,
      },
    ])
  })

  it('builds the internal URL from name and port only', () => {
    expect(serviceRefUrl('api', 8080)).toBe('http://api:8080')
    expect(serviceRefUrl('api', null)).toBe('http://api')
  })

  it('validates stored ops', () => {
    expect(isOp(ops[0])).toBe(true)
    expect(
      isOp({ id: '3', type: 'add-service-ref', app: 'a', target: 'b' }),
    ).toBe(false)
  })
})
