import { describe, expect, it } from 'vitest'
import type { AdoptCandidate } from '../../queries/adoptDiscovery'
import { bringGroups, choiceFor } from './bringModel'

function candidate(over: Partial<AdoptCandidate>): AdoptCandidate {
  return {
    id: 'container:web',
    name: 'web',
    kind: 'app',
    containers: [],
    would_create: [],
    cannot_carry: [],
    risks: [],
    unknowns: [],
    ...over,
  }
}

describe('bringGroups', () => {
  it.each([
    ['suggested manage', { suggestion: 'manage' }, 'manage', 3],
    ['suggested ignore', { suggestion: 'ignore' }, 'ignore', 3],
    ['no suggestion', {}, 'watch', 3],
    ['unknown kind', { kind: 'unknown', suggestion: 'manage' }, 'watch', 2],
  ] as const)('%s', (_, over, want, choices) => {
    const [g] = bringGroups([candidate(over)])
    expect(g?.defaultChoice).toBe(want)
    expect(g?.choices).toHaveLength(choices)
  })

  it('orders stacks, then containers, then recorded ones', () => {
    const groups = bringGroups([
      candidate({ id: 'container:a', name: 'a', adopted: true }),
      candidate({ id: 'container:b', name: 'b' }),
      candidate({
        id: 'compose:shop',
        name: 'shop',
        kind: 'compose_project',
      }),
    ])
    expect(groups.map((g) => [g.id, g.project])).toEqual([
      ['compose:shop', 'shop'],
      ['container:b', null],
      ['container:a', null],
    ])
  })

  it('takes a pick only when the group allows it', () => {
    const [g] = bringGroups([candidate({ kind: 'unknown' })])
    if (!g) throw new Error('no group')
    expect(choiceFor(g, { [g.id]: 'ignore' })).toBe('ignore')
    expect(choiceFor(g, { [g.id]: 'manage' })).toBe('watch')
  })
})
