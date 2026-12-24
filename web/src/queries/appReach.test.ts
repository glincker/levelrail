import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { applyReachSteps, type ReachStep } from './appReach'

const rule = (name: string): ReachStep => ({
  kind: 'create_rule',
  rule: { name, enabled: true, conditions: [], action: 'deny' },
})

let calls: string[]

beforeEach(() => {
  calls = []
  vi.stubGlobal('fetch', (path: string, init?: RequestInit) => {
    const body = init?.body
      ? (JSON.parse(init.body as string) as { name: string })
      : null
    calls.push(`${init?.method} ${body?.name ?? path.split('/').pop()}`)
    if (body?.name === 'refused') {
      return Promise.resolve(
        new Response(JSON.stringify({ error: 'no' }), { status: 403 }),
      )
    }
    return Promise.resolve(
      init?.method === 'DELETE'
        ? new Response(null, { status: 204 })
        : new Response(JSON.stringify({ id: `id-${body?.name}` })),
    )
  })
})

afterEach(() => vi.unstubAllGlobals())

it('removes the old rules only after every new rule exists', async () => {
  await applyReachSteps('web', [
    rule('a'),
    rule('b'),
    { kind: 'delete_rule', rule_id: 'old' },
  ])
  expect(calls).toEqual(['POST a', 'POST b', 'DELETE old'])
})

it('takes new rules back when one is refused and keeps the old ones', async () => {
  await expect(
    applyReachSteps('web', [
      rule('a'),
      rule('refused'),
      { kind: 'delete_rule', rule_id: 'old' },
    ]),
  ).rejects.toThrow('no')
  expect(calls).toEqual(['POST a', 'POST refused', 'DELETE id-a'])
})
