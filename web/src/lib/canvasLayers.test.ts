import { describe, expect, it } from 'vitest'
import {
  defaultLayerState,
  filterByLayers,
  isEmptyNode,
  parseLayersParam,
  parseStoredLayers,
  revealAll,
  serializeLayers,
  showEmptyFor,
  stringifyLayers,
} from './canvasLayers'
import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../types/projectTopology'

const ok = { label: 'Running', variant: 'success' } as const
const bad = { label: 'Failed', variant: 'destructive' } as const

function node(
  id: string,
  kind: ProjectTopologyNode['kind'],
  extra: Partial<ProjectTopologyNode> = {},
): ProjectTopologyNode {
  return { id, kind, label: id, ...extra }
}

const edge = (
  from: string,
  to: string,
  kind: ProjectTopologyEdge['kind'],
): ProjectTopologyEdge => ({ from, to, kind })

describe('layer defaults and url', () => {
  it('starts with jobs, pipelines and hosts off', () => {
    const l = defaultLayerState().layers
    expect(l.data && l.domains && l.network).toBe(true)
    expect(l.jobs || l.pipelines || l.hosts).toBe(false)
  })

  it('parses an allowlist and drops unknown names', () => {
    const s = parseLayersParam('jobs, data,bogus,empty')
    expect(s?.layers).toMatchObject({ jobs: true, data: true, domains: false })
    expect(s?.showEmpty).toBe(true)
    expect(parseLayersParam('bogus')).toBeNull()
    expect(parseLayersParam(null)).toBeNull()
  })

  it('lists exactly the layers shown, so unlisted ones are off', () => {
    const s = parseLayersParam('data,empty,bogus')!
    expect(s.layers).toMatchObject({
      data: true,
      domains: false,
      network: false,
      jobs: false,
    })
    expect(s.showEmpty).toBe(true)
    expect(serializeLayers(s)).toBe('data,empty')
  })

  it('keeps services shown and counts every unlisted layer in the chip', () => {
    const g: ProjectTopologyGraph = {
      nodes: [
        node('a', 'app', { status: ok }),
        node('db', 'database'),
        node('d', 'domain'),
        node('i', 'ingress'),
      ],
      edges: [edge('d', 'a', 'routing'), edge('a', 'db', 'database_binding')],
    }
    const s = parseLayersParam('data')!
    const f = filterByLayers(g, s, true)
    expect(f.graph.nodes.map((n) => n.id)).toEqual(['a', 'db'])
    expect([...f.hiddenIds].sort()).toEqual(['d', 'i'])
  })

  it('round trips through the url and storage forms', () => {
    const s = parseLayersParam('data,domains,empty')!
    expect(parseLayersParam(serializeLayers(s))).toEqual(s)
    expect(parseStoredLayers(stringifyLayers(s))).toEqual(s)
    expect(parseStoredLayers('{"v":9}')).toBeNull()
    expect(parseStoredLayers('nope')).toBeNull()
  })

  it('shows empty by mode unless set', () => {
    const s = defaultLayerState()
    expect(showEmptyFor(s, true)).toBe(true)
    expect(showEmptyFor(s, false)).toBe(false)
    expect(showEmptyFor({ ...s, showEmpty: false }, true)).toBe(false)
  })
})

describe('isEmptyNode', () => {
  it('treats absent facts as not empty', () => {
    expect(isEmptyNode(node('a', 'app'), [])).toBe(false)
    expect(
      isEmptyNode(node('a', 'app', { facts: { deployed: true } }), []),
    ).toBe(false)
  })

  it('flags never deployed apps but never failing or draft ones', () => {
    const facts = { deployed: false }
    expect(isEmptyNode(node('a', 'app', { facts }), [])).toBe(true)
    expect(isEmptyNode(node('a', 'app', { facts, status: bad }), [])).toBe(
      false,
    )
    expect(isEmptyNode(node('a', 'app', { facts, draft: true }), [])).toBe(
      false,
    )
  })

  it('flags unrouted domains and unattached volumes', () => {
    expect(isEmptyNode(node('d', 'domain'), [])).toBe(true)
    expect(isEmptyNode(node('d', 'domain'), [edge('d', 'a', 'routing')])).toBe(
      false,
    )
    expect(isEmptyNode(node('v', 'volume'), [])).toBe(true)
  })
})

describe('filterByLayers', () => {
  const graph: ProjectTopologyGraph = {
    nodes: [
      node('app', 'app', { status: ok }),
      node('cron', 'cron', { status: bad }),
      node('pipe', 'pipeline'),
      node('db', 'database'),
      node('old', 'app', { facts: { deployed: false } }),
    ],
    edges: [
      edge('app', 'db', 'database_binding'),
      edge('cron', 'app', 'runs_for'),
    ],
  }

  it('drops off layers and their edges, counting hidden failures', () => {
    const r = filterByLayers(graph, defaultLayerState(), true)
    expect(r.graph.nodes.map((n) => n.id)).toEqual(['app', 'db', 'old'])
    expect(r.graph.edges).toHaveLength(1)
    expect(r.failingIds).toEqual(['cron'])
    expect(r.hiddenIds.sort()).toEqual(['cron', 'pipe'])
  })

  it('hides empty nodes when locked and reports them', () => {
    const r = filterByLayers(graph, defaultLayerState(), false)
    expect(r.hiddenIds).toContain('old')
  })

  it('reveals everything', () => {
    const r = filterByLayers(graph, revealAll(defaultLayerState()), false)
    expect(r.hiddenIds).toEqual([])
    expect(r.graph).toBe(graph)
  })
})
