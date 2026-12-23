import { describe, expect, it, vi } from 'vitest'
import { createScenarioFetch } from './interceptor'
import { buildScenario, type ScenarioName } from './fixtures/scenarios'
import { makeApp, makeNode } from './fixtures/factories'

function setup(
  scenario: ScenarioName,
  over: { random?: () => number; sleep?: (ms: number) => Promise<void> } = {},
) {
  const base = vi.fn(() =>
    Promise.resolve(new Response('live', { status: 200 })),
  )
  const onMutation = vi.fn()
  const fetchLike = createScenarioFetch({
    scenario,
    data: buildScenario(scenario),
    base,
    onMutation,
    ...over,
  })
  return { fetchLike, base, onMutation }
}

describe('scenario fetch', () => {
  it('answers a mocked list from fixtures', async () => {
    const { fetchLike } = setup('rich')
    const apps = (await (await fetchLike('/api/v1/apps')).json()) as unknown[]
    expect(apps).toHaveLength(30)
    const empty = setup('empty')
    expect(await (await empty.fetchLike('/api/v1/apps')).json()).toEqual([])
  })

  it('plays the preview gate reveal behind a stubbed step up', async () => {
    const { fetchLike } = setup('rich')
    const apps = (await (await fetchLike('/api/v1/apps')).json()) as {
      name: string
    }[]
    const base = `/api/v1/apps/${apps[0]?.name ?? ''}/preview-policy`
    const policy = (await (await fetchLike(base)).json()) as {
      gate_generated: boolean
    }
    expect(policy.gate_generated).toBe(true)
    const post = { method: 'POST' }
    expect((await fetchLike(`${base}/reveal-gate-password`, post)).status).toBe(
      403,
    )
    await fetchLike('/api/v1/auth/step-up', post)
    const ok = (await (
      await fetchLike(`${base}/reveal-gate-password`, post)
    ).json()) as { password: string }
    expect(ok.password).toBe('dev-preview-xxxx')
  })

  it('pages nodes and reports the total', async () => {
    const { fetchLike } = setup('rich')
    const res = await fetchLike('/api/v1/nodes?limit=2&offset=0')
    expect(res.headers.get('X-Total-Count')).toBe('6')
    expect(await res.json()).toHaveLength(2)
  })

  it('answers a loud 404 and warns once for unmocked reads, and passes non api calls through', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    const { fetchLike, base } = setup('rich')
    const res = await fetchLike('/api/v1/something-else')
    expect(res.status).toBe(404)
    await fetchLike('/api/v1/something-else')
    expect(warn).toHaveBeenCalledTimes(1)
    expect(warn).toHaveBeenCalledWith(
      '[scenario] unmocked GET /api/v1/something-else',
    )
    await fetchLike('/assets/logo.svg')
    expect(base).toHaveBeenCalledTimes(1)
    warn.mockRestore()
  })

  it.each([
    '/api/v1/domains',
    '/api/v1/domains/app-1.example.com',
    '/api/v1/certificates',
    '/api/v1/settings/ingress',
    '/api/v1/settings/dashboard-url',
    '/api/v1/apps/app-1/deploys',
    '/api/v1/nodes/resource-usage',
    '/api/v1/backups/summary',
    '/api/v1/security/summary',
    '/api/v1/slo/summary',
    '/api/v1/cloud/summary',
    '/api/v1/system/server-address',
    '/api/v1/setup/access',
    '/api/v1/apps/app-1/containers',
  ])('never answers a page-load read %s with a 404 in rich', async (path) => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    const { fetchLike } = setup('rich')
    const first = buildScenario('rich').apps[0]
    const target = path.replace('app-1.example.com', first?.domains?.[0] ?? '')
    const res = await fetchLike(target.replace('app-1', first?.name ?? 'x'))
    expect(res.status).toBe(200)
    warn.mockRestore()
  })

  it('swallows a Request DELETE and a DELETE to an unmocked path', async () => {
    const { fetchLike, base, onMutation } = setup('rich')
    await fetchLike(
      new Request(`${window.location.origin}/api/v1/apps/x`, {
        method: 'DELETE',
      }),
    )
    await fetchLike('/api/v1/unknown/thing', { method: 'DELETE' })
    expect(onMutation).toHaveBeenCalledTimes(2)
    expect(base).not.toHaveBeenCalled()
  })

  it('swallows writes and reports them', async () => {
    const { fetchLike, base, onMutation } = setup('rich')
    const res = await fetchLike('/api/v1/apps/x/restart', { method: 'POST' })
    expect(res.status).toBe(200)
    expect(onMutation).toHaveBeenCalledWith('POST', '/api/v1/apps/x/restart')
    expect(base).not.toHaveBeenCalled()
  })

  it('fails lists in the error scenario and keeps the session', async () => {
    const { fetchLike } = setup('error')
    expect((await fetchLike('/api/v1/apps')).status).toBe(500)
    expect((await fetchLike('/api/v1/builders')).status).toBe(403)
    expect((await fetchLike('/api/v1/auth/session')).status).toBe(200)
  })

  it('never resolves in the loading scenario and honors abort', async () => {
    const { fetchLike } = setup('loading')
    const ctl = new AbortController()
    const pending = fetchLike('/api/v1/apps', { signal: ctl.signal })
    ctl.abort()
    await expect(pending).rejects.toThrow()
  })

  it('adds 1 to 3 seconds of latency in the slow scenario', async () => {
    const sleep = vi.fn(() => Promise.resolve())
    const { fetchLike } = setup('slow', { random: () => 0.5, sleep })
    await fetchLike('/api/v1/apps')
    expect(sleep).toHaveBeenCalledWith(2000, null)
  })

  it('serves a deployment cursor page', async () => {
    const { fetchLike } = setup('rich')
    const page = (await (
      await fetchLike('/api/v1/deployments?limit=25')
    ).json()) as { items: unknown[]; next_cursor: string }
    expect(page.items).toHaveLength(25)
    expect(page.next_cursor).toBe('25')
  })
})

describe('created resources', () => {
  const post = (body: unknown) => ({
    method: 'POST',
    body: JSON.stringify(body),
  })

  function memoryStorage() {
    const rows = new Map<string, string>()
    return {
      getItem: (k: string) => rows.get(k) ?? null,
      setItem: (k: string, v: string) => void rows.set(k, v),
    }
  }

  function withStorage(storage: ReturnType<typeof memoryStorage>) {
    return createScenarioFetch({
      scenario: 'rich',
      data: buildScenario('rich'),
      base: vi.fn(),
      onMutation: () => undefined,
      storage,
    })
  }

  it.each([
    ['databases', { name: 'orders', engine: 'redis', version: '7' }],
    ['apps', { name: 'orders', image: 'nginx', port: 80 }],
  ])(
    'opens and lists a created %s row, also after a reload',
    async (kind, body) => {
      const storage = memoryStorage()
      const first = withStorage(storage)
      const res = await first(`/api/v1/${kind}`, post(body))
      expect(res.status).toBe(201)
      expect(await res.json()).toMatchObject({ name: 'orders' })
      expect((await first(`/api/v1/${kind}`, post(body))).status).toBe(409)

      const reloaded = withStorage(storage)
      const one = await reloaded(`/api/v1/${kind}/orders`)
      expect(one.status).toBe(200)
      const list = (await (await reloaded(`/api/v1/${kind}`)).json()) as {
        name: string
      }[]
      expect(list.filter((r) => r.name === 'orders')).toHaveLength(1)
    },
  )
})

describe('brand', () => {
  it.each([
    'empty',
    'single',
    'rich',
    'stress',
    'slow',
    'error',
    'loading',
  ] as const)('answers 200 for %s', async (name) => {
    const { fetchLike } = setup(name, { sleep: () => Promise.resolve() })
    const ctl = new AbortController()
    const res = fetchLike('/api/v1/brand', { signal: ctl.signal })
    const out = await res
    expect(out.status).toBe(200)
    expect(
      ((await out.json()) as { PrimaryColor: string }).PrimaryColor,
    ).not.toBe('')
  })
})

describe('factories', () => {
  it('build typed rows with relative timestamps', () => {
    const app = makeApp('web', {}, 'failed')
    expect(app.status.variant).toBe('destructive')
    const { node, usage } = makeNode('n1', {}, 'critical')
    expect(Date.now() - new Date(node.created_at).getTime()).toBeGreaterThan(0)
    expect(
      (usage.disk_used_bytes ?? 0) / (usage.disk_total_bytes ?? 1),
    ).toBeGreaterThan(0.9)
  })

  it('stress data has the extremes', () => {
    const data = buildScenario('stress')
    expect(data.apps).toHaveLength(200)
    expect(data.apps.some((a) => a.name.length > 60)).toBe(true)
    expect(data.apps.some((a) => a.summary === undefined)).toBe(true)
  })
})

describe('schedules and dashboards fixtures', () => {
  it('has runs and boards to show outside the empty scenario', async () => {
    const read = async (scenario: ScenarioName, path: string) =>
      (await setup(scenario).fetchLike(path)).json() as Promise<unknown>
    expect(await read('fleet', '/api/v1/dashboards')).toHaveLength(2)
    expect(await read('empty', '/api/v1/dashboards')).toEqual([])
    const plan = (await read('fleet', '/api/v1/schedules')) as {
      items: unknown[]
    }
    expect(plan.items.length).toBeGreaterThan(0)
  })
})
