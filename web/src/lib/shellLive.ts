// GET /api/v1/shell/live (internal/api/shell_live.go) answers the background
// GETs every page sends after first paint in one round trip. This wraps
// fetch so those exact calls are served from it, leaving queryFns, keys and
// the persisted cache untouched; anything else passes through.

const BUNDLE_URL = '/api/v1/shell/live'
const DEFAULT_TIMEOUT_MS = 4000
const DEFAULT_WINDOW_MS = 10_000

// Mirrors shellLivePaths on the server; a call outside it is never held.
export const SHELL_LIVE_PATHS: ReadonlySet<string> = new Set([
  '/api/v1/announcements/banner',
  '/api/v1/apps?status=failing&limit=100',
  '/api/v1/attention/feed',
  '/api/v1/auth/2fa',
  '/api/v1/auth/device/activity',
  '/api/v1/auth/device/requests',
  '/api/v1/auth/my-credentials',
  '/api/v1/auth/passkeys',
  '/api/v1/certificates',
  '/api/v1/changelog',
  '/api/v1/deploy-approvals?status=pending',
  '/api/v1/deploys/failed?since=24h',
  '/api/v1/docker/health',
  '/api/v1/domains',
  '/api/v1/inbox/state',
  '/api/v1/inbox/unread-count',
  '/api/v1/inbox?limit=50',
  '/api/v1/me/onboarding',
  '/api/v1/me/preferences/layout',
  '/api/v1/me/preferences/ui-mode',
  '/api/v1/nodes',
  '/api/v1/scheduled-maintenance?current=true',
  '/api/v1/security/emergency-lock',
  '/api/v1/settings/runtime?keys=build.max_parallel,containers.log_max_files,containers.log_max_size_mb,footprint.gc_percent,footprint.memlimit_percent,ui.mode',
  '/api/v1/settings/vacation-freeze',
  '/api/v1/silences',
  '/api/v1/system/doctor',
  '/api/v1/updates',
  '/api/v1/updates/self-upgrade/attempts',
  '/api/v1/updates/self-upgrade/status',
  '/api/v1/users',
])

// A caller that reads only the shell's slice wraps its fetch in asSlim; the
// bundle's slim body for these paths is never handed to any other caller.
const SLIM_PATHS: ReadonlySet<string> = new Set([
  '/api/v1/apps?status=failing&limit=100',
  '/api/v1/system/doctor',
])
let slimNext = false

/** Runs one fetch call as a slim reader; the flag lives only for that sync call. */
export function asSlim<T>(call: () => T): T {
  slimNext = true
  try {
    return call()
  } finally {
    slimNext = false
  }
}

export interface LiveEntry {
  status: number
  body: unknown
  total_count?: string
}

export interface LiveBundle {
  entries?: Record<string, LiveEntry>
}

interface Options {
  base: typeof fetch
  timeoutMs?: number
  windowMs?: number
  online?: () => boolean
  now?: () => number
}

export interface ShellLive {
  fetch: typeof fetch
  reset: () => void
}

export function envNumber(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

// Same-origin relative form, or null for a URL this never serves.
export function localPath(input: RequestInfo | URL): string | null {
  if (typeof input !== 'string' && !(input instanceof URL)) return null
  const raw = typeof input === 'string' ? input : input.href
  if (raw.startsWith('/')) return raw
  try {
    const u = new URL(raw)
    if (typeof location === 'undefined' || u.origin !== location.origin)
      return null
    return u.pathname + u.search
  } catch {
    return null
  }
}

export function entryResponse(e: LiveEntry): Response {
  const headers = new Headers({ 'Content-Type': 'application/json' })
  if (e.total_count) headers.set('X-Total-Count', e.total_count)
  return new Response(JSON.stringify(e.body), { status: e.status, headers })
}

export function createShellLive(opts: Options): ShellLive {
  const timeoutMs = opts.timeoutMs ?? DEFAULT_TIMEOUT_MS
  const windowMs = opts.windowMs ?? DEFAULT_WINDOW_MS
  const online = opts.online ?? (() => navigator.onLine !== false)
  const now = opts.now ?? Date.now
  // One bundle per page load; polls after it go to their own endpoints.
  let started = false
  let generation = 0
  let entries: Map<string, LiveEntry> | null = null
  let expiresAt = 0
  let pending: Promise<void> | null = null

  const load = (gen: number): Promise<void> =>
    opts
      .base(BUNDLE_URL, {
        credentials: 'same-origin',
        priority: 'low',
        signal: AbortSignal.timeout(timeoutMs),
      })
      .then(async (res) => {
        if (!res.ok || gen !== generation) return
        const body = (await res.json()) as LiveBundle
        if (gen !== generation) return
        entries = new Map(Object.entries(body.entries ?? {}))
        expiresAt = now() + windowMs
      })
      .catch(() => undefined)
      .finally(() => {
        if (gen === generation) pending = null
      })

  const take = (path: string): LiveEntry | undefined => {
    if (!entries || now() > expiresAt) {
      entries = null
      return undefined
    }
    const e = entries.get(path)
    entries.delete(path)
    return e
  }

  const reset = () => {
    generation++
    entries = null
    pending = null
  }

  const wrapped: typeof fetch = async (input, init) => {
    const slim = slimNext
    slimNext = false
    const method = (
      init?.method ?? (input instanceof Request ? input.method : 'GET')
    ).toUpperCase()
    if (method !== 'GET' && method !== 'HEAD') {
      // A write may change any entry, so nothing read before it is served after.
      reset()
      return opts.base(input, init)
    }
    const path = method === 'GET' ? localPath(input) : null
    if (!path || !SHELL_LIVE_PATHS.has(path) || !online()) {
      return opts.base(input, init)
    }
    if (SLIM_PATHS.has(path) && !slim) {
      return opts.base(input, init)
    }
    if (!started) {
      started = true
      pending = load(generation)
    }
    if (pending) {
      const gen = generation
      await pending
      if (gen !== generation || init?.signal?.aborted)
        return opts.base(input, init)
    }
    const hit = take(path)
    return hit ? entryResponse(hit) : opts.base(input, init)
  }

  return { fetch: wrapped, reset }
}

let installed: ShellLive | null = null

/** Wraps window.fetch once, outside the first paint gate. */
export function installShellLive(): ShellLive {
  if (installed) return installed
  installed = createShellLive({
    base: window.fetch.bind(window),
    timeoutMs: envNumber(
      import.meta.env.VITE_SHELL_LIVE_TIMEOUT_MS,
      DEFAULT_TIMEOUT_MS,
    ),
    windowMs: envNumber(
      import.meta.env.VITE_SHELL_LIVE_WINDOW_MS,
      DEFAULT_WINDOW_MS,
    ),
  })
  window.fetch = installed.fetch
  return installed
}

/** Drops every held entry; called when the session ends or changes. */
export function resetShellLive(): void {
  installed?.reset()
}

// ref: bbc03a1106d0
