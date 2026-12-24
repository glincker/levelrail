import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  copyToApps,
  isCopyable,
  planState,
  planTarget,
  planTargets,
  type CopyResult,
  type Seen,
  type SourceFile,
} from './copyAppFile'

const source: SourceFile = { path: '/etc/log.yaml', mode: '0644', content: 'a' }
const file = (content: string, mode = '0644', secret = false) => ({
  path: source.path,
  mode,
  secret,
  redacted: secret,
  size_bytes: secret ? 0 : content.length,
  content: secret ? undefined : content,
})

function reply(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status })
}

interface Fake {
  files: Record<string, ReturnType<typeof file>[]>
  refuse?: string[]
  lost?: string[]
  outcome?: string
}

function fake({ files, refuse = [], lost = [], outcome = 'healthy' }: Fake) {
  const calls: string[] = []
  const puts: Record<string, unknown> = {}
  const deploys: Record<string, number> = {}
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const app = input.split('/')[4] ?? ''
      const method = init?.method ?? 'GET'
      if (method !== 'GET') calls.push(`${method} ${input}`)
      if (method === 'PUT') {
        if (refuse.includes(app)) {
          return Promise.resolve(reply({ error: 'not allowed' }, 403))
        }
        puts[app] = JSON.parse(init?.body as string) as unknown
        if (lost.includes(app)) return Promise.reject(new Error('offline'))
        return Promise.resolve(reply({}))
      }
      if (input.endsWith('/restart')) {
        deploys[app] = 1
        return Promise.resolve(reply({ name: app }))
      }
      if (input.includes('/deploys/')) {
        return Promise.resolve(
          reply({ id: `${app}-${deploys[app] ?? 0}`, outcome }),
        )
      }
      return Promise.resolve(reply({ files: files[app] ?? [] }))
    }),
  )
  return { calls, puts }
}

async function run(
  targets: { app: string; seen: Seen }[],
  choices = { copyMode: false, restart: false },
): Promise<CopyResult[]> {
  let last: CopyResult[] = []
  await copyToApps(
    source,
    targets,
    choices,
    (r) => (last = r),
    () => true,
  )
  return last
}

afterEach(() => vi.unstubAllGlobals())

describe('copyAppFile', () => {
  it('refuses secret and masked sources', () => {
    expect(isCopyable(file('', '0644', true))).toBe(false)
    expect(isCopyable(file('a'))).toBe(true)
  })

  it('tells new, same, different, secret and unreadable apart', async () => {
    fake({
      files: {
        same: [file('a')],
        other: [file('b')],
        hidden: [file('', '0644', true)],
      },
    })
    const states = []
    for (const app of ['fresh', 'same', 'other', 'hidden']) {
      states.push(planState(await planTarget(app, source.path), source, false))
    }
    expect(states).toEqual(['new', 'same', 'different', 'secret'])
    expect(planState({ app: 'x', error: 'no' }, source, false)).toBe('unread')
  })

  it('keeps the target mode and never restarts by itself', async () => {
    const { calls, puts } = fake({ files: { api: [file('b', '0600')] } })
    const results = await run([
      { app: 'api', seen: { content: 'b', mode: '0600', secret: false } },
    ])
    expect(results[0]).toMatchObject({ state: 'copied', restart: 'needed' })
    expect(puts.api).toMatchObject({ mode: '0600', content: 'a' })
    expect(calls).toEqual(['PUT /api/v1/apps/api/files'])
  })

  it('writes nothing over a changed or now secret file', async () => {
    const { calls } = fake({
      files: { moved: [file('c')], hidden: [file('', '0644', true)] },
    })
    const results = await run([
      { app: 'moved', seen: { content: 'b', mode: '0644', secret: false } },
      { app: 'hidden', seen: null },
    ])
    expect(results.map((r) => r.state)).toEqual(['changed', 'secret'])
    expect(calls).toEqual([])
  })

  it('reports a refusal and an unclear write without resending', async () => {
    const { calls } = fake({ files: {}, refuse: ['no'], lost: ['lost'] })
    const results = await run([
      { app: 'no', seen: null },
      { app: 'lost', seen: null },
    ])
    expect(results[0]).toMatchObject({
      state: 'refused',
      message: 'not allowed',
    })
    expect(results[1]?.state).toBe('unclear')
    expect(calls).toHaveLength(2)
  })

  it.each([401, 429])('ends the whole run on a %i', async (status) => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${input}`)
        return Promise.resolve(
          init?.method === 'PUT'
            ? reply({ error: 'stop' }, status)
            : reply({ files: [] }),
        )
      }),
    )
    const results = await run([
      { app: 'one', seen: null },
      { app: 'two', seen: null },
    ])
    expect(results.map((r) => r.state)).toEqual(['refused', 'notSent'])
    expect(calls.some((c) => c.includes('/two/'))).toBe(false)
  })

  it('does not retry a poll that answers 401', async () => {
    let restarted = false
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.endsWith('/restart')) {
        restarted = true
        return Promise.resolve(reply({ name: 'one' }))
      }
      if (input.includes('/deploys/')) {
        return Promise.resolve(
          restarted
            ? reply({ error: 'signed out' }, 401)
            : reply({ id: 'old' }),
        )
      }
      return Promise.resolve(reply(init?.method === 'PUT' ? {} : { files: [] }))
    })
    vi.stubGlobal('fetch', fetchMock)
    const results = await run(
      [
        { app: 'one', seen: null },
        { app: 'two', seen: null },
      ],
      { copyMode: false, restart: true },
    )
    expect(results[0]).toMatchObject({ state: 'copied', restart: 'unknown' })
    expect(results[1]?.state).toBe('notSent')
    expect(
      fetchMock.mock.calls.filter(([url]) => url.includes('/deploys/')),
    ).toHaveLength(2)
  })

  it('stops comparing after a 429', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(reply({ error: 'slow down' }, 429)),
    )
    vi.stubGlobal('fetch', fetchMock)
    const plans = await planTargets(['one', 'two'], source.path, () => true)
    expect(plans.map((p) => planState(p, source, false))).toEqual([
      'unread',
      'notSent',
    ])
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('stops after the first restart that is not healthy', async () => {
    const { calls } = fake({ files: {}, outcome: 'failed' })
    const results = await run(
      [
        { app: 'one', seen: null },
        { app: 'two', seen: null },
      ],
      { copyMode: false, restart: true },
    )
    expect(results[0]).toMatchObject({
      state: 'copied',
      restart: 'unhealthy',
    })
    expect(results[1]?.state).toBe('notSent')
    expect(calls).toEqual([
      'PUT /api/v1/apps/one/files',
      'POST /api/v1/apps/one/restart',
    ])
  })
})
