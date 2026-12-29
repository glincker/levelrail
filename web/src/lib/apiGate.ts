// Holds non-essential GETs until first paint so the calls a page needs are
// not queued behind badges, feeds and polls it does not.

const DEFAULT_BUDGET = 14
const DEFAULT_MAX_WAIT_MS = 1500
const DEFAULT_STAGGER_MS = 40
const DEFAULT_CONCURRENCY = 4
const SAMPLE_LIMIT_MAX = 20
// A rate limited read is sent again this many times, never waiting longer than the cap.
const DEFAULT_RATE_LIMIT_RETRIES = 2
const DEFAULT_RATE_LIMIT_MAX_WAIT_MS = 10_000
const DEFAULT_RETRY_AFTER_MS = 1000

function envNumber(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

/** Most /api/v1 calls the home may issue before first paint; VITE_API_FIRST_PAINT_BUDGET overrides. */
export const API_FIRST_PAINT_BUDGET = envNumber(
  import.meta.env.VITE_API_FIRST_PAINT_BUDGET,
  DEFAULT_BUDGET,
)

// Calls the shell and every root loader await, on any route.
const SHELL_CRITICAL = [
  /^\/api\/v1\/(shell|session|me|brand|demo|dev-mode|local-mode)(\/|$)/,
  /^\/api\/v1\/auth\/(session|me)(\/|$)/,
  /^\/api\/v1\/me\/preferences\/appearance$/,
]

const HOME_CRITICAL = [
  /^\/api\/v1\/(setup\/guide|dashboards|apps-summary)(\/|$)/,
]

type CriticalCheck = (u: URL) => boolean

function homeCritical(u: URL): boolean {
  if (HOME_CRITICAL.some((re) => re.test(u.pathname))) return true
  if (u.pathname === '/api/v1/apps') {
    const limit = Number(u.searchParams.get('limit'))
    return limit > 0 && limit <= SAMPLE_LIMIT_MAX
  }
  return false
}

function under(prefix: string): CriticalCheck {
  return (u) => u.pathname === prefix || u.pathname.startsWith(prefix + '/')
}

// Engaged only where every loader awaited call was checked against the list;
// a loader awaiting a held call would wait out the max hold instead.
const APP_TAB_GATED = /^\/apps\/([^/]+)(?:\/(overview|deploys|logs))?\/?$/

/** The page's own critical check, or null when the gate stays off for it. */
export function routeCriticalCheck(pathname: string): CriticalCheck | null {
  if (pathname === '/') return homeCritical
  if (pathname === '/apps' || pathname === '/apps/') {
    return (u) =>
      u.pathname === '/api/v1/apps-summary' ||
      under('/api/v1/apps')(u) ||
      under('/api/v1/static-sites')(u)
  }
  const tab = APP_TAB_GATED.exec(pathname)
  if (tab && tab[1] !== 'new') {
    return under('/api/v1/apps/' + tab[1])
  }
  if (pathname === '/databases' || pathname === '/databases/') {
    return under('/api/v1/databases')
  }
  if (pathname === '/nodes' || pathname === '/nodes/') {
    return under('/api/v1/nodes')
  }
  return null
}

/** True when the page at pathname (the home by default) needs this call for its first paint. */
export function isCriticalApiCall(
  url: string,
  pathname: unknown = '/',
): boolean {
  const u = new URL(url, 'http://local')
  if (!u.pathname.startsWith('/api/v1/')) return true
  if (SHELL_CRITICAL.some((re) => re.test(u.pathname))) return true
  const page = routeCriticalCheck(typeof pathname === 'string' ? pathname : '/')
  return page ? page(u) : true
}

function pause(ms: number, signal?: AbortSignal | null): Promise<void> {
  return new Promise((resolve) => {
    const done = () => {
      clearTimeout(timer)
      signal?.removeEventListener('abort', done)
      resolve()
    }
    const timer = setTimeout(done, ms)
    signal?.addEventListener('abort', done)
  })
}

/** Sends a read again after a 429 once Retry-After has passed. A longer wait is left to the caller. */
function retryRateLimited(
  base: typeof fetch,
  input: Parameters<typeof fetch>[0],
  init: RequestInit | undefined,
  retries: number,
  maxWaitMs: number,
): Promise<Response> {
  const signal =
    init?.signal ?? (input instanceof Request ? input.signal : undefined)
  const check = async (res: Response, left: number): Promise<Response> => {
    if (res.status !== 429 || left <= 0 || signal?.aborted) return res
    const secs = Number(res.headers.get('Retry-After'))
    const wait = secs > 0 ? secs * 1000 : DEFAULT_RETRY_AFTER_MS
    if (wait > maxWaitMs) return res
    await pause(wait, signal)
    if (signal?.aborted) return res
    return check(await base(input, init), left - 1)
  }
  // The first send stays synchronous so callers keep their request order.
  return base(input, init).then((res) => check(res, retries))
}

export interface ApiGate {
  fetch: typeof fetch
  firstPaint: () => void
  issuedBeforeFirstPaint: () => number
}

interface GateOptions {
  base: typeof fetch
  budgetMaxWaitMs?: number
  staggerMs?: number
  concurrency?: number
  engaged?: boolean
  pathname?: string
  rateLimitRetries?: number
  rateLimitMaxWaitMs?: number
}

export function createApiGate(opts: GateOptions): ApiGate {
  const maxWait = opts.budgetMaxWaitMs ?? DEFAULT_MAX_WAIT_MS
  const pathname = opts.pathname ?? '/'
  const stagger = opts.staggerMs ?? DEFAULT_STAGGER_MS
  const concurrency = opts.concurrency ?? DEFAULT_CONCURRENCY
  const retries = opts.rateLimitRetries ?? DEFAULT_RATE_LIMIT_RETRIES
  const retryMaxWait = opts.rateLimitMaxWaitMs ?? DEFAULT_RATE_LIMIT_MAX_WAIT_MS
  const read: typeof fetch = (input, init) =>
    retryRateLimited(opts.base, input, init, retries, retryMaxWait)
  let open = opts.engaged === false
  let painted = open
  let issued = 0
  let active = 0
  const queue: (() => void)[] = []

  const pump = () => {
    if (!open) return
    while (active < concurrency && queue.length > 0) {
      active++
      queue.shift()?.()
    }
  }
  const openGate = () => {
    if (open) return
    open = true
    clearTimeout(timer)
    pump()
  }
  const timer = open ? undefined : setTimeout(openGate, maxWait)

  const gated: typeof fetch = (input, init) => {
    const url =
      typeof input === 'string'
        ? input
        : input instanceof URL
          ? input.href
          : input.url
    const method = (
      init?.method ?? (input instanceof Request ? input.method : 'GET')
    ).toUpperCase()
    const isApi = url.includes('/api/v1/')
    if (isApi && !painted) issued++
    if (!isApi || method !== 'GET') return opts.base(input, init)
    if (open || isCriticalApiCall(url, pathname)) return read(input, init)
    return new Promise<Response>((resolve, reject) => {
      queue.push(() => {
        // Deferred means non-essential: it also yields to the page's own calls on the wire.
        read(input, { priority: 'low', ...init })
          .then(resolve, reject)
          .finally(() => {
            active--
            setTimeout(pump, stagger)
          })
      })
    })
  }

  return {
    fetch: gated,
    firstPaint: () => {
      painted = true
      const idle: (cb: () => void) => void =
        typeof requestIdleCallback === 'function'
          ? (cb) => requestIdleCallback(cb)
          : (cb) => setTimeout(cb, stagger)
      idle(openGate)
    },
    issuedBeforeFirstPaint: () => issued,
  }
}

let installed: ApiGate | null = null

/** Wraps window.fetch once; engages only on a page with a checked critical list. */
export function installApiGate(): ApiGate {
  if (installed) return installed
  const gate = createApiGate({
    base: window.fetch.bind(window),
    budgetMaxWaitMs: envNumber(
      import.meta.env.VITE_API_GATE_MAX_WAIT_MS,
      DEFAULT_MAX_WAIT_MS,
    ),
    concurrency: envNumber(
      import.meta.env.VITE_API_DEFER_CONCURRENCY,
      DEFAULT_CONCURRENCY,
    ),
    rateLimitRetries: envNumber(
      import.meta.env.VITE_API_RATE_LIMIT_RETRIES,
      DEFAULT_RATE_LIMIT_RETRIES,
    ),
    rateLimitMaxWaitMs: envNumber(
      import.meta.env.VITE_API_RATE_LIMIT_MAX_WAIT_MS,
      DEFAULT_RATE_LIMIT_MAX_WAIT_MS,
    ),
    engaged: routeCriticalCheck(window.location.pathname) !== null,
    pathname: window.location.pathname,
  })
  window.fetch = gate.fetch
  installed = gate
  return gate
}
