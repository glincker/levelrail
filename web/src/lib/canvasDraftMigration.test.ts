import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { DraftOp } from './canvasDraft'
import {
  loadDraft,
  migrateLocalDraft,
  saveDraft,
  type ServerCanvasDraft,
} from './canvasDraftStorage'

const ops: DraftOp[] = [
  { id: 'op-1', type: 'add-app', name: 'web', image: 'nginx', port: 80 },
]
const none: ServerCanvasDraft = { ops: [], placements: {}, hash: '' }

beforeEach(() => window.localStorage.clear())

describe('canvas draft migration', () => {
  it('uploads a browser-only draft once and clears the local key', async () => {
    saveDraft('p1', { ops, placements: {} })
    const put = vi.fn((d: { ops: DraftOp[] }) =>
      Promise.resolve({ ops: d.ops, placements: {}, hash: 'h1' }),
    )
    const out = await migrateLocalDraft('p1', none, put)
    expect(put).toHaveBeenCalledTimes(1)
    expect(out.hash).toBe('h1')
    expect(loadDraft('p1')).toBeNull()
  })

  it('keeps the server draft and the local copy when the server has one', async () => {
    saveDraft('p1', { ops, placements: {} })
    const put = vi.fn()
    const server = { ops, placements: {}, hash: 'h9' }
    expect(await migrateLocalDraft('p1', server, put)).toBe(server)
    expect(put).not.toHaveBeenCalled()
    expect(loadDraft('p1')).not.toBeNull()
  })

  it('does nothing when neither side has a draft', async () => {
    const put = vi.fn()
    expect(await migrateLocalDraft('p1', none, put)).toBe(none)
    expect(put).not.toHaveBeenCalled()
  })
})
