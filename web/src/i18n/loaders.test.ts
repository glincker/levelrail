import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { resetAddonCache } from './addons'
import { LOADER_LANGUAGES, lazyBackend } from './lazyBackend'
import { REGISTERED_LANGUAGES } from './supported'

const folders = readdirSync(join(__dirname, '..', 'locales'))
const files = readdirSync(join(__dirname, 'loaders'))
  .filter((f) => f.endsWith('.ts'))
  .map((f) => f.replace(/\.ts$/, ''))

describe('language loaders', () => {
  it('has a loader for every registered language and registers every locale folder', () => {
    const registered = [...REGISTERED_LANGUAGES].sort()
    expect([...LOADER_LANGUAGES].sort()).toEqual(registered)
    expect([...files].sort()).toEqual(registered)
    expect(folders.filter((f) => !registered.includes(f))).toEqual([])
  })
})

type ReadResult = { err: unknown; data: unknown }

function read(language: string, ns: string) {
  return new Promise<ReadResult>((resolve) => {
    lazyBackend.read(language, ns, (err, data) => resolve({ err, data }))
  })
}

function stubFetch(routes: Record<string, () => Response>) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      calls.push(url)
      const route = routes[url]
      return Promise.resolve(
        route ? route() : new Response('', { status: 404 }),
      )
    }),
  )
  return calls
}

describe('bundled languages', () => {
  it.each(folders)('loads its own file for %s', async (language) => {
    const own = JSON.parse(
      readFileSync(
        join(__dirname, '..', 'locales', language, 'common.json'),
        'utf8',
      ),
    ) as unknown
    expect(await read(language, 'common')).toEqual({ err: null, data: own })
  })

  it('reports a namespace English does not have, other languages fall back', async () => {
    const english = await read('en', 'no-such-namespace')
    expect(String(english.err)).toContain('no-such-namespace')
    expect(await read('de', 'no-such-namespace')).toEqual({
      err: null,
      data: {},
    })
  })
})

const listOf =
  (...ids: string[]) =>
  () =>
    Response.json(ids.map((id) => ({ kind: 'language', id, version: '1.0.0' })))

describe('add-on language fallback', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    resetAddonCache()
  })

  it('loads a namespace from the API when the add-on is installed', async () => {
    const calls = stubFetch({
      '/api/v1/addons': listOf('lang-it'),
      '/api/v1/addons/lang/it/common.json': () => Response.json({ hi: 'ciao' }),
    })
    const out = await read('it', 'common')
    expect(out).toEqual({ err: null, data: { hi: 'ciao' } })
    expect(calls).toContain('/api/v1/addons/lang/it/common.json')
  })

  it('caches the add-ons list for the session', async () => {
    const calls = stubFetch({
      '/api/v1/addons': listOf('lang-it'),
      '/api/v1/addons/lang/it/common.json': () => Response.json({}),
    })
    await read('it', 'common')
    await read('it', 'common')
    expect(calls.filter((c) => c === '/api/v1/addons')).toHaveLength(1)
  })

  it('does not fetch a pack when the locale is not installed', async () => {
    const calls = stubFetch({ '/api/v1/addons': listOf('lang-de') })
    const out = await read('it', 'common')
    expect(out).toEqual({ err: null, data: {} })
    expect(calls).toEqual(['/api/v1/addons'])
  })

  it('falls back silently when add-ons are disabled (404)', async () => {
    stubFetch({})
    expect(await read('it', 'common')).toEqual({ err: null, data: {} })
  })

  it('falls back silently when the list request fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('offline'))),
    )
    expect(await read('it', 'common')).toEqual({ err: null, data: {} })
  })

  it('falls back silently when the pack file is missing', async () => {
    stubFetch({ '/api/v1/addons': listOf('lang-it') })
    expect(await read('it', 'common')).toEqual({ err: null, data: {} })
  })

  it('never asks the API for a bundled language', async () => {
    const calls = stubFetch({})
    const out = await read('de', 'common')
    expect(out.err).toBeNull()
    expect(calls).toEqual([])
  })
})
