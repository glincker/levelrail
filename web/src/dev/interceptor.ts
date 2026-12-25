// DEV only: answers GET /api/v1/* from scenario fixtures and passes everything else through.
import type { FleetResourceUsage } from '../types/fleetResourceUsage'
import type {
  DeploymentListPage,
  DeploymentsSummary,
} from '../types/deployment'
import type { Brand } from '../types/brand'
import type { SessionInfo } from '../queries/security'
import type { ScenarioData, ScenarioName } from './fixtures/scenarios'
import { NO_FIXTURE, isAbsentRead, staticRead } from './fixtures/reads'
import { areaRead } from './fixtures/areaReads'
import { demoQueryResult } from './fixtures/databaseViewerReads'
import { DEV_PREVIEW_GATE_PASSWORD } from './fixtures/previewGateFixtures'
import { capabilityFixture } from './fixtures/hubFixtures'
import { createInstallJobs } from './fixtures/providerCatalog'
import { failureSim } from './fixtures/failureSim'
import { createProvisions } from './fixtures/pluginFixtures'
import {
  createResourceMemory,
  type CreatedKind,
  type CreatedStorage,
} from './created'

export type FetchLike = typeof fetch

export interface InterceptorOptions {
  scenario: ScenarioName
  data: ScenarioData
  base: FetchLike
  // Called for every swallowed write so the caller can show its notice.
  onMutation: (method: string, path: string) => void
  // Unmocked reads reach the live backend only when set; otherwise they answer 404.
  passthrough?: boolean
  // Remembers created apps and databases across reloads of this tab.
  storage?: CreatedStorage
  random?: () => number
  sleep?: (ms: number, signal?: AbortSignal | null) => Promise<void>
}

const LATENCY_MIN_MS = 1000
const LATENCY_SPAN_MS = 2000
const DEPLOY_PAGE_MAX = 100

// Static product identity so the root loader boots in every scenario.
export const BRAND: Brand = {
  Name: 'Levelrail',
  ShortName: 'Levelrail',
  BinaryName: 'levelrail',
  Domain: 'example.com',
  SupportURL: 'https://example.com/support',
  PrimaryColor: 'oklch(0.62 0.19 260)',
  PrimaryColorDark: 'oklch(0.72 0.17 260)',
  LogoSVG: '',
  DocsURL: 'https://example.com/docs',
  DiscussionsURL: 'https://example.com/discuss',
  RepoURL: 'https://example.com/repo',
}

const SESSION: SessionInfo = {
  username: 'dana',
  display_name: 'Dana Whitfield',
  has_password: true,
  email_verified: true,
  expires_at: new Date(Date.now() + 7 * 24 * 3600_000).toISOString(),
  has_avatar: false,
}

// Lists the error scenario fails: 500 for the first group, 403 for the second.
const FAIL_500 = [
  '/api/v1/nodes',
  '/api/v1/apps',
  '/api/v1/databases',
  '/api/v1/domains',
]
const FAIL_403 = [
  '/api/v1/deployments',
  '/api/v1/projects',
  '/api/v1/builders',
  '/api/v1/clusters',
  '/api/v1/node-providers',
  '/api/v1/cloud-accounts',
]
// Never held or failed, so the shell itself can render in every scenario.
const ALWAYS_OK = ['/api/v1/auth/session', '/api/v1/brand', '/api/v1/demo']

export function json(
  body: unknown,
  status = 200,
  headers: Record<string, string> = {},
): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

function matchesPrefix(path: string, prefixes: string[]): boolean {
  return prefixes.some(
    (p) => path === p || path.startsWith(`${p}/`) || path.startsWith(`${p}?`),
  )
}

function requestUrl(input: RequestInfo | URL): URL | null {
  const raw =
    typeof input === 'string'
      ? input
      : input instanceof URL
        ? input.href
        : input.url
  try {
    const url = new URL(raw, window.location.origin)
    return url.origin === window.location.origin ? url : null
  } catch {
    return null
  }
}

function defaultSleep(ms: number, signal?: AbortSignal | null): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(resolve, ms)
    signal?.addEventListener('abort', () => {
      clearTimeout(timer)
      reject(new DOMException('Aborted', 'AbortError'))
    })
  })
}

function never(signal?: AbortSignal | null): Promise<Response> {
  return new Promise((_, reject) => {
    signal?.addEventListener('abort', () =>
      reject(new DOMException('Aborted', 'AbortError')),
    )
  })
}

function paged<T>(items: T[], url: URL): T[] {
  const offset = Number(url.searchParams.get('offset') ?? 0) || 0
  const limit = Number(url.searchParams.get('limit') ?? 0)
  return limit > 0 ? items.slice(offset, offset + limit) : items.slice(offset)
}

// Returns null when the path has no fixture, so the caller passes it through.
export function answerGet(data: ScenarioData, url: URL): Response | null {
  const path = url.pathname
  const q = url.searchParams

  if (path === '/api/v1/auth/session') return json(SESSION)
  if (path === '/api/v1/brand') return json(BRAND)
  // Forces the per-endpoint calls, which the fixtures below answer.
  if (
    path === '/api/v1/shell' ||
    path === '/api/v1/home/bundle' ||
    /^\/api\/v1\/apps\/[^/]+\/bundle$/.test(path)
  ) {
    return json({ error: 'not available in a scenario' }, 404)
  }

  if (path === '/api/v1/nodes') {
    const all = data.nodes.map((n) => n.node)
    return json(paged(all, url), 200, { 'X-Total-Count': String(all.length) })
  }
  if (path === '/api/v1/nodes/resource-usage') {
    const body: FleetResourceUsage = {
      nodes: data.nodes.map((n) => n.usage),
      fleet: {
        node_count: data.nodes.length,
        nodes_with_memory_capacity: data.nodes.length,
        nodes_with_disk_capacity: data.nodes.length,
        disk_used_percent: 52,
        memory_used_percent: 38,
      },
    }
    return json(body)
  }
  if (path === '/api/v1/nodes/failure-simulation')
    return json(failureSim(data, q.get('node'), q.get('zone')))
  const nodeOne = /^\/api\/v1\/nodes\/([^/]+)$/.exec(path)
  if (nodeOne && nodeOne[1] !== 'join-tokens') {
    const hit = data.nodes.find(
      (n) => n.node.id === decodeURIComponent(nodeOne[1] ?? ''),
    )
    return hit ? json(hit.node) : json({ error: 'node not found' }, 404)
  }

  if (path === '/api/v1/apps') {
    const project = q.get('project')
    return json(
      project ? data.apps.filter((a) => a.project_id === project) : data.apps,
    )
  }
  const appOne = /^\/api\/v1\/apps\/([^/]+)$/.exec(path)
  if (appOne) {
    const hit = data.apps.find(
      (a) => a.name === decodeURIComponent(appOne[1] ?? ''),
    )
    return hit ? json(hit) : json({ error: 'app not found' }, 404)
  }
  const appAlerts = /^\/api\/v1\/apps\/([^/]+)\/alerts$/.exec(path)
  if (appAlerts) {
    const name = decodeURIComponent(appAlerts[1] ?? '')
    return json(data.alerts.filter((a) => a.resource_id === name))
  }

  if (path === '/api/v1/databases') return json(data.databases)
  const dbOne = /^\/api\/v1\/databases\/([^/]+)$/.exec(path)
  if (dbOne) {
    const hit = data.databases.find(
      (d) => d.name === decodeURIComponent(dbOne[1] ?? ''),
    )
    return hit ? json(hit) : json({ error: 'database not found' }, 404)
  }

  if (path === '/api/v1/domains') return json(data.domains)
  const domainOne = /^\/api\/v1\/domains\/([^/]+)$/.exec(path)
  if (domainOne && domainOne[1] !== 'dns-status') {
    const hit = data.domains.find(
      (d) => d.domain === decodeURIComponent(domainOne[1] ?? ''),
    )
    return hit ? json(hit) : json({ error: 'domain not found' }, 404)
  }
  if (path === '/api/v1/certificates') return json([])
  if (path === '/api/v1/settings/ingress')
    return json({ acme_enabled: false, hsts_enabled: false })
  if (path === '/api/v1/settings/cloudflare-tunnel')
    return json({ enabled: false, has_token: false, status: 'disconnected' })
  const appLb = /^\/api\/v1\/apps\/([^/]+)\/loadbalancer$/.exec(path)
  if (appLb)
    return json({
      app_name: decodeURIComponent(appLb[1] ?? ''),
      configured: false,
      algorithms: [],
      export_formats: [],
    })
  if (path === '/api/v1/settings/dashboard-url')
    return json({ dashboard_url: '' })
  const appDeploys = /^\/api\/v1\/apps\/([^/]+)\/deploys$/.exec(path)
  if (appDeploys) return json([])

  if (path === '/api/v1/deployments') {
    const statuses = (q.get('status') ?? '').split(',').filter(Boolean)
    const app = q.get('app')
    const rows = data.deployments.filter(
      (d) =>
        (statuses.length === 0 || statuses.includes(d.status)) &&
        (!app || d.app === app),
    )
    const start = Number(q.get('cursor') ?? 0) || 0
    const limit = Math.min(Number(q.get('limit') ?? 50) || 50, DEPLOY_PAGE_MAX)
    const end = start + limit
    const page: DeploymentListPage = {
      items: rows.slice(start, end),
      next_cursor: end < rows.length ? String(end) : '',
    }
    return json(page)
  }
  if (path === '/api/v1/deployments/summary') {
    const counts: Record<string, number> = {}
    for (const d of data.deployments)
      counts[d.status] = (counts[d.status] ?? 0) + 1
    const body: DeploymentsSummary = {
      window: '7d',
      counts,
      in_progress: counts.building ?? 0,
      needs_attention: counts.failed ?? 0,
      failure_rate_24h: data.deployments.length ? 0.12 : null,
      duration: {
        median_ms: 70_000,
        p95_ms: 190_000,
        samples: data.deployments.length,
      },
      per_day: [],
    }
    return json(body)
  }

  if (path === '/api/v1/projects') return json(data.projects)
  if (/^\/api\/v1\/projects\/[^/]+\/groups$/.test(path)) return json([])
  const projServices = /^\/api\/v1\/projects\/([^/]+)\/services$/.exec(path)
  if (projServices) {
    const id = decodeURIComponent(projServices[1] ?? '')
    const node = (
      kind: 'app' | 'database',
      name: string,
      health = { label: 'Running', variant: 'success' },
    ) => ({ ref: `${kind}:${name}`, kind, name, health, dns_names: [name] })
    const mine = <T extends { project_id?: string }>(rows: T[]) =>
      rows.filter((r) => r.project_id === id)
    return json({
      nodes: [
        ...mine(data.apps).map((a) => node('app', a.name, a.status)),
        ...mine(data.databases).map((d) => node('database', d.name)),
      ],
      edges: [],
    })
  }
  const projOne = /^\/api\/v1\/projects\/([^/]+)$/.exec(path)
  if (projOne) {
    const hit = data.projects.find(
      (p) => p.id === decodeURIComponent(projOne[1] ?? ''),
    )
    return hit ? json(hit) : json({ error: 'project not found' }, 404)
  }

  if (path === '/api/v1/builders') return json(data.builders)
  const builderOne = /^\/api\/v1\/builders\/([^/]+)$/.exec(path)
  if (builderOne) {
    const hit = data.builders.find(
      (b) => b.id === decodeURIComponent(builderOne[1] ?? ''),
    )
    return hit
      ? json({ ...hit, builds: [] })
      : json({ error: 'builder not found' }, 404)
  }

  if (path === '/api/v1/clusters') return json({ clusters: data.clusters })
  if (path === '/api/v1/node-providers')
    return json([...data.providers, ...data.providerCatalog])
  if (path === '/api/v1/cloud-accounts') return json(data.cloudAccounts)
  if (path === '/api/v1/teams') return json(data.teams)
  if (path === '/api/v1/users') return json(data.users)
  const area = areaRead(data, url)
  if (area !== NO_FIXTURE) return json(area)
  if (isAbsentRead(path))
    return json({ error: 'not available in a scenario' }, 404)
  const body = staticRead(data, path)
  return body === NO_FIXTURE ? null : json(body)
}

const unmocked = new Set<string>()

// Paths no fixture answered, so the boot test can fail on every gap.
export function unmockedReads(): string[] {
  return [...unmocked].sort()
}

export function resetUnmockedReads(): void {
  unmocked.clear()
}

// A wrong-shape 200 crashes consumers far from the cause, so a gap answers a loud 404.
export function emptyFallback(path: string): Response {
  if (!unmocked.has(path)) {
    unmocked.add(path)
    console.warn(`[scenario] unmocked GET ${path}`)
  }
  return json({ error: 'no scenario fixture for this read' }, 404)
}

async function readJsonBody(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<unknown> {
  try {
    const raw =
      typeof init?.body === 'string'
        ? init.body
        : input instanceof Request
          ? await input.clone().text()
          : ''
    return raw ? (JSON.parse(raw) as unknown) : null
  } catch {
    return null
  }
}

export function createScenarioFetch(opts: InterceptorOptions): FetchLike {
  const random = opts.random ?? Math.random
  const installJobs = createInstallJobs()
  const provisions = createProvisions()
  const memory = createResourceMemory(opts.data, opts.scenario, opts.storage)
  const sleep = opts.sleep ?? defaultSleep
  // The stubbed step up lasts for the page session, like a real grant would.
  let stepUpDone = false

  return async (input, init) => {
    const url = requestUrl(input)
    if (!url || !url.pathname.startsWith('/api/v1/'))
      return opts.base(input, init)
    const method = (
      init?.method ?? (input instanceof Request ? input.method : 'GET')
    ).toUpperCase()
    const signal =
      init?.signal ?? (input instanceof Request ? input.signal : null)

    // The one write the demo plays out, so the install flow can be clicked through.
    if (
      method === 'POST' &&
      url.pathname === '/api/v1/plugins/install-jobs' &&
      opts.data.providerCatalog.length > 0
    ) {
      const body = (await readJsonBody(input, init)) as { id?: unknown } | null
      const plugin = typeof body?.id === 'string' ? body.id : 'plugin'
      return json({ job_id: installJobs.start(plugin) })
    }
    // Provider flows play out in the catalog scenarios so the wizard can be walked end to end.
    if (opts.data.providerCatalog.length > 0) {
      if (method === 'POST' && url.pathname === '/api/v1/nodes/provision') {
        const body = (await readJsonBody(input, init)) as Record<
          string,
          unknown
        > | null
        return json(provisions.start(body ?? {}))
      }
      if (
        method === 'POST' &&
        /^\/api\/v1\/node-providers\/[^/]+\/test$/.test(url.pathname)
      )
        return json({
          ok: true,
          message: 'Credentials accepted.',
          tested_at: new Date().toISOString(),
          capability_matrix: capabilityFixture(globalThis.location?.search),
        })
      const provisionRead = /^\/api\/v1\/node-provisions\/([^/]+)$/.exec(
        url.pathname,
      )
      if (method === 'GET' && provisionRead) {
        const hit = provisions.read(decodeURIComponent(provisionRead[1] ?? ''))
        return hit ? json(hit) : json({ error: 'provision not found' }, 404)
      }
    }
    const gateWrite =
      /^\/api\/v1\/apps\/[^/]+\/preview-policy\/(reveal|rotate)-gate-password$/.exec(
        url.pathname,
      )
    if (
      method === 'POST' &&
      url.pathname === '/api/v1/auth/recovery-status/test-email'
    ) {
      return json({
        to: 'g***@example.com',
        provider: 'smtp',
        verified_at: new Date().toISOString(),
      })
    }
    if (method === 'POST' && url.pathname === '/api/v1/auth/step-up') {
      stepUpDone = true
      return json({})
    }
    if (method === 'POST' && gateWrite) {
      if (!stepUpDone)
        return json(
          { error: 'step up required', code: 'step_up_required' },
          403,
        )
      opts.onMutation(method, url.pathname)
      return gateWrite[1] === 'reveal'
        ? json({
            username: 'preview',
            password: DEV_PREVIEW_GATE_PASSWORD,
            generated: true,
            hide_after_seconds: 20,
          })
        : json({ rotated: true, previews_updated: 2, failed_domains: [] })
    }
    if (method !== 'GET' && method !== 'HEAD') {
      opts.onMutation(method, url.pathname)
      // The create dialog shows the name and secret once, so an empty body renders "undefined".
      if (method === 'POST' && url.pathname === '/api/v1/tokens') {
        const sent = (await readJsonBody(input, init)) as {
          name?: string
          abilities?: string[]
        } | null
        return json(
          {
            id: 'tok-demo',
            name: sent?.name ?? 'demo',
            abilities: sent?.abilities ?? ['read'],
            created_at: new Date().toISOString(),
            token: 'demo-value-not-a-real-token',
          },
          201,
        )
      }
      const run = /^\/api\/v1\/databases\/[^/]+\/(query|explain)$/.exec(
        url.pathname,
      )
      if (method === 'POST' && run)
        return json(demoQueryResult(run[1] === 'explain' ? 'explain' : 'read'))
      const made = /^\/api\/v1\/(apps|databases)$/.exec(url.pathname)
      if (method !== 'POST' || !made) return json({})
      const kind = made[1] as CreatedKind
      const row = memory.create(kind, await readJsonBody(input, init))
      if (row === 400) return json({ error: 'name is required' }, 400)
      if (row === 409) return json({ error: 'name already exists' }, 409)
      return json(row, 201)
    }
    const jobRead = /^\/api\/v1\/plugins\/install-jobs\/([^/]+)$/.exec(
      url.pathname,
    )
    if (jobRead && opts.data.providerCatalog.length > 0) {
      const job = installJobs.read(decodeURIComponent(jobRead[1] ?? ''))
      return job ? json(job) : json({ error: 'job not found' }, 404)
    }
    if (matchesPrefix(url.pathname, ALWAYS_OK))
      return (
        answerGet(memory.data, url) ??
        json({ error: 'not mocked in this scenario' }, 404)
      )

    if (opts.scenario === 'loading') return never(signal)
    if (opts.scenario === 'error') {
      if (matchesPrefix(url.pathname, FAIL_500))
        return json({ error: 'internal error (scenario)' }, 500)
      if (matchesPrefix(url.pathname, FAIL_403))
        return json({ error: 'forbidden (scenario)' }, 403)
    }
    const answer = answerGet(memory.data, url)
    if (!answer) {
      return opts.passthrough
        ? opts.base(input, init)
        : emptyFallback(url.pathname)
    }
    if (opts.scenario === 'slow')
      await sleep(LATENCY_MIN_MS + random() * LATENCY_SPAN_MS, signal)
    return answer
  }
}
