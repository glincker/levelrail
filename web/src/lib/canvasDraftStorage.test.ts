import { beforeEach, describe, expect, it } from 'vitest'
import {
  clearDraft,
  draftStorageKey,
  loadDraft,
  pruneDraft,
  saveDraft,
} from './canvasDraftStorage'
import type { DraftOp } from './canvasDraft'

const ops: DraftOp[] = [
  { id: 'op-1', type: 'add-app', name: 'web', image: 'nginx', port: 80 },
  { id: 'op-2', type: 'connect', app: 'web', database: 'main', envVar: '' },
]

beforeEach(() => window.localStorage.clear())

describe('canvas draft storage', () => {
  it('round trips a draft per project', () => {
    saveDraft('p1', { ops, placements: { 'app:web': { x: 1, y: 2 } } })
    expect(loadDraft('p1')).toEqual({
      ops,
      placements: { 'app:web': { x: 1, y: 2 } },
    })
    expect(loadDraft('p2')).toBeNull()
    clearDraft('p1')
    expect(loadDraft('p1')).toBeNull()
  })

  it('round trips the deploy note', () => {
    saveDraft('p1', { ops, placements: {}, note: 'ship it' })
    expect(loadDraft('p1')?.note).toBe('ship it')
  })

  it('keeps a database draft with a blank version', () => {
    const db: DraftOp[] = [
      {
        id: 'op-1',
        type: 'add-database',
        name: 'main',
        engine: 'mysql',
        version: '',
      },
    ]
    saveDraft('p1', { ops: db, placements: {} })
    expect(loadDraft('p1')?.ops).toEqual(db)
  })

  it('drops corrupt JSON, wrong versions and wrong shapes', () => {
    const key = draftStorageKey('p1')
    for (const raw of [
      '{nope',
      JSON.stringify({ v: 2, ops, placements: {} }),
      JSON.stringify({
        v: 1,
        ops: [{ id: 'x', type: 'bogus' }],
        placements: {},
      }),
    ]) {
      window.localStorage.setItem(key, raw)
      expect(loadDraft('p1')).toBeNull()
      expect(window.localStorage.getItem(key)).toBeNull()
    }
  })

  it('prunes entries that refer to apps that no longer exist', () => {
    const live = {
      nodes: [
        { id: 'database:main', kind: 'database' as const, label: 'main' },
      ],
      edges: [],
    }
    const out = pruneDraft(
      {
        ops: [
          ...ops,
          { id: 'op-3', type: 'disconnect', app: 'gone', database: 'main' },
        ],
        placements: { 'app:web': { x: 1, y: 2 }, 'app:old': { x: 3, y: 4 } },
      },
      live,
    )
    expect(out.ops.map((o) => o.id)).toEqual(['op-1', 'op-2'])
    expect(Object.keys(out.placements)).toEqual(['app:web'])
  })
})
