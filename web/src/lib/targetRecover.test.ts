import { afterEach, describe, expect, it, vi } from 'vitest'
import { findFailedBackups, runRecover, TargetTestError } from './targetRecover'

const never = () => false

const row = (id: string, status: string, day: number, target = 't1') => ({
  id,
  status,
  target_id: target,
  started_at: `2026-01-0${day}T00:00:00Z`,
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function fakeBackups(opts: { testFails?: boolean; failsAgain?: string } = {}) {
  const rows: Record<string, ReturnType<typeof row>[]> = {
    'database:a': [row('a1', 'failed', 2)],
    'database:ok': [row('o1', 'failed', 1), row('o2', 'succeeded', 2)],
    'database:other': [row('x1', 'failed', 2, 't2')],
    'volume:shop/data': [row('v1', 'failed', 2)],
    'compose:shop/pg': [row('c1', 'failed', 2)],
  }
  const calls: string[] = []
  const started: string[] = []
  let n = 0
  const add = (key: string, status: string) => {
    n += 1
    const next = {
      ...row(`new${n}`, status, 3),
      started_at: `2026-02-${10 + n}`,
    }
    rows[key] = [next, ...(rows[key] ?? [])]
    return next
  }
  const keyOf = (path: string) => {
    let m = /^\/api\/v1\/databases\/([^/]+)\/backups$/.exec(path)
    if (m) return `database:${m[1]}`
    m = /\/apps\/([^/]+)\/volumes\/([^/]+)\/backups$/.exec(path)
    if (m) return `volume:${m[1]}/${m[2]}`
    m = /\/apps\/([^/]+)\/compose-db-services\/([^/]+)\/backups$/.exec(path)
    return m ? `compose:${m[1]}/${m[2]}` : ''
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const path = url.split('?')[0] ?? ''
      calls.push(path)
      if (path.endsWith('/test')) {
        return Promise.resolve(
          opts.testFails
            ? json({ error: 'bad key' }, 400)
            : new Response(null, { status: 204 }),
        )
      }
      if (path === '/api/v1/backups/coverage') {
        return Promise.resolve(
          json({
            resources: [
              ...['a', 'ok', 'other', 'broken'].map((name) => ({
                kind: 'database',
                name,
              })),
              { kind: 'volume', app_name: 'shop', name: 'data' },
            ],
          }),
        )
      }
      if (path === '/api/v1/apps')
        return Promise.resolve(json([{ name: 'shop' }]))
      if (path.endsWith('/compose-db-services')) {
        return Promise.resolve(json([{ service: 'pg' }]))
      }
      const key = keyOf(path)
      if (key === 'database:broken') {
        return Promise.resolve(json({ error: 'history unavailable' }, 500))
      }
      if (init?.method === 'POST') {
        started.push(key)
        const status = opts.failsAgain === key ? 'failed' : 'succeeded'
        return Promise.resolve(json(add(key, status), 202))
      }
      return Promise.resolve(json(rows[key] ?? []))
    }),
  )
  return { calls, started, add }
}

describe('targetRecover', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('starts and reads nothing when the target test fails', async () => {
    const fake = fakeBackups({ testFails: true })
    await expect(findFailedBackups('t1', never)).rejects.toBeInstanceOf(
      TargetTestError,
    )
    await expect(runRecover('t1', [], vi.fn(), never)).rejects.toThrow(
      'bad key',
    )
    expect(fake.calls.every((c) => c.endsWith('/t1/test'))).toBe(true)
  })

  it('picks only newest failures, with compose and unreadable items', async () => {
    fakeBackups()
    const found = await findFailedBackups('t1', never)
    expect(found.items.map((i) => i.id)).toEqual([
      'compose:shop/pg',
      'database:a',
      'volume:shop/data',
    ])
    expect(found.unchecked).toEqual([
      { kind: 'item', label: 'broken', detail: 'history unavailable' },
    ])
  })

  it('backs up one at a time and keeps going after one fails again', async () => {
    const fake = fakeBackups({ failsAgain: 'database:a' })
    const found = await findFailedBackups('t1', never)
    const results = await runRecover('t1', found.items, vi.fn(), never)
    expect(results.map((r) => [r.id, r.state])).toEqual([
      ['compose:shop/pg', 'succeeded'],
      ['database:a', 'failed'],
      ['volume:shop/data', 'succeeded'],
    ])
    expect(fake.started).toEqual([
      'compose:shop/pg',
      'database:a',
      'volume:shop/data',
    ])

    // A second run over the same list starts only what still needs it.
    const again = await runRecover('t1', found.items, vi.fn(), never)
    expect(again.map((r) => r.state)).toEqual([
      'notNeeded',
      'failed',
      'notNeeded',
    ])
    expect(fake.started.slice(3)).toEqual(['database:a'])
  })

  it('starts nothing when told to stop during the read before the start', async () => {
    const fake = fakeBackups()
    const results = await runRecover(
      't1',
      [{ id: 'database:a', kind: 'database', app: '', name: 'a' }],
      vi.fn(),
      () => fake.calls.includes('/api/v1/databases/a/backups'),
    )
    expect(results[0]?.state).toBe('waiting')
    expect(fake.started).toEqual([])
  })

  it('does not double a running backup', async () => {
    const fake = fakeBackups()
    const found = await findFailedBackups('t1', never)
    fake.add('database:a', 'running')
    const results = await runRecover('t1', found.items, vi.fn(), never)
    expect(results[1]?.state).toBe('alreadyRunning')
    expect(fake.started).not.toContain('database:a')
  })
})
