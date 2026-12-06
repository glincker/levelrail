import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { ApiError } from './apiError'
import { clearStoredUsername, setStoredUsername } from './authStore'
import {
  createQueryCachePersister,
  type QueryCachePersister,
} from './queryCache'
import { isPersistable, persistableData } from './queryCacheAllow'
import type { SnapshotStore } from './queryCacheStore'

const NOW = 1_000_000_000
const CONFIG = { maxAgeMs: 60_000, maxBytes: 100_000, writeDebounceMs: 5 }
const PROJECTS = ['projects', 'list'] as const
const signedIn = { signedIn: true, demo: false }

function memoryStore(initial: string | null = null) {
  const box = { value: initial }
  const store: SnapshotStore = {
    read: () => Promise.resolve(box.value),
    write: (v) => {
      box.value = v
      return Promise.resolve()
    },
    clear: () => {
      box.value = null
      return Promise.resolve()
    },
  }
  return { box, store }
}

function snapshot(user: string, updatedAt = NOW - 1000, build = 'b1') {
  return JSON.stringify({
    format: 1,
    build,
    user,
    entries: [{ key: PROJECTS, data: [{ id: 'p1', name: 'one' }], updatedAt }],
  })
}

let live: QueryCachePersister[] = []

function make(store: SnapshotStore, config = CONFIG) {
  const queryClient = new QueryClient()
  const cache = createQueryCachePersister({
    queryClient,
    store,
    config,
    buildId: 'b1',
    now: () => NOW,
  })
  live.push(cache)
  return { queryClient, cache }
}

beforeEach(() => {
  setStoredUsername('ana')
})

afterEach(() => {
  live.forEach((c) => {
    c.stop()
  })
  live = []
  clearStoredUsername()
})

describe('query cache allowlist', () => {
  it('rejects sensitive and unlisted keys', () => {
    for (const key of [
      ['tokens', 'list'],
      ['session', 'current'],
      ['apps', 'detail', 'web'],
      ['apps', 'detail', 'web', 'deploy-attempts'],
      ['apps', 'panel', 8, 'typed search', '', ''],
      ['users', 'list'],
      ['sign-in', 'requests'],
      ['teams', 't1', 'members'],
    ]) {
      expect(isPersistable(key)).toBe(false)
    }
    expect(isPersistable(['apps', 'summary', '', ''])).toBe(true)
  })

  it('strips env values and free text from app rows', () => {
    const safe = persistableData(
      ['apps', 'sample', '', ''],
      [
        {
          name: 'web',
          env: { KEY: 'v' },
          preview_env_overrides: { KEY: 'v' },
          log_drain: { target: 'u' },
          hooks: { pre_deploy: 'cmd' },
          command: ['x'],
          status: { label: 'Failed', variant: 'destructive', message: 'log' },
        },
      ],
    )
    expect(safe).toEqual([
      { name: 'web', status: { label: 'Failed', variant: 'destructive' } },
    ])
  })

  it('skips boards whose widgets carry a query or url', () => {
    const key = ['custom-dashboards', 'list']
    const board = (widget: object) => [{ id: 'd', doc: { widgets: [widget] } }]
    expect(persistableData(key, board({ id: 'w' }))).toBeDefined()
    expect(persistableData(key, board({ id: 'w', url: 'u' }))).toBeUndefined()
  })
})

describe('query cache persister', () => {
  it('restores for the same user as stale, keeping the original time', async () => {
    const { queryClient, cache } = make(memoryStore(snapshot('ana')).store)
    await cache.settle(signedIn)
    const state = queryClient.getQueryState(PROJECTS)
    expect(state?.data).toEqual([{ id: 'p1', name: 'one' }])
    expect(state?.dataUpdatedAt).toBe(NOW - 1000)
    expect(state?.isInvalidated).toBe(true)
  })

  it('never overwrites data already in memory', async () => {
    const { queryClient, cache } = make(memoryStore(snapshot('ana')).store)
    queryClient.setQueryData(PROJECTS, [])
    await cache.settle(signedIn)
    expect(queryClient.getQueryData(PROJECTS)).toEqual([])
  })

  it.each([
    ['another user', snapshot('bob')],
    ['another build', snapshot('ana', NOW - 1000, 'b0')],
    ['an expired entry', snapshot('ana', NOW - 120_000)],
    ['a corrupt record', '{not json'],
    ['a wrong shape', '{"format":1,"entries":5}'],
  ])('restores nothing from %s', async (_name, raw) => {
    const { queryClient, cache } = make(memoryStore(raw).store)
    await cache.settle(signedIn)
    expect(queryClient.getQueryData(PROJECTS)).toBeUndefined()
  })

  it('writes only allowed data under the signed-in user', async () => {
    const { box, store } = memoryStore()
    const { queryClient, cache } = make(store)
    await cache.settle(signedIn)
    queryClient.setQueryData(PROJECTS, [{ id: 'p', name: 'n' }], {
      updatedAt: NOW,
    })
    queryClient.setQueryData(['tokens', 'list'], [{ id: 'hidden' }])
    await cache.flush()
    expect(box.value).toContain('"user":"ana"')
    expect(box.value).toContain('"projects"')
    expect(box.value).not.toContain('hidden')
  })

  it('stays within the byte limit', async () => {
    const { box, store } = memoryStore()
    const { queryClient, cache } = make(store, { ...CONFIG, maxBytes: 10 })
    await cache.settle(signedIn)
    queryClient.setQueryData(PROJECTS, [{ id: 'p' }], { updatedAt: NOW })
    await cache.flush()
    expect(box.value).toContain('"entries":[]')
  })

  it('wipes on sign-out and keeps the old data out of the next user', async () => {
    const { box, store } = memoryStore(snapshot('ana'))
    const { cache } = make(store)
    await cache.settle(signedIn)
    clearStoredUsername()
    await cache.flush()
    expect(box.value).toBeNull()
    setStoredUsername('bob')
    await cache.flush()
    expect(box.value).toContain('"entries":[]')
  })

  it.each([
    ['demo mode', { signedIn: true, demo: true }],
    ['a signed-out boot', { signedIn: false, demo: false }],
  ])('wipes and does not restore in %s', async (_name, session) => {
    const { box, store } = memoryStore(snapshot('ana'))
    const { queryClient, cache } = make(store)
    await cache.settle(session)
    queryClient.setQueryData(PROJECTS, [], { updatedAt: NOW })
    await cache.flush()
    expect(box.value).toBeNull()
    expect(queryClient.getQueryData(PROJECTS)).toEqual([])
  })

  it('drops restored data once access is refused', async () => {
    const { queryClient, cache } = make(memoryStore(snapshot('ana')).store)
    await cache.settle(signedIn)
    const observer = new QueryObserver(queryClient, {
      queryKey: PROJECTS,
      queryFn: () => Promise.reject(new ApiError(403, 'no')),
      retry: false,
    })
    const off = observer.subscribe(() => undefined)
    await expect.poll(() => queryClient.getQueryData(PROJECTS)).toBeUndefined()
    off()
  })

  it('stays silent when the store fails', async () => {
    const fail = () => Promise.reject(new Error('blocked'))
    const { cache } = make({ read: fail, write: fail, clear: fail })
    await expect(cache.settle(signedIn)).resolves.toBeUndefined()
    await expect(cache.flush()).resolves.toBeUndefined()
  })
})
