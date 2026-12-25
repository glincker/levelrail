import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  findUnrestarted,
  planDatabaseSwitch,
  runDatabaseSwitch,
  type SwitchAppResult,
} from './databaseSwitch'

interface Link {
  app: string
  env_var: string
  field: string
  kind: string
}

interface Options {
  /** App whose deploy on the new database fails. */
  failDeploy?: string
  /** App with saved changes before anything runs. */
  pendingApp?: string
  /** A move whose answer is lost after the server applied it. */
  loseMove?: string
  /** A move that never answers; the server applies it when land() is called. */
  lateMove?: string
  /** Every move back to the old database fails. */
  loseUndo?: boolean
  crossNode?: boolean
  /** The restart starts no new container. */
  sameContainer?: boolean
  target?: Record<string, unknown>
}

const link = (app: string): Link => ({
  app,
  env_var: 'DATABASE_URL',
  field: 'url',
  kind: 'connection',
})

function stubServer(options: Options = {}) {
  const state = {
    links: {
      old: [link('api'), link('web')],
      new: [] as Link[],
    } as Record<string, Link[]>,
    restarts: { api: 0, web: 0 } as Record<string, number>,
    writes: [] as string[],
    aborted: [] as string[],
    /** The links of a database cannot be read any more. */
    hang: false,
    land: (() => undefined) as () => void,
  }
  const json = (body: unknown, code = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status: code }))
  const onNew = (app: string) =>
    (state.links.new ?? []).some((l) => l.app === app)
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const [, , , kind, name = '', sub = '', id] = url.split('/')
      if (kind === 'databases') {
        if (sub === 'status') return json([{ Type: 'Ready', Status: 'True' }])
        if (sub === 'clone-restores') {
          return json(
            name === 'old'
              ? [{ new_database_name: 'new', status: 'succeeded' }]
              : [],
          )
        }
        if (sub === 'links' && method === 'GET') {
          if (state.hang) return new Promise<Response>(() => undefined)
          return json({ links: state.links[name] ?? [] })
        }
        if (sub === 'links') {
          const body = JSON.parse(init?.body as string) as {
            app: string
            replaces: string
          }
          state.writes.push(`move ${body.app} ${body.replaces}>${name}`)
          if (options.loseUndo && name === 'old') {
            return Promise.reject(new TypeError('network down'))
          }
          if (options.lateMove === body.app && name === 'new') {
            state.land = () => {
              state.links.old = (state.links.old ?? []).filter(
                (l) => l.app !== body.app,
              )
              state.links.new = [link(body.app)]
            }
            return new Promise<Response>((_, reject) => {
              init?.signal?.addEventListener('abort', () => {
                state.aborted.push(body.app)
                reject(new DOMException('aborted', 'AbortError'))
              })
            })
          }
          const from = state.links[body.replaces] ?? []
          if (!from.some((l) => l.app === body.app)) {
            return json({ error: 'the link changed' }, 409)
          }
          state.links[body.replaces] = from.filter((l) => l.app !== body.app)
          state.links[name] = [
            ...(state.links[name] ?? []),
            link(body.app),
          ].sort((a, b) => a.app.localeCompare(b.app))
          if (options.loseMove === body.app && name === 'new') {
            return Promise.reject(new TypeError('network down'))
          }
          return json({
            cross_node: !!options.crossNode,
            mesh_dns: false,
          })
        }
        return json({
          name,
          instance_id: `${name}-1`,
          engine: 'postgres',
          version: '16',
          ...(name === 'new' ? options.target : {}),
        })
      }
      if (sub === '') return json({ name, volumes: [] })
      if (sub === 'compose') {
        return json({ services: [{ name }] })
      }
      if (sub === 'pending-changes') {
        const pending = options.pendingApp === name
        return json({
          pending,
          changes: pending ? [{ kind: 'env', keys: ['DATABASE_URL'] }] : [],
        })
      }
      if (sub === 'status') return json({ conditions: [] })
      if (sub === 'apply-pending') {
        state.writes.push(`apply ${name}`)
        return json({}, 202)
      }
      if (sub === 'restart') {
        state.writes.push(`restart ${name}`)
        state.restarts[name] = (state.restarts[name] ?? 0) + 1
        return json({ name })
      }
      if (sub === 'deploys' && id) {
        const failed = options.failDeploy === name && onNew(name)
        return json({
          id: `d${String(state.restarts[name])}`,
          outcome: failed ? 'unhealthy' : 'healthy',
          outcome_reason: failed ? 'health check failed' : undefined,
        })
      }
      if (sub === 'containers') {
        const n = options.sameContainer ? 0 : state.restarts[name]
        return json([
          { name: `${name}-${String(n)}`, state: 'running', unavailable: [] },
        ])
      }
      return json({ error: `unhandled ${url}` }, 500)
    }),
  )
  return state
}

const never = () => false

async function run(only?: { app: string; envVar: string }[]) {
  const plan = await planDatabaseSwitch('old', 'new', only)
  const progress: SwitchAppResult[][] = []
  const result = await runDatabaseSwitch(
    plan,
    only,
    (apps) => progress.push(apps),
    never,
  )
  return { result, progress }
}

beforeEach(() => {
  vi.stubEnv('VITE_DATABASE_SWITCH_POLL_MS', '1')
  vi.stubEnv('VITE_DATABASE_SWITCH_TIMEOUT_MS', '30')
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

describe('database switch', () => {
  it('moves apps one at a time and goes back exactly those links', async () => {
    const state = stubServer()
    const { result } = await run()
    expect(result.apps.map((a) => a.state)).toEqual(['moved', 'moved'])
    expect(state.writes).toEqual([
      'apply api',
      'move api old>new',
      'restart api',
      'apply web',
      'move web old>new',
      'restart web',
    ])
    expect(result.moved).toEqual([
      { app: 'api', envVar: 'DATABASE_URL' },
      { app: 'web', envVar: 'DATABASE_URL' },
    ])

    state.links.new?.push(link('worker'))
    const back = await planDatabaseSwitch('new', 'old', result.moved)
    expect(back.apps.map((a) => a.app)).toEqual(['api', 'web'])
    await runDatabaseSwitch(back, result.moved, () => undefined, never)
    expect(state.links.new?.map((l) => l.app)).toEqual(['worker'])
  })

  it('puts back the second app when it does not start', async () => {
    const state = stubServer({ failDeploy: 'web' })
    const { result } = await run()
    expect(result.apps[0]?.state).toBe('moved')
    expect(result.apps[1]).toMatchObject({
      state: 'failed',
      undo: 'restored',
      observed: [{ envVar: 'DATABASE_URL', on: 'from' }],
    })
    expect(result.apps[1]?.error?.reason).toBe('deployFailed')
    expect(state.links.old?.map((l) => l.app)).toEqual(['web'])
    expect(result.moved).toEqual([{ app: 'api', envVar: 'DATABASE_URL' }])
  })

  it('does not take a healthy deploy without a new container', async () => {
    stubServer({ sameContainer: true })
    const { result } = await run()
    expect(result.apps[0]?.error?.reason).toBe('timeout')
    expect(result.apps[0]?.undo).toBe('restored')
    expect(result.apps[1]?.state).toBe('notStarted')
  })

  it('leaves a blocked app alone and refuses it when selected', async () => {
    const state = stubServer({ pendingApp: 'api' })
    const { result } = await run()
    expect(result.apps.map((a) => a.state)).toEqual(['blocked', 'moved'])
    expect(state.writes).not.toContain('apply api')
    await expect(
      planDatabaseSwitch('old', 'new', [
        { app: 'api', envVar: 'DATABASE_URL' },
      ]),
    ).rejects.toMatchObject({ reason: 'selectedBlocked' })
  })

  it('changes nothing when the plan changed after the confirm', async () => {
    const state = stubServer()
    const plan = await planDatabaseSwitch('old', 'new')
    state.links.old?.push(link('zed'))
    await expect(
      runDatabaseSwitch(plan, undefined, () => undefined, never),
    ).rejects.toMatchObject({ reason: 'changed' })
    expect(state.writes).toEqual([])
  })

  it('reads the state again after an unanswered link call', async () => {
    const state = stubServer({ loseMove: 'api' })
    const { result } = await run()
    expect(result.apps[0]).toMatchObject({
      state: 'failed',
      undo: 'pendingChange',
      observed: [{ envVar: 'DATABASE_URL', on: 'from' }],
    })
    expect(state.writes).toEqual([
      'apply api',
      'move api old>new',
      'move api new>old',
    ])
    expect(result.moved).toEqual([])
  })

  it('does not call a move that can land after the undo a pending change', async () => {
    vi.stubEnv('VITE_DATABASE_SWITCH_CALL_TIMEOUT_MS', '50')
    const state = stubServer({ lateMove: 'api' })
    const { result } = await run()
    expect(state.aborted).toEqual(['api'])
    expect(result.apps[0]).toMatchObject({
      state: 'failed',
      undo: 'mayChange',
      observed: [{ envVar: 'DATABASE_URL', on: 'from' }],
    })
    expect(state.writes).not.toContain('restart api')
    state.land()
    expect(state.links.new?.map((l) => l.app)).toEqual(['api'])
  })

  it('finishes the current app and starts no other once told to stop', async () => {
    const state = stubServer()
    const plan = await planDatabaseSwitch('old', 'new')
    const result = await runDatabaseSwitch(
      plan,
      undefined,
      () => undefined,
      () => state.writes.includes('move api old>new'),
    )
    expect(result.apps.map((a) => a.state)).toEqual(['moved', 'notStarted'])
    expect(state.writes).toEqual([
      'apply api',
      'move api old>new',
      'restart api',
    ])
  })

  it('gives up when the plan cannot be read again after the confirm', async () => {
    vi.stubEnv('VITE_DATABASE_SWITCH_CALL_TIMEOUT_MS', '50')
    const state = stubServer()
    const plan = await planDatabaseSwitch('old', 'new')
    state.hang = true
    await expect(
      runDatabaseSwitch(plan, undefined, () => undefined, never),
    ).rejects.toThrow('no answer in time')
    expect(state.writes).toEqual([])
  })

  it('says so when the app cannot be put back', async () => {
    stubServer({ loseMove: 'api', loseUndo: true })
    const { result } = await run()
    expect(result.apps[0]).toMatchObject({
      undo: 'stuck',
      observed: [{ envVar: 'DATABASE_URL', on: 'to' }],
    })
  })

  it('puts an app back without a private network between servers', async () => {
    stubServer({ crossNode: true })
    const { result } = await run()
    expect(result.apps[0]?.error?.reason).toBe('noNetwork')
    expect(result.apps[0]?.undo).toBe('pendingChange')
  })

  it.each([
    [{ suspended: true }, 'targetStopped'],
    [{ provision_state: 'pending' }, 'notProvisioned'],
    [{ engine: 'mysql' }, 'engines'],
    [{ instance_id: '' }, 'oldServer'],
  ])('refuses the target %o', async (target, reason) => {
    stubServer({ target })
    await expect(planDatabaseSwitch('old', 'new')).rejects.toMatchObject({
      reason,
    })
  })

  it('finds an app linked but not restarted', async () => {
    const state = stubServer({ pendingApp: 'web' })
    state.links.new = [link('web')]
    await expect(findUnrestarted('new')).resolves.toEqual(['web'])
  })
})
