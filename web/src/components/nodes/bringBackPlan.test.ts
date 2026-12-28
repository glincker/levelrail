import { afterEach, describe, expect, it, vi } from 'vitest'
import type { NodeDrain, NodeMove } from '../../types/nodeMoves'
import { checkItem, drainedItems } from './bringBackPlan'

const move = (id: string, kind: 'app' | 'database', status = 'succeeded') =>
  ({
    id,
    kind,
    resource: id,
    from_node_id: 'n1',
    to_node_id: 'n2',
    stateful: kind === 'database',
    status,
  }) as unknown as NodeMove

const drain = {
  node_id: 'n1',
  moves: [move('a', 'app'), move('d', 'database'), move('f', 'app', 'failed')],
} as unknown as NodeDrain

function stub(preview: object, latest: string, status = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const isPreview = String(input).includes('/move/preview')
      return Promise.resolve({
        ok: !isPreview || status < 300,
        status: isPreview ? status : 200,
        json: () => Promise.resolve(isPreview ? preview : [{ id: latest }]),
      } as unknown as Response)
    }),
  )
}

const at = (from: string, extra: object = {}) => ({
  from_node_id: from,
  to_node_id: 'n1',
  allowed: true,
  ...extra,
})

describe('bringBackPlan', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  const item = drainedItems(drain)[1]!

  it('keeps only succeeded moves, databases first', () => {
    expect(drainedItems(drain).map((i) => i.name)).toEqual(['d', 'a'])
  })

  it.each([
    ['still there', at('n2'), 'a', 200, undefined],
    ['already back', at('n1'), 'a', 200, 'alreadyBack'],
    ['moved elsewhere', at('n3'), 'a', 200, 'movedAgain'],
    ['moved and returned', at('n2'), 'later', 200, 'movedAgain'],
    ['deleted', {}, 'a', 404, 'deleted'],
    [
      'refused',
      at('n2', { allowed: false, refusal: 'no GPU' }),
      'a',
      200,
      'refused',
    ],
  ])('%s', async (_n, preview, latest, status, want) => {
    stub(preview, latest, status)
    expect((await checkItem(item, false)).skip).toBe(want)
  })

  it('ignores the cordon refusal that reopening removes', async () => {
    stub(at('n2', { allowed: false, refusal: 'node n1 is cordoned' }), 'a')
    expect((await checkItem(item, true)).skip).toBeUndefined()
  })
})
