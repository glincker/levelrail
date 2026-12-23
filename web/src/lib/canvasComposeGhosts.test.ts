import { describe, expect, it } from 'vitest'
import { withComposeGhosts } from './canvasComposeGhosts'
import type { ComposePreview } from '../types/compose'
import type { ProjectTopologyGraph } from '../types/projectTopology'

const empty: ProjectTopologyGraph = { nodes: [], edges: [] }

describe('withComposeGhosts', () => {
  it('adds one ghost per service with depends_on edges', () => {
    const preview = {
      valid: true,
      services: [{ key: 'web', depends_on: ['db'] }, { key: 'db' }],
    } as unknown as ComposePreview
    const g = withComposeGhosts(empty, preview)
    expect(g.nodes.filter((n) => n.ghost)).toHaveLength(2)
    expect(g.edges).toHaveLength(1)
    expect(g.edges[0]?.kind).toBe('depends_on')
  })

  it('returns the graph unchanged for no preview or no services', () => {
    expect(withComposeGhosts(empty, null)).toBe(empty)
    const none = { valid: false, services: [] } as unknown as ComposePreview
    expect(withComposeGhosts(empty, none)).toBe(empty)
  })
})
