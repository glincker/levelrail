// Holds non-essential GETs on the home route until first paint so the calls
// the home needs are not queued behind badges, feeds and polls it does not.

const DEFAULT_BUDGET = 14
const DEFAULT_MAX_WAIT_MS = 1500
const DEFAULT_STAGGER_MS = 40
const DEFAULT_CONCURRENCY = 4
const SAMPLE_LIMIT_MAX = 20

function envNumber(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

/** Most /api/v1 calls the home may issue before first paint; VITE_API_FIRST_PAINT_BUDGET overrides. */
export const API_FIRST_PAINT_BUDGET = envNumber(
  import.meta.env.VITE_API_FIRST_PAINT_BUDGET,
  DEFAULT_BUDGET,
)

const CRITICAL = [
  /^\/api\/v1\/(shell|session|me|brand|demo|dev-mode|local-mode|setup\/guide|dashboards|apps-summary)(\/|$)/,
  /^\/api\/v1\/auth\/(session|me)(\/|$)/,
  /^\/api\/v1\/me\/preferences\/appearance$/,
]

/** True when the home needs this call for its first paint. */
export function isCriticalApiCall(url: string): boolean {
  const u = new URL(url, 'http://local')
  if (!u.pathname.startsWith('/api/v1/')) return true
  if (CRITICAL.some((re) => re.test(u.pathname))) return true
  if (u.pathname === '/api/v1/apps') {
    const limit = Number(u.searchParams.get('limit'))
    return limit > 0 && limit <= SAMPLE_LIMIT_MAX
  }
  return false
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
}

export function createApiGate(opts: GateOptions): ApiGate {
  const maxWait = opts.budgetMaxWaitMs ?? DEFAULT_MAX_WAIT_MS
  const stagger = opts.staggerMs ?? DEFAULT_STAGGER_MS
  const concurrency = opts.concurrency ?? DEFAULT_CONCURRENCY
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
    if (!isApi || method !== 'GET' || open || isCriticalApiCall(url)) {
      return opts.base(input, init)
    }
    return new Promise<Response>((resolve, reject) => {
      queue.push(() => {
        opts
          .base(input, init)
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

/** Wraps window.fetch once; only engages when the page opens on the home route. */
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
    engaged: window.location.pathname === '/',
  })
  window.fetch = gate.fetch
  installed = gate
  return gate
}
