import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setStoredUsername } from './authStore'
import { replaceLogin, scanLoginUses } from './registryLoginReplace'
import { setTeamScope } from './teamScope'

const from = { id: 'old', name: 'ghcr-old' }
const to = { id: 'new', name: 'ghcr-new', registry_host: 'ghcr.io' }

interface FakeOptions {
  refuse?: string
  testStatus?: number
  usageFailsAfter?: number
  mirror?: string
  tagsStatus?: number
  image?: string
}

function fakeRegistry(opts: FakeOptions = {}) {
  const logins: Record<string, string> = {
    api: from.name,
    web: from.name,
    worker: from.name,
  }
  const puts: unknown[] = []
  let deleted = false
  let usageReads = 0
  const tagChecks: string[] = []
  const json = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }))
  const fetch = (url: string, init: RequestInit = {}) => {
    const method = init.method ?? 'GET'
    if (url.endsWith('/usage')) {
      usageReads += 1
      if (usageReads > (opts.usageFailsAfter ?? Infinity)) {
        return json({ error: 'down' }, 500)
      }
      const using = Object.keys(logins).filter((a) => logins[a] === from.name)
      return json({ services: using })
    }
    if (url.startsWith('/api/v1/settings/runtime')) {
      return json({
        settings: [
          { key: 'registry.mirror_credential', value: opts.mirror ?? '' },
        ],
      })
    }
    if (url === '/api/v1/users') {
      return json([{ email: 'dana', abilities: ['root'] }])
    }
    if (url.includes('/tags?repository=')) {
      tagChecks.push(url)
      return opts.tagsStatus
        ? json({ error: 'no access' }, opts.tagsStatus)
        : json({ tags: ['1'] })
    }
    if (url.endsWith('/test')) {
      return opts.testStatus
        ? json({ error: 'rejected' }, opts.testStatus)
        : Promise.resolve(new Response(null, { status: 204 }))
    }
    if (method === 'DELETE') {
      deleted = true
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    const app = url.slice('/api/v1/apps/'.length)
    if (method === 'PUT') {
      const body = JSON.parse(init.body as string) as {
        registry_credential: string
      }
      puts.push(body)
      if (opts.refuse === app) return json({ error: 'refused' }, 400)
      logins[app] = body.registry_credential
    }
    return json({
      name: app,
      image: opts.image ?? `ghcr.io/acme/${app}:1`,
      registry_credential: logins[app],
    })
  }
  return { fetch, logins, puts, tagChecks, deleted: () => deleted }
}

beforeEach(() => {
  setStoredUsername('dana')
})

afterEach(() => {
  setTeamScope({ team: '', project: '' })
  vi.unstubAllGlobals()
})

async function run(api: ReturnType<typeof fakeRegistry>, seesAll = true) {
  vi.stubGlobal('fetch', api.fetch)
  const scan = await scanLoginUses(from, seesAll)
  return replaceLogin(
    from,
    to,
    scan.apps,
    () => undefined,
    seesAll,
    () => true,
  )
}

describe('replaceLogin', () => {
  it('moves three apps with only the name and login, then deletes', async () => {
    const api = fakeRegistry()
    const out = await run(api)

    expect(out).toMatchObject({ credential: { state: 'deleted' } })
    expect(api.puts).toEqual(
      ['api', 'web', 'worker'].map((name) => ({
        name,
        registry_credential: 'ghcr-new',
      })),
    )
  })

  it('keeps the old login when one app is refused', async () => {
    const api = fakeRegistry({ refuse: 'web' })
    const out = await run(api)

    expect(out).toMatchObject({ credential: { state: 'kept' } })
    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.results.map((r) => r.state)).toEqual([
      'moved',
      'failed',
      'moved',
    ])
    expect(api.deleted()).toBe(false)
  })

  it('moves nothing when the new login fails its test', async () => {
    const api = fakeRegistry({ testStatus: 502 })
    const out = await run(api)

    expect(out).toMatchObject({ kind: 'test_failed', unclear: false })
    expect(api.puts).toEqual([])
    expect(api.deleted()).toBe(false)
  })

  it('skips an app that was changed in the meantime', async () => {
    const api = fakeRegistry()
    vi.stubGlobal('fetch', api.fetch)
    const scan = await scanLoginUses(from, true)
    api.logins.web = 'other'
    const out = await replaceLogin(
      from,
      to,
      scan.apps,
      () => undefined,
      true,
      () => true,
    )

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.results[1]?.state).toBe('skipped')
    expect(api.logins.web).toBe('other')
  })

  it('does not delete when the usage cannot be read again', async () => {
    const api = fakeRegistry({ usageFailsAfter: 1 })
    const out = await run(api)

    expect(out).toMatchObject({ credential: { state: 'kept' } })
    expect(api.deleted()).toBe(false)
  })

  it('keeps the login the image mirror names', async () => {
    const api = fakeRegistry({ mirror: 'ghcr-old' })
    const out = await run(api)

    expect(out).toMatchObject({ credential: { state: 'kept' } })
    expect(api.deleted()).toBe(false)
  })

  it('never deletes for a caller who may not see everything', async () => {
    const api = fakeRegistry()
    await run(api, false)
    setTeamScope({ team: '', project: 'p1' })
    await run(api)

    expect(api.deleted()).toBe(false)
  })

  it.each(['old', ' old ', ' ghcr-old '])(
    'keeps the login the mirror names as %j',
    async (mirror) => {
      const api = fakeRegistry({ mirror })
      await run(api)

      expect(api.deleted()).toBe(false)
    },
  )

  it('leaves an app on the old login when the new one cannot read its image', async () => {
    const api = fakeRegistry({ tagsStatus: 502 })
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.results[0]).toMatchObject({
      state: 'failed',
      message: 'no access',
    })
    expect(api.tagChecks[0]).toContain('new/tags?repository=acme%2Fapi')
    expect(api.puts).toEqual([])
    expect(api.deleted()).toBe(false)
  })

  it('moves but does not delete when an image cannot be checked', async () => {
    const api = fakeRegistry({ image: 'quay.io/acme/api:1' })
    const out = await run(api)

    if (out.kind !== 'moved') throw new Error('expected a move')
    expect(out.results[0]).toMatchObject({ state: 'moved', unverified: true })
    expect(api.tagChecks).toEqual([])
    expect(api.deleted()).toBe(false)
  })

  it.each([
    ['after the first app', 1],
    ['after the last app', 3],
  ])('stops %s without deleting', async (_when, leaveAfter) => {
    const api = fakeRegistry()
    vi.stubGlobal('fetch', api.fetch)
    const scan = await scanLoginUses(from, true)
    const out = await replaceLogin(
      from,
      to,
      scan.apps,
      () => undefined,
      true,
      () => api.puts.length < leaveAfter,
    )

    expect(out).toEqual({ kind: 'stopped' })
    expect(api.puts).toHaveLength(leaveAfter)
    expect(api.deleted()).toBe(false)
  })
})
