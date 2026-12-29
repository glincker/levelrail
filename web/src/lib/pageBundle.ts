// GET /api/v1/apps/{name}/bundle and /api/v1/home/bundle (internal/api/page_bundle.go)
// answer a page's own reads in one round trip. Like shellLive, this wraps fetch
// so those exact URLs are served from the bundle; keys, queryFns and the
// persisted cache are untouched, and anything else passes through.

import {
  entryResponse,
  envNumber,
  localPath,
  type LiveBundle,
  type LiveEntry,
} from './shellLive'

const DEFAULT_TIMEOUT_MS = 4000
const DEFAULT_WINDOW_MS = 10_000

// Mirrors appBundleTemplates on the server; a test keeps the two equal.
export const APP_BUNDLE_TEMPLATES: readonly string[] = [
  '/api/v1/apps/{name}',
  '/api/v1/apps/{name}/alerts',
  '/api/v1/apps/{name}/analysis/reports?limit=20',
  '/api/v1/apps/{name}/cache',
  '/api/v1/apps/{name}/deploy-attempts',
  '/api/v1/apps/{name}/deploys',
  '/api/v1/apps/{name}/edge',
  '/api/v1/apps/{name}/failure-context',
  '/api/v1/apps/{name}/git-source',
  '/api/v1/apps/{name}/health-explain',
  '/api/v1/apps/{name}/health-score',
  '/api/v1/apps/{name}/jobs',
  '/api/v1/apps/{name}/labels',
  '/api/v1/apps/{name}/maintenance',
  '/api/v1/apps/{name}/network',
  '/api/v1/apps/{name}/notes',
  '/api/v1/apps/{name}/pending-changes',
  '/api/v1/apps/{name}/preview',
  '/api/v1/apps/{name}/preview/history',
  '/api/v1/apps/{name}/previews',
  '/api/v1/apps/{name}/publish-lock',
  '/api/v1/apps/{name}/releases',
  '/api/v1/apps/{name}/resource-recommendation',
  '/api/v1/apps/{name}/rollback-targets',
  '/api/v1/apps/{name}/secret-leaks',
  '/api/v1/apps/{name}/sleep',
  '/api/v1/apps/{name}/sleep/history?since=30d&limit=100',
  '/api/v1/apps/{name}/status',
  '/api/v1/apps/{name}/template-upgrade',
  '/api/v1/apps/{name}/timeline?limit=8',
  '/api/v1/apps/{name}/urls',
  '/api/v1/apps/{name}/visitors?window=24h',
  '/api/v1/apps/{name}/vitals',
  '/api/v1/audit-log?limit=50&path_under=%2Fapi%2Fv1%2Fapps%2F{name}',
  '/api/v1/backups/coverage',
  '/api/v1/builds/queue',
  '/api/v1/deploy-approvals?status=pending&service={name}',
  '/api/v1/deployments?app={name}&limit=3',
  '/api/v1/diagnose/app/{name}',
  '/api/v1/go-live/status',
  '/api/v1/me/preferences/ui-mode',
  '/api/v1/me/preferences/layout',
  '/api/v1/organizations',
  '/api/v1/plugin-panels?slot=app-detail',
  '/api/v1/settings/ingress/https',
  '/api/v1/settings/runtime?keys=build.max_parallel,containers.log_max_files,containers.log_max_size_mb,footprint.gc_percent,footprint.memlimit_percent,ui.mode',
  '/api/v1/setup/guide',
  '/api/v1/static-sites',
  '/api/v1/tags',
]

// Mirrors logsBundleTemplates on the server.
export const LOGS_BUNDLE_TEMPLATES: readonly string[] = [
  '/api/v1/apps/{name}/git-source',
  '/api/v1/apps/{name}/maintenance',
  '/api/v1/apps/{name}/network',
  '/api/v1/apps/{name}/publish-lock',
  '/api/v1/apps/{name}/rollback-targets',
  '/api/v1/apps/{name}/secret-leaks',
  '/api/v1/apps/{name}/sleep',
  '/api/v1/backups/coverage',
  '/api/v1/deploy-approvals?status=pending&service={name}',
  '/api/v1/diagnose/app/{name}',
  '/api/v1/go-live/status',
  '/api/v1/organizations',
  '/api/v1/static-sites',
]

// Mirrors homeBundlePaths on the server.
export const HOME_BUNDLE_PATHS: readonly string[] = [
  '/api/v1/alert-history?event=fired&limit=5',
  '/api/v1/apps-metrics',
  '/api/v1/apps-summary',
  '/api/v1/apps/resource-usage',
  '/api/v1/apps?limit=1',
  '/api/v1/apps?limit=12',
  '/api/v1/apps?limit=20',
  '/api/v1/apps?limit=8',
  '/api/v1/apps?status=failing&limit=8',
  '/api/v1/cloud-accounts',
  '/api/v1/clusters',
  '/api/v1/dashboards',
  '/api/v1/dashboards/templates',
  '/api/v1/databases',
  '/api/v1/functions?window=1h',
  '/api/v1/gpus',
  '/api/v1/imports/platform/databases',
  '/api/v1/me/preferences/ui-mode',
  '/api/v1/me/preferences/layout',
  '/api/v1/nodes/resource-usage',
  '/api/v1/plugin-panels?slot=dashboard',
  '/api/v1/settings/runtime?keys=build.max_parallel,containers.log_max_files,containers.log_max_size_mb,footprint.gc_percent,footprint.memlimit_percent,ui.mode',
  '/api/v1/setup/guide',
  '/api/v1/static-sites',
  '/api/v1/system/mode-suggestion',
  '/api/v1/traffic/summary',
  '/api/v1/updates/auto',
  '/api/v1/usage/summary',
]

const APP_PAGE =
  /^\/apps\/([A-Za-z0-9][A-Za-z0-9._-]{0,127})\/(overview|logs)\/?$/

interface Page {
  key: string
  url: string
  paths: ReadonlySet<string>
}

const appPaths = new Map<string, ReadonlySet<string>>()
const homePaths: ReadonlySet<string> = new Set(HOME_BUNDLE_PATHS)

// The page the browser is on decides which bundle is asked for, so a poll
// from another page never starts one.
export function pageFor(pathname: string): Page | null {
  if (pathname === '/')
    return { key: 'home', url: '/api/v1/home/bundle', paths: homePaths }
  const m = APP_PAGE.exec(pathname)
  const name = m?.[1]
  if (!name) return null
  const logs = m[2] === 'logs'
  const key = `${logs ? 'logs' : 'app'}:${name}`
  let paths = appPaths.get(key)
  if (!paths) {
    const templates = logs ? LOGS_BUNDLE_TEMPLATES : APP_BUNDLE_TEMPLATES
    paths = new Set(templates.map((t) => t.replaceAll('{name}', name)))
    appPaths.clear()
    appPaths.set(key, paths)
  }
  const url = `/api/v1/apps/${name}/bundle`
  return { key, url: logs ? `${url}?view=logs` : url, paths }
}

interface Options {
  base: typeof fetch
  timeoutMs?: number
  windowMs?: number
  online?: () => boolean
  now?: () => number
  pathname?: () => string
}

export interface PageBundle {
  fetch: typeof fetch
  reset: () => void
}

export function createPageBundle(opts: Options): PageBundle {
  const timeoutMs = opts.timeoutMs ?? DEFAULT_TIMEOUT_MS
  const windowMs = opts.windowMs ?? DEFAULT_WINDOW_MS
  const online = opts.online ?? (() => navigator.onLine !== false)
  const now = opts.now ?? Date.now
  const pathname = opts.pathname ?? (() => location.pathname)
  // One bundle per visit of a page; polls after it go to their own endpoints.
  let startedKey: string | null = null
  let generation = 0
  let entries: Map<string, LiveEntry> | null = null
  let expiresAt = 0
  let pending: Promise<void> | null = null

  const load = (url: string, gen: number): Promise<void> =>
    opts
      .base(url, {
        credentials: 'same-origin',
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
    const method = (
      init?.method ?? (input instanceof Request ? input.method : 'GET')
    ).toUpperCase()
    if (method !== 'GET' && method !== 'HEAD') {
      // A write may change any entry, so nothing read before it is served after.
      reset()
      return opts.base(input, init)
    }
    const page = pageFor(pathname())
    if (!page) {
      startedKey = null
      return opts.base(input, init)
    }
    const path = method === 'GET' ? localPath(input) : null
    if (!path || !page.paths.has(path) || !online()) {
      return opts.base(input, init)
    }
    if (startedKey !== page.key) {
      startedKey = page.key
      reset()
      pending = load(page.url, generation)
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

let installed: PageBundle | null = null

/** Wraps window.fetch once, outside the shell bundle wrapper. */
export function installPageBundle(): PageBundle {
  if (installed) return installed
  installed = createPageBundle({
    base: window.fetch.bind(window),
    timeoutMs: envNumber(
      import.meta.env.VITE_PAGE_BUNDLE_TIMEOUT_MS,
      DEFAULT_TIMEOUT_MS,
    ),
    windowMs: envNumber(
      import.meta.env.VITE_PAGE_BUNDLE_WINDOW_MS,
      DEFAULT_WINDOW_MS,
    ),
  })
  window.fetch = installed.fetch
  return installed
}

/** Drops every held entry; called when the session ends or changes. */
export function resetPageBundle(): void {
  installed?.reset()
}

// ref: 9553aefa7c33
