import { describe, expect, it } from 'vitest'
import { groupJumps } from './paletteProjects'

describe('groupJumps', () => {
  it('lists one entry per unique group name, sorted', () => {
    const jumps = groupJumps(
      {
        a: [
          { id: 'g1', name: 'Web', position: 0, members: [] },
          { id: 'g3', name: 'Data', position: 1, members: [] },
        ],
        b: [{ id: 'g2', name: 'Web', position: 0, members: [] }],
      },
      'Projects in group',
    )
    expect(jumps.map((j) => j.label)).toEqual([
      'Projects in group: Data',
      'Projects in group: Web',
    ])
    expect(jumps[1]?.group).toBe('Web')
  })

  it('has no entries when nothing is cached', () => {
    expect(groupJumps({}, 'Projects in group')).toEqual([])
  })
})
