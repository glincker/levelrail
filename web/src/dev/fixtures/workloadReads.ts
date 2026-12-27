// DEV only: stacks, unmanaged, project templates, monitors, compose, pipelines and search reads.
import type { Stack, StackRevisionSummary } from '../../types/stacks'
import type { IacUnmanaged } from '../../queries/iacUnmanaged'
import type { ProjectTemplate } from '../../queries/projectTemplates'
import type { Monitor, MonitorResults } from '../../types/monitor'
import type { ComposeStack } from '../../types/compose'
import type {
  InterpretationPart,
  SearchAlternative,
  SearchHit,
  SearchKind,
  SearchResponse,
} from '../../queries/search'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { ago, days, hours, minutes } from './factories'

function stacks(data: ScenarioData): Stack[] {
  return data.projects.slice(0, 3).map((p, i) => ({
    name: `${p.name}-stack`,
    scope: 'project',
    project_id: p.id,
    project: p.name,
    allow_prune: i === 0,
    drift_policy: 'warn',
    require_approval: i === 1,
    drift: {
      status: i === 2 ? 'drifted' : 'none',
      checked_at: ago(minutes(12)),
      summary:
        i === 2
          ? [{ kind: 'app', name: 'api', action: 'changed', fields: ['image'] }]
          : [],
    },
    created_at: ago(days(30)),
    created_by: 'dana',
    latest_revision: 3 - i,
    latest_status: i === 1 ? 'pending_approval' : 'applied',
    resources: data.apps
      .filter((a) => a.project_id === p.id)
      .slice(0, 3)
      .map((a) => ({
        kind: 'app',
        key: a.name,
        live_id: a.name,
        since_revision: 1,
      })),
  }))
}

function revisions(stack: Stack): StackRevisionSummary[] {
  return Array.from({ length: stack.latest_revision }, (_, i) => {
    const number = stack.latest_revision - i
    return {
      number,
      status:
        i === 0 ? (stack.latest_status ?? 'applied') : ('superseded' as const),
      plan_hash: `plan-${String(number)}`,
      actor: 'dana',
      git_ref: 'main',
      created_at: ago(hours(5 + i * 26)),
    }
  })
}

function unmanaged(data: ScenarioData): IacUnmanaged {
  return {
    apps: data.apps
      .slice(-3)
      .map((a) => ({ name: a.name, project_id: a.project_id })),
    databases: data.databases
      .slice(-2)
      .map((d) => ({ name: d.name, engine: d.engine })),
  }
}

const NAME = {
  name: 'name',
  label: 'App name',
  kind: 'string',
  required: true,
  placeholder: 'my-app',
} as const
const PORT = {
  name: 'port',
  label: 'Port',
  kind: 'int',
  default: '3000',
  required: true,
} as const

const TEMPLATES: ProjectTemplate[] = [
  {
    id: 'web-service',
    title: 'Web service',
    summary: 'An HTTP app built from your repo with a health check.',
    params: [NAME, PORT],
  },
  {
    id: 'worker',
    title: 'Background worker',
    summary: 'A long-running process with no port, restarted if it exits.',
    params: [NAME],
  },
  {
    id: 'cron-job',
    title: 'Scheduled job',
    summary: 'A command run on a cron schedule in a fresh container.',
    params: [
      NAME,
      {
        name: 'schedule',
        label: 'Cron schedule',
        kind: 'cron',
        default: '0 3 * * *',
        required: true,
      },
    ],
  },
]

function monitors(data: ScenarioData): Monitor[] {
  if (data.apps.length === 0) return []
  const base = {
    interval_seconds: 60,
    timeout_ms: 5000,
    enabled: true,
    created_at: ago(days(14)),
  }
  return [
    {
      ...base,
      id: 'mon-shop',
      name: 'Storefront health',
      kind: 'http',
      url: 'https://shop.example.com/healthz',
      state: 'down',
      consecutive_failures: 4,
    },
    {
      ...base,
      id: 'mon-db',
      name: 'Database port',
      kind: 'tcp',
      host: 'db.example.com',
      port: 5432,
      state: 'up',
    },
  ]
}

function monitorResults(id: string): MonitorResults {
  const down = id === 'mon-shop'
  const now = Date.now()
  return {
    monitor_id: id,
    raw: Array.from({ length: 20 }, (_, i) => {
      const failed = down && i < 4
      return {
        at: now - i * 60_000,
        ok: !failed,
        latency_ms: failed ? 5000 : 40 + i,
        ...(failed
          ? { code: 503, reason: 'upstream returned Service Unavailable' }
          : {}),
      }
    }),
    rollup: [
      {
        bucket: now - 3600_000,
        total: 60,
        failed: down ? 4 : 0,
        avg_latency_ms: 60,
        max_latency_ms: down ? 5000 : 90,
      },
    ],
  }
}

function composeStack(data: ScenarioData, app: string): ComposeStack | null {
  if (data.apps[0]?.name !== app) return null
  const service = (key: string, image: string) => ({
    key,
    name: `${app}-${key}`,
    image,
    replicas: 1,
    ready: 'True' as const,
    since: ago(hours(3)),
  })
  return {
    app_id: app,
    phase: 'degraded',
    revision: 2,
    deployed_at: ago(hours(3)),
    source: 'upload',
    services: [
      {
        ...service('web', 'ghcr.io/acme/web:latest'),
        port: 3000,
        domains: [`${app}.example.com`],
        depends_on: ['cache', 'worker'],
      },
      service('cache', 'redis:7.4'),
      {
        ...service('worker', 'ghcr.io/acme/worker:latest'),
        ready: 'False',
        reason: 'CrashLoop',
        message: 'exited with code 1, restarting',
        volumes: ['worker-data:/data'],
      },
    ],
  }
}

function hits(data: ScenarioData): SearchHit[] {
  const hit = (
    kind: SearchKind,
    title: string,
    href: string,
    subtitle: string,
  ): SearchHit => ({
    ref: `${kind}:${title}`,
    kind,
    title,
    subtitle,
    href,
    ...(kind === 'app' ? { app_name: title } : {}),
    score: 1,
  })
  return [
    ...data.apps.map((a) =>
      hit('app', a.name, `/apps/${a.name}`, a.status.label),
    ),
    ...data.databases.map((d) =>
      hit('database', d.name, `/databases/${d.name}`, d.engine),
    ),
    ...data.domains.map((d) =>
      hit('domain', d.domain, `/domains/${d.domain}`, d.service_name),
    ),
    ...data.projects.map((p) =>
      hit('project', p.name, `/projects/${p.id}`, 'project'),
    ),
  ]
}

const VERBS = ['restart', 'deploy', 'logs']
const STATES = ['down', 'failed']
const KIND_WORDS: Partial<Record<string, SearchKind>> = {
  app: 'app',
  apps: 'app',
  database: 'database',
  databases: 'database',
  domain: 'domain',
  domains: 'domain',
}

function partType(word: string): InterpretationPart['type'] {
  if (VERBS.includes(word)) return 'verb'
  if (STATES.includes(word)) return 'state'
  return KIND_WORDS[word] ? 'kind' : 'text'
}

function alternativesFor(
  words: string[],
  all: SearchHit[],
): SearchAlternative[] {
  const first = words[0]
  if (!first) return []
  const close = all.find((h) =>
    h.title.toLowerCase().startsWith(first.slice(0, 3)),
  )
  return [
    ...(close ? [{ type: 'closest' as const, query: close.title }] : []),
    ...(words.length > 1
      ? [{ type: 'fewer_words' as const, query: first }]
      : []),
    { type: 'logs', query: words.join(' ') },
  ]
}

function search(data: ScenarioData, q: URLSearchParams): SearchResponse {
  const words = (q.get('q') ?? '').toLowerCase().split(/\s+/).filter(Boolean)
  const parts = words.map((value, i) => ({
    type: partType(value),
    value,
    without: words.filter((_, j) => j !== i).join(' '),
  }))
  const verb = parts.find((p) => p.type === 'verb')?.value
  const state = parts.find((p) => p.type === 'state')?.value
  const objectKind = KIND_WORDS[words.find((w) => KIND_WORDS[w]) ?? '']
  const terms = parts.filter((p) => p.type === 'text').map((p) => p.value)
  const kind = q.get('kind') ?? objectKind
  const all = hits(data)
  const found = all.filter(
    (h) =>
      (!kind || h.kind === kind) &&
      (!state || h.subtitle?.toLowerCase().includes(state)) &&
      terms.every((w) => h.title.toLowerCase().includes(w)),
  )
  const limit = Number(q.get('limit') ?? 20) || 20
  const sentence = parts.some((p) => p.type !== 'text')
  return {
    hits: found.slice(0, limit),
    total: found.length,
    ...(sentence
      ? {
          interpretation: {
            verb,
            state,
            object_kind: objectKind,
            object: terms.join(' ') || undefined,
            intent_ref: verb && found.length === 1 ? found[0]?.ref : undefined,
            parts,
          },
        }
      : {}),
    ...(found.length === 0
      ? { alternatives: alternativesFor(words, all) }
      : {}),
  }
}

export function workloadRead(data: ScenarioData, url: URL): unknown {
  const path = url.pathname
  if (path === '/api/v1/stacks') return { stacks: stacks(data) }
  if (path === '/api/v1/pending-changes') return { apps: [] }
  if (path === '/api/v1/ssh-node-provisions') return []
  if (path === '/api/v1/apps/sleep/overview') return { apps: [] }
  if (/^\/api\/v1\/apps\/[^/]+\/auto-host$/.test(path))
    return { enabled: false }
  if (/^\/api\/v1\/databases\/[^/]+\/copies$/.test(path)) return { copies: [] }
  const figures = /^\/api\/v1\/databases\/([^/]+)\/health-figures$/.exec(path)
  if (figures)
    return {
      database: decodeURIComponent(figures[1] ?? ''),
      engine: 'postgres',
      availability: 'unknown',
      cache_window_seconds: 300,
      long_query_seconds: 30,
    }
  if (path === '/api/v1/nodes/scale-in/preview')
    return {
      enabled: false,
      dry_run_only: true,
      idle_minutes: 30,
      candidates: [],
      monthly_saving: 0,
      unpriced_candidates: 0,
    }
  if (path === '/api/v1/iac/unmanaged') return unmanaged(data)
  if (path === '/api/v1/project-templates') return { templates: TEMPLATES }
  if (path === '/api/v1/monitors') return monitors(data)
  if (path === '/api/v1/search') return search(data, url.searchParams)
  if (path === '/api/v1/search/suggest') return { suggestions: [] }
  if (path === '/api/v1/search/saved') return { saved: [] }

  const results = /^\/api\/v1\/monitors\/([^/]+)\/results$/.exec(path)
  if (results) return monitorResults(decodeURIComponent(results[1] ?? ''))
  if (path === '/api/v1/pipelines/oidc')
    return { configured: false, rotation_supported: false }
  if (/^\/api\/v1\/projects\/[^/]+\/scoped-pipelines$/.test(path)) return []
  // Only an app with a compose stack carries app_id on its service group.
  const group = /^\/api\/v1\/apps\/([^/]+)\/group$/.exec(path)
  if (group) {
    const app = data.apps.find(
      (a) => a.name === decodeURIComponent(group[1] ?? ''),
    )
    if (!app || !composeStack(data, app.name)) return NO_FIXTURE
    return { app_id: app.name, services: [app], status: app.status }
  }
  const compose = /^\/api\/v1\/apps\/([^/]+)\/compose(\/revisions)?$/.exec(path)
  if (compose) {
    const found = composeStack(data, decodeURIComponent(compose[1] ?? ''))
    if (!found) return NO_FIXTURE
    if (!compose[2]) return found
    return {
      revisions: [2, 1].map((revision) => ({
        revision,
        source: 'upload',
        created_by: 'dana',
        created_at: ago(hours(3 + (2 - revision) * 48)),
      })),
    }
  }
  const one = /^\/api\/v1\/stacks\/([^/]+)(\/revisions|\/sync)?$/.exec(path)
  if (one) {
    const stack = stacks(data).find(
      (s) => s.name === decodeURIComponent(one[1] ?? ''),
    )
    if (!stack) return NO_FIXTURE
    if (one[2] === '/sync') return { config: null, webhook_secret_set: false }
    if (one[2]) return { stack: stack.name, revisions: revisions(stack) }
    return stack
  }
  return NO_FIXTURE
}
