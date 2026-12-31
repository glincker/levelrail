import { describe, expect, it } from 'vitest'
import type { Snapshot } from '../../types/timeMachine'
import { groupByDay, keptEntry, matchesResource, rowSentence } from './sentence'

function snapshot(over: Partial<Snapshot> = {}): Snapshot {
  return {
    id: 1,
    at: '2026-12-29T10:00:00',
    pinned: false,
    changes: { added: 0, changed: 0, removed: 0 },
    ...over,
  }
}

const cause = (actor: string) => ({
  actor,
  method: 'PUT',
  path: '/api/v1/apps/web',
  count: 1,
})

describe('timeline sentence', () => {
  it('names each actor once and counts what is not listed', () => {
    const s = rowSentence(
      snapshot({
        causes: [cause('dana'), cause('dana'), cause('ci'), cause('bot')],
        changes: {
          added: 1,
          changed: 60,
          removed: 0,
          items: [
            { op: 'changed', kind: 'App', name: 'web' },
            { op: 'added', kind: 'Database', name: 'redis' },
            { op: 'changed', kind: 'App', name: 'api' },
            { op: 'changed', kind: 'App', name: 'worker' },
          ],
        },
      }),
    )
    expect(s.actors).toEqual(['dana', 'ci'])
    expect(s.moreActors).toBe(1)
    expect(s.changes.map((c) => c.name)).toEqual(['web', 'redis', 'api'])
    expect(s.moreChanges).toBe(58)
  })

  it('copes with a point that has no causes and no changes', () => {
    const s = rowSentence(snapshot({ causes: null }))
    expect(s).toMatchObject({ actors: [], changes: [], moreChanges: 0 })
  })

  it('searches resource names and groups by day', () => {
    const web = snapshot({
      changes: {
        added: 1,
        changed: 0,
        removed: 0,
        items: [{ op: 'added', kind: 'App', name: 'Web' }],
      },
    })
    expect(matchesResource(web, ' we ')).toBe(true)
    expect(matchesResource(web, 'redis')).toBe(false)
    const days = groupByDay([
      snapshot({ id: 3, at: '2026-12-29T23:00:00' }),
      snapshot({ id: 2, at: '2026-12-29T01:00:00' }),
      snapshot({ id: 1, at: '2026-12-28T12:00:00' }),
    ])
    expect(days.map((d) => d.items.map((i) => i.id))).toEqual([[3, 2], [1]])
  })

  it('reads kept plan paths and leaves unknown ones alone', () => {
    expect(keptEntry('domains[shop.example.com]')).toEqual({
      kind: 'domain',
      value: 'shop.example.com',
    })
    expect(keptEntry('env.API_URL')).toEqual({ kind: 'env', value: 'API_URL' })
    expect(keptEntry('replicas')).toBeNull()
    expect(keptEntry('other.thing')).toBeNull()
    expect(keptEntry('')).toBeNull()
  })
})
