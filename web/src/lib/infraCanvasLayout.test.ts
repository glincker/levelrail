import { describe, expect, it } from 'vitest'
import {
  BADGE_RISE,
  GROUP_FOOT,
  GROUP_FOOT_PLAIN,
  countOffscreen,
  GROUP_HEADER,
  NODE_HEIGHT,
  GROUP_PAD,
  NODE_WIDTH,
  brandOfNode,
  canvasPhoneHeightClass,
  buildCanvasView,
  collapseEdges,
  defaultPositions,
  fitViewport,
  groupDefs,
  groupFrames,
  healthOf,
  mergePositions,
  nodeIntersects,
  orderForGroups,
  parseCollapsedGroups,
  parseSavedPositions,
  phoneNodesPerRow,
  visibleWorldRect,
  zoomAt,
} from './infraCanvasLayout'
import type {
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../types/projectTopology'

const graph: ProjectTopologyGraph = {
  nodes: [
    { id: 'app:web', kind: 'app', label: 'web' },
    { id: 'database:main', kind: 'database', label: 'main' },
    { id: 'domain:a.example.com', kind: 'domain', label: 'a.example.com' },
  ],
  edges: [],
}

describe('infra canvas layout', () => {
  it('places each kind in its own column, domains left of apps', () => {
    const p = defaultPositions(graph)
    expect(p['domain:a.example.com']!.y).toBeLessThan(p['app:web']!.y)
    expect(p['app:web']!.y).toBeLessThan(p['database:main']!.y)
  })

  it('keeps saved positions and defaults the rest', () => {
    const merged = mergePositions(graph, { 'app:web': { x: 5, y: 6 } })
    expect(merged['app:web']).toEqual({ x: 5, y: 6 })
    expect(merged['database:main']).toBeDefined()
  })

  it('ignores corrupt saved JSON', () => {
    expect(parseSavedPositions('{nope')).toEqual({})
    expect(parseSavedPositions('{"a":{"x":1,"y":2},"b":"x"}')).toEqual({
      a: { x: 1, y: 2 },
    })
  })

  it('culls nodes outside the viewport', () => {
    const rect = visibleWorldRect(
      { x: 0, y: 0, scale: 1 },
      { width: 400, height: 300 },
      0,
    )
    expect(nodeIntersects({ x: 10, y: 10 }, rect)).toBe(true)
    expect(nodeIntersects({ x: 5000, y: 10 }, rect)).toBe(false)
  })

  it('clamps zoom to the maximum scale', () => {
    const z = zoomAt({ x: 0, y: 0, scale: 1 }, 100, { x: 50, y: 50 })
    expect(z.scale).toBe(2.5)
  })

  it('fits positions inside the container', () => {
    const v = fitViewport(defaultPositions(graph), { width: 800, height: 600 })
    expect(v.scale).toBeLessThanOrEqual(1)
  })

  it('maps status to health', () => {
    const base = { id: 'x', kind: 'app' as const, label: 'x' }
    expect(
      healthOf({ ...base, status: { label: 'Healthy', variant: 'success' } }),
    ).toBe('healthy')
    expect(
      healthOf({ ...base, status: { label: 'Reconciling', variant: 'muted' } }),
    ).toBe('deploying')
    expect(
      healthOf({
        ...base,
        status: { label: 'Attention needed', variant: 'destructive' },
      }),
    ).toBe('failed')
    expect(healthOf(base)).toBe('idle')
  })
})

describe('healthOf asleep', () => {
  it('does not report a sleeping app as idle or failed', () => {
    expect(
      healthOf({
        id: 'app:a',
        kind: 'app',
        label: 'a',
        status: { label: 'Asleep', variant: 'muted' },
      }),
    ).toBe('asleep')
  })
})

describe('brandOfNode', () => {
  const engines = new Map([['main', 'postgresql']])
  it('maps a database to its engine brand', () => {
    expect(
      brandOfNode(
        { id: 'database:main', kind: 'database', label: 'main' },
        engines,
      ),
    ).toBe('postgres')
  })
  it('returns null for unknown databases and other kinds', () => {
    expect(
      brandOfNode({ id: 'database:x', kind: 'database', label: 'x' }, engines),
    ).toBeNull()
    expect(
      brandOfNode({ id: 'app:main', kind: 'app', label: 'main' }, engines),
    ).toBeNull()
  })
})

describe('brandOfNode for apps', () => {
  it('maps the image name and ignores unknown images', () => {
    const app = (image: string) => ({
      id: 'app:a',
      kind: 'app' as const,
      label: 'a',
      facts: { image },
    })
    expect(brandOfNode(app('redis'), new Map())).toBe('redis')
    expect(brandOfNode(app('my-private-svc'), new Map())).toBeNull()
  })
})

describe('buildCanvasView', () => {
  const g: ProjectTopologyGraph = {
    nodes: [
      { id: 'app:web', kind: 'app', label: 'web' },
      { id: 'volume:data', kind: 'volume', label: 'data' },
      { id: 'volume:spare', kind: 'volume', label: 'spare' },
      { id: 'load_balancer:lb', kind: 'load_balancer', label: 'lb' },
    ],
    edges: [
      { from: 'app:web', to: 'volume:data', kind: 'volume_attachment' },
      { from: 'load_balancer:lb', to: 'app:web', kind: 'load_balances' },
    ],
  }

  it('folds mounted volumes into trays and hides infra by default', () => {
    const v = buildCanvasView(g, false)
    expect(v.graph.nodes.map((n) => n.id)).toEqual(['app:web', 'volume:spare'])
    expect(v.graph.edges).toEqual([])
    expect(v.trays.get('app:web')?.map((n) => n.label)).toEqual(['data'])
    expect(v.infraHidden).toBe(1)
  })
  it('keeps load balancers when infra is shown', () => {
    const v = buildCanvasView(g, true)
    expect(v.graph.nodes).toHaveLength(3)
    expect(v.graph.edges).toHaveLength(1)
    expect(v.infraHidden).toBe(0)
  })
})

describe('mergePositions with hand placed nodes', () => {
  it('moves a new node off a saved one', () => {
    const graph: Parameters<typeof mergePositions>[0] = {
      nodes: [
        { id: 'app:web', kind: 'app', label: 'web' },
        { id: 'database:db', kind: 'database', label: 'db' },
      ],
      edges: [],
    }
    const slot = defaultPositions(graph)['database:db']!
    const merged = mergePositions(graph, { 'app:web': { ...slot } })
    expect(merged['database:db']!.y).toBe(slot.y)
    expect(merged['database:db']!.x).toBeGreaterThanOrEqual(slot.x + NODE_WIDTH)
  })
})

describe('project groups on the map', () => {
  const node = (
    id: string,
    kind: 'app' | 'database',
    variant?: 'success' | 'destructive',
  ) =>
    ({
      id,
      kind,
      label: id,
      status: variant ? { label: 'x', variant } : undefined,
    }) as ProjectTopologyNode
  const graph: ProjectTopologyGraph = {
    nodes: [
      node('app:a', 'app', 'success'),
      node('app:b', 'app', 'success'),
      node('app:c', 'app', 'destructive'),
      node('database:d', 'database', 'success'),
    ],
    edges: [
      { from: 'app:a', to: 'database:d', kind: 'database_binding' },
      { from: 'app:c', to: 'database:d', kind: 'database_binding' },
      { from: 'app:a', to: 'app:c', kind: 'depends_on' },
    ],
  }
  const defs = groupDefs(
    [
      {
        id: 'g1',
        name: 'Web',
        members: [
          { kind: 'app', name: 'c' },
          { kind: 'app', name: 'a' },
          { kind: 'app', name: 'gone' },
        ],
      },
      { id: 'g2', name: 'Empty', members: [{ kind: 'app', name: 'zzz' }] },
    ],
    graph,
  )

  it('drops stale members and empty groups', () => {
    expect(defs).toEqual([
      { id: 'g1', name: 'Web', memberIds: ['app:c', 'app:a'] },
    ])
  })

  it('keeps members contiguous in the service band', () => {
    const ordered = orderForGroups(graph, defs)
    expect(ordered.nodes.map((n) => n.id)).toEqual([
      'app:c',
      'app:a',
      'app:b',
      'database:d',
    ])
  })

  it('frames the member box open and a node card collapsed', () => {
    const positions = { 'app:c': { x: 0, y: 0 }, 'app:a': { x: 260, y: 0 } }
    const nodes = new Map(graph.nodes.map((n) => [n.id, n]))
    const [open] = groupFrames(defs, positions, nodes, new Set())
    expect(open?.rect.width).toBe(480 + GROUP_PAD * 2)
    expect(open?.rect.y).toBe(-GROUP_PAD - GROUP_HEADER)
    const [shut] = groupFrames(defs, positions, nodes, new Set(['g1']))
    expect(shut?.rect).toEqual({ x: 0, y: 0, width: 220, height: 72 })
    expect(shut?.health).toBe('failed')
    expect(shut?.count).toBe(2)
  })

  it('rolls edges up to the group card without duplicates', () => {
    const edges = collapseEdges(graph.edges, defs, new Set(['g1']))
    expect(edges).toEqual([
      { from: 'group:g1', to: 'database:d', kind: 'database_binding' },
    ])
  })

  it('reads collapsed ids per project and ignores bad data', () => {
    const raw = JSON.stringify({ p1: ['g1', 4], p2: ['g9'] })
    expect([...parseCollapsedGroups(raw, 'p1')]).toEqual(['g1'])
    expect(parseCollapsedGroups('nope', 'p1').size).toBe(0)
  })
})

describe('canvasPhoneHeightClass', () => {
  it('shrinks the frame to short content and leaves big maps alone', () => {
    expect(canvasPhoneHeightClass({ a: { x: 0, y: 0 } }, false)).toBe(
      'max-sm:h-[16rem]',
    )
    expect(
      canvasPhoneHeightClass({ a: { x: 0, y: 0 }, b: { x: 0, y: 400 } }, false),
    ).toBe('max-sm:h-[26rem]')
    expect(canvasPhoneHeightClass({ a: { x: 0, y: 0 } }, true)).toBe('')
  })
})

describe('phone lane rows', () => {
  const apps: ProjectTopologyGraph = {
    nodes: Array.from({ length: 7 }, (_, i) => ({
      id: `app:${i}`,
      kind: 'app' as const,
      label: `a${i}`,
    })),
    edges: [],
  }
  it('wraps a wide lane to the phone width and keeps desktop as is', () => {
    expect(phoneNodesPerRow(390)).toBe(2)
    const rows = new Set(
      Object.values(defaultPositions(apps, phoneNodesPerRow(390))).map(
        (p) => p.y,
      ),
    )
    expect(rows.size).toBe(4)
    expect(
      new Set(Object.values(defaultPositions(apps)).map((p) => p.y)).size,
    ).toBe(1)
  })

  it('phone rows leave badge room and clear a group frame foot', () => {
    const four: ProjectTopologyGraph = {
      edges: [],
      nodes: ['a', 'b', 'c', 'd'].map((n) => ({
        id: `app:${n}`,
        kind: 'app' as const,
        label: n,
      })),
    }
    const plain = defaultPositions(four, 1, { groups: [] })
    expect(plain['app:b']!.y - plain['app:a']!.y).toBe(
      NODE_HEIGHT + 32 + BADGE_RISE,
    )
    const grouped = defaultPositions(four, 1, { groups: [['app:a', 'app:b']] })
    expect(grouped['app:c']!.y - grouped['app:b']!.y).toBeGreaterThanOrEqual(
      NODE_HEIGHT + GROUP_FOOT + GROUP_PAD,
    )
    expect(defaultPositions(four, 1)['app:b']!.y).toBe(NODE_HEIGHT + 32)
  })
})

describe('group foot and offscreen count', () => {
  const nodes = ['a', 'b'].map((n) => ({
    id: `app:${n}`,
    kind: 'app' as const,
    label: n,
  }))
  const positions = { 'app:a': { x: 0, y: 0 }, 'app:b': { x: 260, y: 0 } }
  const defs = [{ id: 'g', name: 'g', memberIds: ['app:a', 'app:b'] }]
  const map = new Map(nodes.map((n) => [n.id, n]))

  it('uses the small foot unless a member has a strip', () => {
    const [plain] = groupFrames(defs, positions, map, new Set())
    const [strip] = groupFrames(
      defs,
      positions,
      map,
      new Set(),
      new Set(['app:a']),
    )
    expect(strip!.rect.height - plain!.rect.height).toBe(
      GROUP_FOOT - GROUP_FOOT_PLAIN,
    )
    expect(plain!.rect.height).toBe(
      NODE_HEIGHT + GROUP_PAD * 2 + GROUP_HEADER + GROUP_FOOT_PLAIN,
    )
  })

  it('counts nothing at fit, then only what leaves the view', () => {
    const size = { width: 800, height: 600 }
    const fit = fitViewport(positions, size)
    const none = new Set<string>()
    expect(
      countOffscreen(
        nodes,
        positions,
        visibleWorldRect(fit, size, 120),
        size,
        none,
      ),
    ).toBe(0)
    const zoomed = { x: 0, y: 0, scale: 8 }
    expect(
      countOffscreen(
        nodes,
        positions,
        visibleWorldRect(zoomed, size, 120),
        size,
        none,
      ),
    ).toBe(1)
    expect(
      countOffscreen(
        nodes,
        positions,
        visibleWorldRect(zoomed, { width: 0, height: 0 }),
        { width: 0, height: 0 },
        none,
      ),
    ).toBe(0)
  })

  it('counts against the margin free rect so a card just past the edge shows', () => {
    const size = { width: 800, height: 600 }
    const none = new Set<string>()
    const zoomed = { x: 0, y: 0, scale: 8 }
    const tight = countOffscreen(
      nodes,
      positions,
      visibleWorldRect(zoomed, size, 0),
      size,
      none,
    )
    const padded = countOffscreen(
      nodes,
      positions,
      visibleWorldRect(zoomed, size, 120),
      size,
      none,
    )
    expect(tight).toBeGreaterThanOrEqual(padded)
  })
})
