// Which queries may be written to disk, and which fields of them. Everything
// not named here stays in memory: no env values, secrets, logs or sign-in data.

type Sanitize = (data: unknown) => unknown

type Fields = Record<string, true | Sanitize>

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

// Field allowlist rather than a blocklist, so a new API field is dropped until reviewed.
function pick(fields: Fields): Sanitize {
  return (data) => {
    if (!isRecord(data)) return undefined
    const out: Record<string, unknown> = {}
    for (const [name, rule] of Object.entries(fields)) {
      const value = data[name]
      if (value === undefined) continue
      const kept = rule === true || value === null ? value : rule(value)
      if (kept !== undefined) out[name] = kept
    }
    return out
  }
}

function keep(...names: string[]): Fields {
  return Object.fromEntries(names.map((n) => [n, true as const]))
}

function list(item: Sanitize): Sanitize {
  return (data) => {
    if (!Array.isArray(data)) return undefined
    const out = data.map(item)
    return out.includes(undefined) ? undefined : out
  }
}

// message and hint can quote runtime output, so only the label and reason code stay.
const status = pick(keep('label', 'variant', 'reason'))

const app = pick({
  ...keep(
    'name',
    'target',
    'app_kind',
    'kind_source',
    'managed_by_stack',
    'image',
    'image_digest',
    'port',
    'host_port',
    'published_ports',
    'bind_address',
    'domains',
    'strategy',
    'replicas',
    'node_id',
    'node_name',
    'node_is_local',
    'node_offline',
    'auto_placed',
    'project_id',
    'environment_id',
    'suspended',
    'is_trial',
    'template_id',
    'env_dirty',
    'tags',
    'depends_on',
    'environment_name',
    'description',
  ),
  status,
  sleep: pick(keep('idle_minutes', 'sleeping', 'since')),
  preview: pick(keep('image_url', 'card', 'state')),
  summary: pick(
    keep(
      'ready',
      'last_deploy_at',
      'replicas',
      'jobs',
      'next_run_at',
      'last_run_at',
      'last_run_status',
      'restarts',
      'restarts_increasing',
      'db_size_bytes',
    ),
  ),
})

const database = pick({
  ...keep(
    'name',
    'managed_by_stack',
    'engine',
    'version',
    'node_id',
    'node_name',
    'node_is_local',
    'auto_placed',
    'provision_state',
    'project_id',
    'publicly_accessible',
    'public_port',
    'suspended',
    'sleeping',
    'tls_enabled',
    'tags',
  ),
  status,
  external: pick(
    keep(
      'name',
      'engine',
      'host',
      'port',
      'tls_mode',
      'provider',
      'has_password',
      'external',
    ),
  ),
})

const node = pick({
  ...keep(
    'id',
    'name',
    'address',
    'status',
    'joined_at',
    'last_seen_at',
    'offline_since',
    'schedulable',
    'accepts_app_workloads',
    'accepts_build_workloads',
    'build_trust',
    'region',
    'provider',
    'zone',
    'created_at',
    'alert_status',
    'is_local',
    'resource_count',
    'status_reason',
    'gpu',
    'cert',
    'agent',
    'placed_apps',
    'placed_databases',
    'labels',
    'taints',
  ),
  failure: pick(
    keep('phase', 'mode', 'needs_decision', 'moved', 'unreachable_at'),
  ),
})

const project = pick(
  keep('id', 'name', 'created_at', 'org_id', 'default_environment_id'),
)

const team = pick(
  keep(
    'id',
    'name',
    'default',
    'role',
    'member_count',
    'created_at',
    'slug',
    'description',
    'avatar_url',
  ),
)

const appsSummary = pick(
  keep(
    'total',
    'running',
    'failing',
    'deploying',
    'stopped',
    'attention',
    'by_environment',
  ),
)

const systemStatus = pick(
  keep(
    'secrets_configured',
    'telemetry_configured',
    'alerts_configured',
    'data_dir_total_bytes',
    'data_dir_free_bytes',
    'docker_connected',
    'engine_kind',
    'docker_disk_usage',
  ),
)

const brand = pick(
  keep(
    'Name',
    'ShortName',
    'BinaryName',
    'CLIBinaryName',
    'CLIShortName',
    'Domain',
    'SupportURL',
    'SupportEmail',
    'PrimaryColor',
    'PrimaryColorDark',
    'LogoSVG',
    'DocsURL',
    'DiscussionsURL',
    'RepoURL',
  ),
)

const setupGuide = pick(
  keep(
    'steps',
    'ready_percent',
    'done',
    'total',
    'next_step',
    'complete',
    'hidden',
    'server_address',
    'milestone',
    'next_milestone',
  ),
)

// A widget query or URL can embed a token, and a trimmed board could be saved back, so skip the whole list.
const boards: Sanitize = (data) => {
  if (!Array.isArray(data)) return undefined
  const unsafe = data.some((board) => {
    const doc = isRecord(board) ? board.doc : undefined
    const widgets = isRecord(doc) ? doc.widgets : undefined
    return (
      !Array.isArray(widgets) ||
      widgets.some((w) => !isRecord(w) || Boolean(w.query) || Boolean(w.url))
    )
  })
  return unsafe ? undefined : data
}

const appPage = pick({ ...keep('total', 'offset'), items: list(app) })
const nodePage = pick({ ...keep('total', 'offset'), items: list(node) })

// Only the first page is kept: it is what paints, and the refetch restores the rest.
function firstPage(page: Sanitize): Sanitize {
  return (data) => {
    if (!isRecord(data)) return undefined
    const { pages, pageParams } = data
    if (!Array.isArray(pages) || !Array.isArray(pageParams)) return undefined
    const kept = list(page)(pages.slice(0, 1))
    return kept && { pages: kept, pageParams: pageParams.slice(0, 1) }
  }
}

const anyApps: Sanitize = (data) =>
  typeof data === 'boolean' ? data : undefined

// Cloudflare reads that paint the hub at once; the token itself never reaches these payloads.
const cloudflareOverview = pick(
  keep('health', 'drift', 'protect', 'certs', 'activity'),
)
const cloudflareHub = pick(keep('connected', 'check', 'checked_at', 'help'))

function appsRule(key: readonly unknown[]): Sanitize | null {
  switch (key[1]) {
    case 'summary':
      return appsSummary
    case 'sample':
    case 'failing':
    case 'list':
      return list(app)
    case 'any':
      return anyApps
    // Search results are skipped, so typed text never reaches disk.
    case 'panel':
      return key[3] === '' ? appPage : null
    case 'pages':
      return isRecord(key[2]) && !key[2].q ? firstPage(appPage) : null
    default:
      return null
  }
}

function ruleFor(key: readonly unknown[]): Sanitize | null {
  const [root, kind] = key
  switch (root) {
    case 'apps':
      return appsRule(key)
    case 'databases':
      return kind === 'list' ? list(database) : null
    case 'projects':
      return kind === 'list' && key.length === 2 ? list(project) : null
    case 'teams':
      return kind === 'list' && key.length === 2 ? list(team) : null
    case 'nodes':
      if (kind !== 'list') return null
      if (key.length === 2) return list(node)
      return key[2] === 'pages' ? firstPage(nodePage) : null
    case 'custom-dashboards':
      return kind === 'list' ? boards : null
    case 'system-status':
      return key.length === 1 ? systemStatus : null
    case 'setup-guide':
      return key.length === 1 ? setupGuide : null
    case 'brand':
      return key.length === 1 ? brand : null
    case 'cloudflare':
      return kind === 'overview' && key.length === 2 ? cloudflareOverview : null
    case 'cloudflare-hub':
      return key.length === 1 ? cloudflareHub : null
    default:
      return null
  }
}

export function isPersistable(key: readonly unknown[]): boolean {
  return ruleFor(key) !== null
}

/** The copy of data that may be stored under key, or undefined when none may. */
export function persistableData(
  key: readonly unknown[],
  data: unknown,
): unknown {
  return data === undefined ? undefined : ruleFor(key)?.(data)
}

// ref: 2d02977f116a
