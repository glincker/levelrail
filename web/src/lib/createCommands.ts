// The CLI command behind each create form. Flags mirror cmd/levelrail-cli,
// createCommands.flags.test.ts fails when one of them stops existing.
import { shellQuote } from './cliCommands'
import type { CreateAppRequest } from '../queries/apps'
import type { CreateAlertRuleRequest } from '../types/alerts'
import type { CreateMonitorInput } from '../types/monitor'
import type { ScheduledTaskRequest } from '../types/scheduledTasks'

type Flag = [name: string, value: string | null]

/** Something the command does not do, translated by the button that shows it. */
export interface Note {
  key: string
  detail?: string
}

/** command is null when the CLI cannot create this at all. Notes are never
 *  part of it: an interactive zsh runs what follows a # sign. */
export interface CommandResult {
  command: string | null
  notes: Note[]
}

const unsupported = (note: Note): CommandResult => ({
  command: null,
  notes: [note],
})

/** A shell variable the reader sets, never the secret itself. */
const variable = (name: string) => {
  const clean = name.toUpperCase().replace(/[^A-Z0-9_]/g, '_')
  // "$1KEY" would expand $1 and keep the rest.
  return `"$${/^[0-9]/.test(clean) ? `_${clean}` : clean}"`
}

function render(
  client: string,
  words: string[],
  flags: Flag[],
  notes: Note[] = [],
  tail: string[] = [],
): CommandResult {
  const parts = [client, ...words]
  for (const [name, value] of flags) {
    parts.push(name)
    if (value !== null) parts.push(value)
  }
  return { command: [...parts, ...tail].join(' '), notes }
}

const q = shellQuote

/** A URL with a password or a query string may hold a token. */
const urlValue = (url: string, name: string) =>
  /^[a-z][a-z0-9+.-]*:\/\/[^/]*@/i.test(url) || url.includes('?')
    ? variable(name)
    : q(url)

const NOTE_KEYS: Record<string, string> = {
  name: 'name',
  published_ports: 'publishedPorts',
  command: 'command',
  resources: 'resources',
  registry_credential: 'registryCredential',
  timeout_seconds: 'timeout',
  max_retries: 'retries',
  retry_backoff_seconds: 'retries',
  catch_up: 'catchUp',
  catch_up_lookback_seconds: 'catchUp',
  memory_limit_mb: 'memory',
  cpu_limit_millis: 'cpu',
  warn_after_seconds: 'warnAfter',
  alert_on_failure: 'alertOnFailure',
  keep_runs: 'retention',
  keep_days: 'retention',
  heartbeat_url: 'heartbeat',
  heartbeat_fail_url: 'heartbeat',
  scheduled_task_id: 'scheduledTask',
  resource_id: 'resource',
  backup_resource_kind: 'backupResource',
  backup_database_name: 'backupResource',
  backup_volume_name: 'backupResource',
  slo: 'slo',
}

const isSet = (v: unknown): boolean => {
  if (Array.isArray(v)) return v.length > 0
  if (v !== null && typeof v === 'object') return Object.values(v).some(isSet)
  return Boolean(v)
}

/** Names the settings of a request that the command does not carry. */
function leftOver(req: object, carried: readonly string[]): Note[] {
  const notes = new Map<string, Note>()
  for (const [k, v] of Object.entries(req)) {
    if (carried.includes(k) || !isSet(v)) continue
    const key = NOTE_KEYS[k]
    const note = key
      ? { key }
      : { key: 'field', detail: k.replaceAll('_', ' ') }
    notes.set(note.detail ?? note.key, note)
  }
  return [...notes.values()]
}

type AppRequest = CreateAppRequest & { bind_address?: string }

export interface AppOptions {
  /** The form asks for a certificate on the domain. */
  https?: boolean
  notes?: Note[]
}

// Fields an app command has a flag or its own note for.
const APP_CARRIED = [
  'name',
  'image',
  'port',
  'host_port',
  'bind_address',
  'domains',
  'volumes',
  'env',
  'secrets',
  'secret_env',
  'replicas',
  'strategy',
  'node_id',
  'health',
  'target',
  'project_id',
]

function envFlags(req: AppRequest, notes: Note[]): Flag[] {
  const flags: Flag[] = []
  const secretKeys = [
    ...Object.keys(req.secrets ?? {}),
    ...(req.secret_env ?? []),
  ]
  for (const key of new Set(secretKeys)) {
    if (/^[A-Za-z_]\w*$/.test(key))
      flags.push(['--secret', `${key}=${variable(key)}`])
    else notes.push({ key: 'secret', detail: key })
  }
  const plain = Object.keys(req.env ?? {})
  if (plain.length > 0) notes.push({ key: 'env', detail: plain.join(', ') })
  return flags
}

const seconds = (ns: number) => `${ns / 1e9}s`

function healthFlags(req: AppRequest, notes: Note[]): Flag[] {
  const flags: Flag[] = []
  const { readiness, liveness, ...others } = req.health ?? {}
  let lost = isSet(others)
  const probes = [
    ['readiness', readiness],
    ['liveness', liveness],
  ] as const
  for (const [which, probe] of probes) {
    if (!probe?.path) {
      lost ||= isSet(probe)
      continue
    }
    const { path, interval, timeout, failures, ...rest } = probe
    flags.push([`--${which}-path`, q(path)])
    if (interval) flags.push([`--${which}-interval`, seconds(interval)])
    if (timeout) flags.push([`--${which}-timeout`, seconds(timeout)])
    if (failures && which === 'liveness')
      flags.push(['--liveness-failures', String(failures)])
    else lost ||= Boolean(failures)
    lost ||= isSet(rest)
  }
  if (lost) notes.push({ key: 'health' })
  return flags
}

function sharedAppFlags(
  req: AppRequest,
  notes: Note[],
  https?: boolean,
): Flag[] {
  const flags: Flag[] = []
  if (req.host_port) flags.push(['--host-port', String(req.host_port)])
  if (req.bind_address) flags.push(['--bind-address', q(req.bind_address)])
  // --domain keeps only its last value.
  const [domain, ...more] = req.domains ?? []
  if (domain) {
    flags.push(['--domain', q(domain)])
    if (https) flags.push(['--https', null])
  } else if (https) {
    notes.push({ key: 'https' })
  }
  if (more.length > 0) notes.push({ key: 'domains', detail: more.join(', ') })
  for (const v of req.volumes ?? [])
    flags.push(['--volume', q(`${v.name}:${v.container_path}`)])
  flags.push(...envFlags(req, notes))
  if (req.replicas) flags.push(['--replicas', String(req.replicas)])
  if (req.strategy) flags.push(['--strategy', q(req.strategy)])
  if (req.node_id) flags.push(['--node-id', q(req.node_id)])
  flags.push(...healthFlags(req, notes))
  if (req.target) {
    flags.push(['--cluster', q(req.target.cluster)])
    flags.push(['--cluster-namespace', q(req.target.namespace)])
  }
  if (req.project_id) notes.push({ key: 'project', detail: req.project_id })
  return flags
}

export function createAppCommand(
  client: string,
  req: AppRequest,
  options: AppOptions = {},
): CommandResult {
  const notes = [...(options.notes ?? [])]
  const flags: Flag[] = [
    ['--name', q(req.name)],
    ['--image', q(req.image)],
    ['--port', String(req.port)],
  ]
  if (req.registry_credential)
    flags.push(['--registry-credential', q(req.registry_credential)])
  flags.push(...sharedAppFlags(req, notes, options.https))
  notes.push(...leftOver(req, [...APP_CARRIED, 'registry_credential']))
  return render(client, ['apps', 'create'], flags, notes)
}

export interface GitBuild {
  repoUrl: string
  ref: string
  /** The backend builds with "dockerfile" when omitted. */
  buildType?: string
  imageRepo?: string
  buildPath?: string
  baseDirectory?: string
  buildArgs?: Record<string, string>
}

export function createGitAppCommand(
  client: string,
  req: AppRequest,
  build: GitBuild,
  options: AppOptions = {},
): CommandResult {
  const buildType = build.buildType ?? 'dockerfile'
  if (buildType !== 'dockerfile' && buildType !== 'railpack')
    return unsupported({ key: 'buildType', detail: buildType })
  const notes = [...(options.notes ?? [])]
  const flags: Flag[] = [
    ['--name', q(req.name)],
    ['--repo', urlValue(build.repoUrl, 'REPO_URL')],
    ['--ref', q(build.ref)],
    ['--build-type', q(buildType)],
    ['--port', String(req.port)],
    ['--image-repo', q(build.imageRepo || req.name)],
  ]
  if (build.buildPath) flags.push(['--dockerfile', q(build.buildPath)])
  if (build.baseDirectory)
    flags.push(['--base-directory', q(build.baseDirectory)])
  // A build arg often holds a token, so only its name is repeated.
  for (const key of Object.keys(build.buildArgs ?? {}))
    flags.push(['--build-arg', `${q(key)}=${variable(key)}`])
  flags.push(...sharedAppFlags(req, notes, options.https))
  notes.push(...leftOver(req, APP_CARRIED))
  return render(client, ['apps', 'create'], flags, notes)
}

export interface DatabaseInput {
  name: string
  engine: string
  version?: string
  nodeId?: string
  tls?: string
  /** How a cache gets its password, never a password itself. */
  passwordMode?: 'auto' | 'none'
  projectId?: string
  /** Steps the form also does that the CLI command does not. */
  notes?: Note[]
  backup?: { schedule: string; targetId: string }
}

export function createDatabaseCommand(
  client: string,
  d: DatabaseInput,
): CommandResult {
  const flags: Flag[] = [
    ['--name', q(d.name)],
    ['--engine', q(d.engine)],
  ]
  if (d.version) flags.push(['--version', q(d.version)])
  if (d.nodeId) flags.push(['--node-id', q(d.nodeId)])
  if (d.tls) flags.push(['--tls', q(d.tls)])
  if (d.passwordMode) flags.push(['--password', d.passwordMode])
  if (d.backup) {
    flags.push(['--backup-schedule', q(d.backup.schedule)])
    flags.push(['--backup-target', q(d.backup.targetId)])
  }
  return render(client, ['databases', 'create'], flags, [
    ...(d.projectId ? [{ key: 'project', detail: d.projectId }] : []),
    ...(d.notes ?? []),
  ])
}

export function cloneAppCommand(
  client: string,
  c: {
    source: string
    newName: string
    copySecrets?: boolean
    copyData?: boolean
    domainSuffix?: string
  },
): CommandResult {
  const flags: Flag[] = []
  if (c.copySecrets) flags.push(['--copy-secrets', null])
  if (c.copyData) flags.push(['--with-data', null])
  if (c.domainSuffix) flags.push(['--domain-suffix', q(c.domainSuffix)])
  return render(client, ['apps', 'clone', q(c.source), q(c.newName)], flags)
}

export function eventWebhookCommand(
  client: string,
  w: { name: string; url: string; events?: string[] },
): CommandResult {
  const flags: Flag[] = [
    ['--name', q(w.name)],
    // The address is often the credential itself.
    ['--url', variable('WEBHOOK_URL')],
  ]
  if (w.events?.length) flags.push(['--event', q(w.events.join(','))])
  return render(client, ['event-webhooks', 'create'], flags, [
    { key: 'setVariable', detail: 'WEBHOOK_URL' },
  ])
}

const MONITOR_CARRIED = [
  'name',
  'kind',
  'url',
  'host',
  'port',
  'interval_seconds',
  'timeout_ms',
  'grace_seconds',
  'sdk_check_ins',
  'warn_days',
  'crit_days',
  'status_link',
  'locations',
  'json',
  'response_headers',
]

function checkArg(key: string, equals: string | undefined): string {
  return q(equals === undefined ? key : `${key}=${equals}`)
}

export function monitorCommand(
  client: string,
  m: CreateMonitorInput,
): CommandResult {
  const url = m.url ? urlValue(m.url, 'MONITOR_URL') : ''
  const hidden = url !== '' && url === variable('MONITOR_URL')
  const flags: Flag[] = [
    // An unnamed monitor is called by its address, which must stay hidden too.
    ['--name', hidden && m.name === m.url ? url : q(m.name)],
    ['--kind', m.kind],
  ]
  if (url) flags.push(['--url', url])
  if (m.host) flags.push(['--host', q(m.host)])
  if (m.port) flags.push(['--port', String(m.port)])
  if (m.interval_seconds) flags.push(['--interval', `${m.interval_seconds}s`])
  // A heartbeat waits to be called, so nothing times out.
  if (m.timeout_ms && m.kind !== 'heartbeat')
    flags.push(['--timeout', `${m.timeout_ms}ms`])
  for (const location of m.locations ?? [])
    flags.push(['--location', q(location)])
  if (m.status_link) flags.push(['--status-link', null])
  for (const c of m.json ?? [])
    flags.push(['--json-field', checkArg(c.path, c.equals)])
  for (const c of m.response_headers ?? [])
    flags.push(['--response-header', checkArg(c.name, c.equals)])
  if (m.grace_seconds) flags.push(['--grace', `${m.grace_seconds}s`])
  if (m.sdk_check_ins) flags.push(['--sdk-check-ins', null])
  if (m.warn_days) flags.push(['--warn-days', String(m.warn_days)])
  if (m.crit_days) flags.push(['--crit-days', String(m.crit_days)])
  const notes = leftOver(m, MONITOR_CARRIED)
  if (hidden) notes.push({ key: 'setVariable', detail: 'MONITOR_URL' })
  return render(client, ['monitors', 'create'], flags, notes)
}

export function scheduledTaskCommand(
  client: string,
  j: {
    app: string
    argv: string[]
    schedule: string
    disabled?: boolean
    concurrencyPolicy?: string
    timezone?: string
    notes?: Note[]
  },
): CommandResult {
  const flags: Flag[] = [['--schedule', q(j.schedule)]]
  if (j.disabled) flags.push(['--disabled', null])
  if (j.concurrencyPolicy)
    flags.push(['--concurrency-policy', q(j.concurrencyPolicy)])
  return render(
    client,
    ['apps', 'scheduled-tasks', 'create', q(j.app)],
    flags,
    [
      ...(j.timezone ? [{ key: 'timeZone', detail: j.timezone }] : []),
      ...(j.notes ?? []),
    ],
    ['--', ...j.argv.map(q)],
  )
}

export function alertRuleCommand(
  client: string,
  a: {
    app: string
    name: string
    kind: string
    metric?: string
    comparator?: string
    threshold?: number
    forDuration?: string
    restartCountThreshold?: number
    restartWindow?: string
    channelId?: string
    notifyUrl?: string
    database?: string
    disabled?: boolean
    notes?: Note[]
  },
): CommandResult {
  const flags: Flag[] = [
    ['--name', q(a.name)],
    ['--kind', q(a.kind)],
  ]
  if (a.metric) flags.push(['--metric', q(a.metric)])
  if (a.comparator) flags.push(['--comparator', q(a.comparator)])
  if (a.threshold !== undefined)
    flags.push(['--threshold', String(a.threshold)])
  if (a.forDuration) flags.push(['--for-duration', q(a.forDuration)])
  if (a.restartCountThreshold)
    flags.push(['--restart-count-threshold', String(a.restartCountThreshold)])
  if (a.restartWindow) flags.push(['--restart-window', q(a.restartWindow)])
  if (a.channelId) flags.push(['--channel-id', q(a.channelId)])
  if (a.database) flags.push(['--database', q(a.database)])
  // A webhook address is itself the credential.
  if (a.notifyUrl) flags.push(['--notify-url', variable('NOTIFY_URL')])
  if (a.disabled) flags.push(['--disabled', null])
  return render(client, ['apps', 'alerts', 'create', q(a.app)], flags, a.notes)
}

export function backupScheduleCommand(
  client: string,
  b: {
    database: string
    targetId: string
    cron: string
    timezone?: string
    retain?: number
    retainDays?: number
  },
): CommandResult {
  const flags: Flag[] = [
    ['--target', q(b.targetId)],
    ['--cron', q(b.cron)],
  ]
  if (b.timezone !== undefined) flags.push(['--timezone', q(b.timezone)])
  if (b.retain !== undefined) flags.push(['--retain', String(b.retain)])
  if (b.retainDays !== undefined)
    flags.push(['--retain-days', String(b.retainDays)])
  return render(client, ['backups', 'schedule', 'set', q(b.database)], flags)
}

export function jobRequestCommand(
  client: string,
  app: string,
  req: ScheduledTaskRequest,
): CommandResult {
  if (req.mode === 'http' || req.after_job)
    return unsupported({ key: 'httpOrChained' })
  return scheduledTaskCommand(client, {
    app,
    argv: req.command,
    schedule: req.schedule,
    disabled: !req.enabled,
    concurrencyPolicy: req.concurrency_policy,
    timezone: req.timezone === 'UTC' ? undefined : req.timezone,
    notes: leftOver(
      { ...req, catch_up: req.catch_up === 'skip' ? undefined : req.catch_up },
      [
        'mode',
        'command',
        'schedule',
        'enabled',
        'concurrency_policy',
        'timezone',
      ],
    ),
  })
}

export function alertRequestCommand(
  client: string,
  app: string,
  req: CreateAlertRuleRequest,
): CommandResult {
  return alertRuleCommand(client, {
    app,
    name: req.name,
    kind: req.kind,
    metric: req.metric,
    comparator: req.comparator,
    threshold: req.threshold,
    forDuration: req.for_duration,
    restartCountThreshold: req.restart_count_threshold,
    restartWindow: req.restart_window,
    channelId: req.channel_id,
    database: req.resource_id?.startsWith('database:')
      ? req.resource_id.slice('database:'.length)
      : undefined,
    disabled: !req.enabled,
    notes: leftOver(req, [
      ...(req.resource_id?.startsWith('database:') ? ['resource_id'] : []),
      'name',
      'kind',
      'metric',
      'comparator',
      'threshold',
      'for_duration',
      'restart_count_threshold',
      'restart_window',
      'channel_id',
      'enabled',
    ]),
  })
}

// ref: 08ca6384997b
