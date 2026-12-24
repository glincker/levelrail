import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  followRestart,
  loadReplacePlan,
  restartAndFollow,
  saveExpiry,
  saveValue,
} from './replaceExpiringSecret'

const VALUE = 'sk_new_value_123'
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function fake(routes: Record<string, () => Response>) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const route = routes[`${init?.method ?? 'GET'} ${url}`]
    return route
      ? Promise.resolve(route())
      : Promise.reject(new TypeError(`no route ${url}`))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const reads = {
  'GET /api/v1/apps/api': () =>
    json({ name: 'api', secret_env: ['PAY_KEY'], suspended: false }),
  'GET /api/v1/apps/api/secrets': () =>
    json([{ key: 'PAY_KEY', locked: false, updated_at: 't1' }]),
  'GET /api/v1/apps/api/env/bound': () => json([]),
}

afterEach(() => {
  vi.unstubAllGlobals()
})

async function plan() {
  const result = await loadReplacePlan('api', 'PAY_KEY')
  if (!result.plan) throw new Error('refused')
  return result.plan
}

describe('replaceExpiringSecret', () => {
  it('refuses a vault reference', async () => {
    fake({
      ...reads,
      'GET /api/v1/apps/api': () =>
        json({ vault_env: { PAY_KEY: { path: 'p', key: 'k' } } }),
    })
    const result = await loadReplacePlan('api', 'PAY_KEY')
    expect(result.refusal?.reason).toBe('vault')
  })

  it('drops a refusal message that repeats the value', async () => {
    fake({
      ...reads,
      'PUT /api/v1/apps/api/secrets/PAY_KEY': () =>
        json({ error: `bad value ${VALUE}` }, 400),
    })
    const result = await saveValue('api', await plan(), VALUE, false)
    expect(result).toEqual({ outcome: 'save_refused', detail: undefined })
  })

  it('reads back after a 5xx and never resends', async () => {
    const fetchMock = fake({
      ...reads,
      'PUT /api/v1/apps/api/secrets/PAY_KEY': () => json({ error: 'x' }, 500),
    })
    const result = await saveValue('api', await plan(), VALUE, false)
    expect(result.outcome).toBe('save_unclear')
    expect(result.readBack).toBe('unchanged')
    const puts = fetchMock.mock.calls.filter((c) => c[1]?.method === 'PUT')
    expect(puts).toHaveLength(1)
  })

  it.each([
    ['t1', 'save_unclear'],
    ['t2', 'saved'],
  ])('reads back a 200 (updated_at %s)', async (updatedAt, outcome) => {
    let reads200 = 0
    fake({
      ...reads,
      'GET /api/v1/apps/api/secrets': () =>
        json([
          {
            key: 'PAY_KEY',
            locked: false,
            updated_at: reads200++ < 2 ? 't1' : updatedAt,
          },
        ]),
      'PUT /api/v1/apps/api/secrets/PAY_KEY': () => json({}),
    })
    const result = await saveValue('api', await plan(), VALUE, false)
    expect(result.outcome).toBe(outcome)
  })

  it('keeps a superseded restart unclear', async () => {
    fake({
      'GET /api/v1/apps/api/deploy-attempts': () =>
        json([{ id: 'd1', outcome: 'superseded' }]),
    })
    expect(await followRestart('api', 'd1')).toEqual({
      outcome: 'restart_unclear',
    })
  })

  it('reports a refused date in the server words', async () => {
    fake({
      'PUT /api/v1/apps/api/secrets/PAY_KEY/expiry': () =>
        json({ error: 'expires_at must be in the future' }, 400),
    })
    expect(await saveExpiry('api', 'PAY_KEY', '2000-01-01')).toEqual({
      outcome: 'date_refused',
      detail: 'expires_at must be in the future',
    })
  })

  it('keeps a restart without an answer unclear', async () => {
    fake({ 'GET /api/v1/apps/api/deploy-attempts': () => json([]) })
    const result = await restartAndFollow('api')
    expect(result.outcome).toBe('restart_unclear')
  })
})
