import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  buildOffer,
  changedKeys,
  leftApps,
  runSharedEnvApply,
} from './sharedEnvApply'

interface FakeApp {
  env?: string
  suspended?: boolean
  protected?: boolean
  outcome?: string
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status })
}

function fakeServer(apps: Record<string, FakeApp>) {
  const restarted: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url === '/api/v1/environments') {
        return Promise.resolve(json([{ id: 'prod', protected: true }]))
      }
      const [name = '', tail = ''] = url
        .replace('/api/v1/apps/', '')
        .split(/\/(.*)/)
      const app = apps[name] ?? {}
      if (tail === 'restart' && init?.method === 'POST') {
        restarted.push(name)
        return Promise.resolve(json({ name }))
      }
      if (tail === 'protection') {
        return Promise.resolve(json({ protected: app.protected === true }))
      }
      if (tail === 'deploy-attempts') {
        const old = { id: 'old', source: 'restart' }
        const rows = restarted.includes(name)
          ? [{ id: 'new', source: 'restart' }, old]
          : [old]
        return Promise.resolve(json(rows))
      }
      if (tail === 'deploys/new') {
        return Promise.resolve(json({ outcome: app.outcome ?? 'healthy' }))
      }
      return Promise.resolve(
        json({
          name,
          environment_id: app.env,
          suspended: app.suspended === true,
        }),
      )
    }),
  )
  return restarted
}

const run = (apps: string[]) =>
  runSharedEnvApply(
    apps,
    () => undefined,
    () => false,
  )

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('buildOffer', () => {
  it('unions apps of changed keys and reads a deleted key from before', () => {
    const changes = changedKeys(
      { A: '1', B: '1', GONE: '1', SAME: '1' },
      { A: '2', B: '2', SAME: '1' },
    )
    const offer = buildOffer(
      changes,
      [{ key: 'GONE', apps: ['worker'], hidden_apps: 2 }],
      [
        { key: 'A', apps: ['api', 'web'], hidden_apps: 1 },
        { key: 'B', apps: ['api'], hidden_apps: 0 },
        { key: 'SAME', apps: ['other'], hidden_apps: 0 },
      ],
    )
    expect(changes.removed).toEqual(['GONE'])
    expect(offer.apps).toEqual(['api', 'web', 'worker'])
    expect(offer.hidden).toBe(2)
  })

  it('flags build time keys and offers nothing when no app uses the key', () => {
    const offer = buildOffer(
      changedKeys({}, { VITE_URL: 'x', FREE: 'y' }),
      [],
      [
        { key: 'VITE_URL', apps: ['web'], hidden_apps: 0 },
        { key: 'FREE', apps: [], hidden_apps: 0 },
      ],
    )
    expect(offer.buildKeys).toEqual(['VITE_URL'])
    expect(buildOffer(changedKeys({}, { X: '1' }), [], []).apps).toHaveLength(0)
  })
})

describe('runSharedEnvApply', () => {
  it('skips protected and stopped apps without restarting them', async () => {
    const restarted = fakeServer({
      a: { env: 'prod' },
      b: { env: 'unknown' },
      c: { suspended: true },
      d: { protected: true },
      e: {},
    })
    const results = await run(['a', 'b', 'c', 'd', 'e'])
    expect(results.map((r) => r.state)).toEqual([
      'skipped_protected',
      'skipped_protected',
      'skipped_stopped',
      'skipped_protected',
      'healthy',
    ])
    expect(restarted).toEqual(['e'])
    expect(leftApps(results)).toEqual([])
  })

  it('stops at the first app that does not come back healthy', async () => {
    const restarted = fakeServer({ b: { outcome: 'failed' } })
    const results = await run(['a', 'b', 'c'])
    expect(results.map((r) => r.state)).toEqual([
      'healthy',
      'failed',
      'not_restarted',
    ])
    expect(restarted).toEqual(['a', 'b'])
    expect(leftApps(results)).toEqual(['b', 'c'])
  })

  it('starts no restart once told to stop', async () => {
    const restarted = fakeServer({})
    await runSharedEnvApply(
      ['a'],
      () => undefined,
      () => true,
    )
    expect(restarted).toEqual([])
  })
})
