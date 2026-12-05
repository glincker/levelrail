// Persisted stale-while-revalidate cache: the last known list data paints at
// once on a fresh load and is refetched right away. Loaded lazily by main.tsx.

import { hashKey, type QueryClient, type QueryKey } from '@tanstack/react-query'
import { ApiError } from './apiError'
import {
  getStoredUsername,
  readPersistedUsername,
  subscribeStoredUsername,
} from './authStore'
import { isPersistable, persistableData } from './queryCacheAllow'
import { idbSnapshotStore, type SnapshotStore } from './queryCacheStore'

const FORMAT = 1
// authBoot's stand-in when the server named nobody: too weak to scope records by.
const UNNAMED = 'session'

export interface QueryCacheConfig {
  maxAgeMs: number
  maxBytes: number
  writeDebounceMs: number
}

function envNumber(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

export function queryCacheConfig(
  env: Record<string, unknown> = import.meta.env,
): QueryCacheConfig {
  return {
    maxAgeMs: envNumber(env.VITE_QUERY_CACHE_MAX_AGE_MS, 24 * 60 * 60_000),
    maxBytes: envNumber(env.VITE_QUERY_CACHE_MAX_BYTES, 1_500_000),
    writeDebounceMs: envNumber(env.VITE_QUERY_CACHE_WRITE_DEBOUNCE_MS, 1000),
  }
}

// The hashed entry script changes with every build, so no build-time constant is needed.
export function appBuildId(): string {
  const override: unknown = import.meta.env.VITE_APP_BUILD_ID
  if (typeof override === 'string' && override) return override
  const entry = document.querySelector('script[type="module"][src]')
  return entry?.getAttribute('src') ?? 'dev'
}

interface Entry {
  key: QueryKey
  data: unknown
  updatedAt: number
}

interface Snapshot {
  format: number
  build: string
  user: string
  entries: Entry[]
}

function parseSnapshot(raw: string | null): Snapshot | null {
  if (raw === null) return null
  try {
    const body = JSON.parse(raw) as Partial<Snapshot> | null
    if (body?.format !== FORMAT || !Array.isArray(body.entries)) return null
    if (typeof body.user !== 'string' || typeof body.build !== 'string') {
      return null
    }
    return body as Snapshot
  } catch {
    return null
  }
}

function isEntry(v: unknown): v is Entry {
  const e = v as Partial<Entry> | null
  return Array.isArray(e?.key) && typeof e.updatedAt === 'number'
}

function isDenied(error: unknown): boolean {
  return error instanceof ApiError && [401, 403].includes(error.status)
}

function currentUser(): string | null {
  const name = getStoredUsername()
  return name === UNNAMED ? null : name
}

export interface QueryCachePersister {
  /** Call once the session is settled; restores only for that signed-in user. */
  settle: (session: { signedIn: boolean; demo: boolean }) => Promise<void>
  flush: () => Promise<void>
  stop: () => void
}

interface PersisterOptions {
  queryClient: QueryClient
  store?: SnapshotStore
  buildId?: string
  config?: QueryCacheConfig
  now?: () => number
}

export function createQueryCachePersister({
  queryClient,
  store = idbSnapshotStore,
  buildId = appBuildId(),
  config = queryCacheConfig(),
  now = Date.now,
}: PersisterOptions): QueryCachePersister {
  const entries = new Map<string, Entry>()
  const restored = new Map<string, number>()
  let user: string | null = null
  // Data older than this belongs to whoever was signed in before.
  let since = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  let unsubscribe: (() => void)[] = []
  let queue: Promise<unknown> = Promise.resolve()

  // One operation at a time, so a late write can never land after a wipe.
  function enqueue(op: () => Promise<unknown>): Promise<void> {
    const next = queue.then(op).then(
      () => undefined,
      () => undefined,
    )
    queue = next
    return next
  }

  // Started before the session is settled; nothing is applied until it is.
  const preload: Promise<string | null> = Promise.resolve()
    .then(() => store.read())
    .catch(() => null)
  queue = preload

  function forget(): Promise<void> {
    clearTimeout(timer)
    timer = undefined
    entries.clear()
    restored.clear()
    return enqueue(() => store.clear())
  }

  function collect(): string {
    for (const query of queryClient.getQueryCache().getAll()) {
      const { data, dataUpdatedAt, error } = query.state
      if (!isPersistable(query.queryKey) || data === undefined) continue
      if (dataUpdatedAt < since) continue
      const safe = isDenied(error)
        ? undefined
        : persistableData(query.queryKey, data)
      if (safe === undefined) entries.delete(query.queryHash)
      else {
        entries.set(query.queryHash, {
          key: query.queryKey,
          data: safe,
          updatedAt: dataUpdatedAt,
        })
      }
    }
    const oldest = now() - config.maxAgeMs
    const encoder = new TextEncoder()
    const kept: string[] = []
    let bytes = 0
    const newestFirst = [...entries].sort(
      (a, b) => b[1].updatedAt - a[1].updatedAt,
    )
    for (const [hash, entry] of newestFirst) {
      const json = JSON.stringify(entry)
      const size = encoder.encode(json).length
      if (entry.updatedAt < oldest) entries.delete(hash)
      else if (bytes + size <= config.maxBytes) {
        bytes += size
        kept.push(json)
      }
    }
    const head = JSON.stringify({ format: FORMAT, build: buildId, user })
    return `${head.slice(0, -1)},"entries":[${kept.join(',')}]}`
  }

  function flush(): Promise<void> {
    clearTimeout(timer)
    timer = undefined
    const owner = user
    return enqueue(async () => {
      // Another tab may have signed out or switched since this tab last looked.
      if (!owner || owner !== user || readPersistedUsername() !== owner) return
      await store.write(collect())
    })
  }

  function schedule(): void {
    if (!user || timer !== undefined) return
    timer = setTimeout(() => void flush(), config.writeDebounceMs)
  }

  function watch(): void {
    if (unsubscribe.length > 0) return
    unsubscribe = [
      queryClient.getQueryCache().subscribe((event) => {
        if (event.type !== 'updated') return
        const { query, action } = event
        const key = query.queryKey as QueryKey
        if (!isPersistable(key)) return
        if (action.type === 'success') schedule()
        if (action.type !== 'error' || !isDenied(action.error)) return
        entries.delete(query.queryHash)
        schedule()
        // Access was refused, so the restored copy must leave the screen too.
        if (restored.get(query.queryHash) === query.state.dataUpdatedAt) {
          restored.delete(query.queryHash)
          queueMicrotask(() => {
            void queryClient.resetQueries({
              queryKey: key,
              exact: true,
            })
          })
        }
      }),
      subscribeStoredUsername(() => {
        const next = currentUser()
        if (next === user) return
        user = next
        since = now()
        void forget()
      }),
    ]
  }

  function apply(snapshot: Snapshot): void {
    const oldest = now() - config.maxAgeMs
    for (const entry of snapshot.entries) {
      if (!isEntry(entry) || entry.updatedAt < oldest) continue
      const data = persistableData(entry.key, entry.data)
      if (data === undefined) continue
      const hash = hashKey(entry.key)
      entries.set(hash, { ...entry, data })
      // Anything already in memory (the shell seed, a finished fetch) is fresher.
      if (queryClient.getQueryData(entry.key) !== undefined) continue
      restored.set(hash, entry.updatedAt)
      queryClient.setQueryData(entry.key, data, { updatedAt: entry.updatedAt })
      void queryClient.invalidateQueries({
        queryKey: entry.key,
        exact: true,
        refetchType: 'none',
      })
    }
  }

  return {
    async settle({ signedIn, demo }) {
      if (demo) return forget()
      const name = signedIn ? currentUser() : null
      user = name
      since = 0
      watch()
      if (!name) return forget()
      const snapshot = parseSnapshot(await preload)
      if (user !== name) return
      if (snapshot?.user !== name || snapshot.build !== buildId) {
        await forget()
      } else {
        try {
          apply(snapshot)
        } catch {
          await forget()
        }
      }
      schedule()
    },
    flush,
    stop() {
      clearTimeout(timer)
      timer = undefined
      unsubscribe.forEach((off) => {
        off()
      })
      unsubscribe = []
    },
  }
}

// ref: de842037a58a
