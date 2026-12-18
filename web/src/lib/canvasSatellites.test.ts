import { describe, expect, it } from 'vitest'
import {
  certState,
  classifySatellites,
  parsePopped,
  satelliteMode,
  stripSatellites,
  togglePopped,
} from './canvasSatellites'
import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
} from '../types/projectTopology'

const app = (n: string) => ({ id: `app:${n}`, kind: 'app' as const, label: n })
const dom = (n: string, shared?: number) => ({
  id: `domain:${n}`,
  kind: 'domain' as const,
  label: n,
  facts: shared ? { cert_shared_count: shared } : undefined,
})
const db = (n: string) => ({
  id: `database:${n}`,
  kind: 'database' as const,
  label: n,
})
const route = (d: string, a: string): ProjectTopologyEdge => ({
  from: `domain:${d}`,
  to: `app:${a}`,
  kind: 'routing',
})
const bind = (a: string, d: string): ProjectTopologyEdge => ({
  from: `app:${a}`,
  to: `database:${d}`,
  kind: 'database_binding',
})

function graph(
  nodes: ProjectTopologyGraph['nodes'],
  edges: ProjectTopologyEdge[],
) {
  return { nodes, edges }
}

describe('classifySatellites', () => {
  it('keeps a badge for hosts sharing one wildcard cert, ingress edge ignored', () => {
    const wild = (n: string) => ({
      ...dom(n),
      facts: { cert_shared_count: 4, cert_wildcard: true },
    })
    const ingress = {
      id: 'ingress',
      kind: 'ingress' as const,
      label: 'ingress',
    }
    const g = graph(
      [app('web'), wild('a.lab.test'), wild('b.lab.test'), ingress],
      [
        route('a.lab.test', 'web'),
        route('b.lab.test', 'web'),
        { from: 'ingress', to: 'domain:a.lab.test', kind: 'routing' },
        { from: 'ingress', to: 'domain:b.lab.test', kind: 'routing' },
      ],
    )
    const s = classifySatellites(g, g, new Set())
    expect(s.badges.get('app:web')).toHaveLength(2)
  })

  it('still cards a host on a non-wildcard multi-host cert', () => {
    const g = graph([app('web'), dom('a.test', 3)], [route('a.test', 'web')])
    expect(classifySatellites(g, g, new Set()).badgeOf.size).toBe(0)
  })

  it('makes a domain with one route to one app a badge', () => {
    const g = graph([app('web'), dom('a.test')], [route('a.test', 'web')])
    const s = classifySatellites(g, g, new Set())
    expect(s.badgeOf.get('domain:a.test')).toBe('app:web')
    expect(stripSatellites(g, s).edges).toHaveLength(0)
  })

  it('keeps shared, multi-routed, unrouted and popped domains as cards', () => {
    const g = graph(
      [
        app('web'),
        app('api'),
        dom('a.test', 2),
        dom('b.test'),
        dom('c.test'),
        dom('d.test'),
      ],
      [
        route('a.test', 'web'),
        route('b.test', 'web'),
        route('b.test', 'api'),
        route('d.test', 'api'),
      ],
    )
    const s = classifySatellites(g, g, new Set(['domain:d.test']))
    expect(s.badgeOf.size).toBe(0)
    expect(stripSatellites(g, s)).toBe(g)
  })

  it('ignores the ingress edge to a domain', () => {
    const ing = { id: 'ingress', kind: 'ingress' as const, label: 'ingress' }
    const g = graph(
      [app('web'), dom('a.test'), ing],
      [
        route('a.test', 'web'),
        { from: 'ingress', to: 'domain:a.test', kind: 'routing' },
      ],
    )
    expect(classifySatellites(g, g, new Set()).badgeOf.size).toBe(1)
  })

  it('docks a database bound to exactly one app only', () => {
    const g = graph(
      [app('web'), app('api'), db('solo'), db('shared')],
      [bind('web', 'solo'), bind('web', 'shared'), bind('api', 'shared')],
    )
    const s = classifySatellites(g, g, new Set())
    expect([...s.dockedOf.keys()]).toEqual(['database:solo'])
    const out = stripSatellites(g, s)
    expect(out.nodes.map((n) => n.id)).not.toContain('database:solo')
    expect(out.edges).toHaveLength(2)
  })

  it('counts apps hidden from the graph when deciding a database is shared', () => {
    const full = [bind('web', 'x'), bind('gone', 'x')]
    const g = graph([app('web'), db('x')], [bind('web', 'x')])
    expect(
      classifySatellites(g, { nodes: [], edges: full }, new Set()).dockedOf
        .size,
    ).toBe(0)
  })
})

describe('satellite helpers', () => {
  it('maps cert status to a state, missing is none', () => {
    expect(certState({ cert_status: 'healthy' })).toBe('valid')
    expect(certState({ cert_status: 'expiring_soon' })).toBe('expiring')
    expect(certState({ cert_status: 'expired' })).toBe('failed')
    expect(certState(undefined)).toBe('none')
  })

  it('maps lod to a badge mode', () => {
    expect(satelliteMode('full')).toBe('names')
    expect(satelliteMode('compact')).toBe('icons')
    expect(satelliteMode('dot')).toBe('hidden')
  })

  it('parses stored pop out state defensively and toggles', () => {
    expect(parsePopped('not json').size).toBe(0)
    expect(parsePopped('["a",3]')).toEqual(new Set(['a']))
    const on = togglePopped(new Set(), 'a')
    expect(on.has('a')).toBe(true)
    expect(togglePopped(on, 'a').has('a')).toBe(false)
  })
})
