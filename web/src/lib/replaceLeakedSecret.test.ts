import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  loadLeakPlan,
  replaceLeakedSecret,
  type LeakPlan,
} from './replaceLeakedSecret'

const VALUE = 'new-secret-for-test'
const plan: LeakPlan = {
  findingId: 'sl_1',
  key: 'API_KEY',
  updatedAt: 't1',
  warnings: [],
}

type Reply = () => Response

const json = (body: unknown, status = 200): Reply => {
  return () => new Response(JSON.stringify(body), { status })
}
const offline: Reply = () => {
  throw new TypeError('Failed to fetch')
}

function server(overrides: Record<string, Reply> = {}) {
  let restarted = false
  const secret = { key: 'API_KEY', locked: false, updated_at: 't1' }
  const routes: Record<string, Reply> = {
    'GET /secret-leaks?include_dismissed=true': json([
      { id: 'sl_1', kind: 'secret', name: 'API_KEY' },
    ]),
    'GET ': json({ name: 'web', secret_env: ['API_KEY'], suspended: false }),
    'GET /secrets': json([secret]),
    'GET /env/bound': json([]),
    'GET /protection': json({ protected: false }),
    'GET /secret-rotation': json([]),
    'POST /secrets/API_KEY/rotate': json({ key: 'API_KEY' }),
    'GET /deploy-attempts': () =>
      new Response(
        JSON.stringify(
          restarted
            ? [{ id: 'd2', source: 'restart', started_at: 's2' }]
            : [{ id: 'd1', source: 'restart', started_at: 's1' }],
        ),
      ),
    'POST /restart': () => {
      restarted = true
      return new Response('{}')
    },
    'GET /deploys/d2': json({ outcome: 'healthy' }),
    'POST /secret-leaks/sl_1/dismiss': () =>
      new Response(null, { status: 204 }),
    ...overrides,
  }
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const path = url.replace('/api/v1/apps/web', '')
    const reply = routes[`${init?.method ?? 'GET'} ${path}`]
    if (!reply) return Promise.reject(new Error(`unexpected ${path}`))
    return Promise.resolve().then(reply)
  })
  vi.stubGlobal('fetch', fetchMock)
  const sent = (suffix: string) =>
    fetchMock.mock.calls.filter(
      ([url, init]) => init?.method === 'POST' && url.endsWith(suffix),
    )
  return { fetchMock, sent }
}

const run = () => replaceLeakedSecret('web', plan, VALUE, () => {})

afterEach(() => vi.unstubAllGlobals())

describe('replaceLeakedSecret', () => {
  it('saves, restarts, waits for that restart and closes', async () => {
    const { fetchMock, sent } = server()
    await expect(run()).resolves.toMatchObject({ outcome: 'closed' })
    expect(sent('/dismiss')[0]?.[1]?.body).toBe(
      JSON.stringify({ resolved_since: 's2' }),
    )
    const carrying = fetchMock.mock.calls.filter(([url, init]) =>
      `${url}${(init?.body as string | undefined) ?? ''}`.includes(VALUE),
    )
    expect(carrying).toHaveLength(1)
  })

  it('leaves the finding open when the restart is not healthy', async () => {
    const { sent } = server({
      'GET /deploys/d2': json({ outcome: 'failed' }),
    })
    await expect(run()).resolves.toMatchObject({ outcome: 'restart_failed' })
    expect(sent('/dismiss')).toHaveLength(0)
  })

  it('does not restart when the save is refused', async () => {
    const { sent } = server({
      'POST /secrets/API_KEY/rotate': json({ error: `bad ${VALUE}` }, 400),
    })
    const result = await run()
    expect(result.outcome).toBe('save_refused')
    expect(result.detail).toBeUndefined()
    expect(sent('/restart')).toHaveLength(0)
  })

  it('reads the state again after an unclear save', async () => {
    const { sent } = server({ 'POST /secrets/API_KEY/rotate': offline })
    await expect(run()).resolves.toMatchObject({
      outcome: 'save_unclear',
      readBack: 'unchanged',
    })
    expect(sent('/restart')).toHaveLength(0)
  })

  it('reports an unclear close without claiming success', async () => {
    server({ 'POST /secret-leaks/sl_1/dismiss': offline })
    await expect(run()).resolves.toMatchObject({
      outcome: 'close_unclear',
      readBack: 'open',
    })
  })

  it.each([
    ['locked', 'GET /secrets', [{ key: 'API_KEY', locked: true }]],
    ['app_protected', 'GET /protection', { protected: true }],
    ['stopped', 'GET ', { secret_env: ['API_KEY'], suspended: true }],
  ])('refuses %s', async (reason, route, body) => {
    server({ [route]: json(body) })
    await expect(loadLeakPlan('web', 'sl_1')).resolves.toMatchObject({
      refusal: { reason },
    })
  })

  it.each([
    [
      'env_protected',
      { environment_id: 'e1' },
      json([{ id: 'e1', protected: true }]),
    ],
    ['env_unknown', { environment_id: 'e1' }, json([])],
    ['env_unknown', { environment_id: 'e1' }, json({ error: 'no' }, 403)],
    ['stack', { managed_by_stack: 'prod' }, json([])],
  ])('warns about %s and lets the server decide', async (reason, app, envs) => {
    const { sent } = server({
      'GET ': json({ secret_env: ['API_KEY'], ...app }),
      'GET /api/v1/environments': envs,
    })
    const { plan: loaded } = await loadLeakPlan('web', 'sl_1')
    expect(loaded?.warnings.map((w) => w.reason)).toEqual([reason])
    await expect(run()).resolves.toMatchObject({ outcome: 'closed' })
    expect(sent('/rotate')).toHaveLength(1)
  })

  it('shows the refusal of a locked stack and does not restart', async () => {
    const { sent } = server({
      'GET ': json({ secret_env: ['API_KEY'], managed_by_stack: 'prod' }),
      'POST /secrets/API_KEY/rotate': json({ error: 'stack is locked' }, 409),
    })
    await expect(run()).resolves.toMatchObject({
      outcome: 'save_refused',
      detail: 'stack is locked',
    })
    expect(sent('/restart')).toHaveLength(0)
  })
})
