import type { DeployAttempt } from '../types/deployAttempt'
import type { DeployPhases } from '../queries/deployPhases'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
} from '../types/projectTopology'

const REDIS_FAMILY = new Set(['redis', 'keydb', 'dragonfly', 'valkey'])
const PREFIX: Record<string, string> = {
  meilisearch: 'MEILISEARCH',
  qdrant: 'QDRANT',
  typesense: 'TYPESENSE',
  memcached: 'MEMCACHED',
  dynamodb: 'DYNAMODB',
  nats: 'NATS',
  rabbitmq: 'RABBITMQ',
}

// Mirrors database.ConventionalEnvVar for the url field, so the confirm prefills the name the server would pick.
export function connectEnvVar(engine: string | undefined): string {
  const e = (engine ?? '').toLowerCase()
  if (e === 'memcached') return 'MEMCACHED_SERVERS'
  if (e === 'dynamodb') return 'DYNAMODB_ENDPOINT'
  if (e === 'valkey') return 'VALKEY_URL'
  if (REDIS_FAMILY.has(e)) return 'REDIS_URL'
  const prefix = PREFIX[e]
  return prefix ? `${prefix}_URL` : 'DATABASE_URL'
}

// The strip draws only for a live, failed or held deploy; a quiet success needs no foot or offset.
export const stripVisible = (s: CanvasDeployState | undefined): boolean =>
  !!s && (!!s.runningId || s.failed || s.awaitingApproval)

// App-to-app wires carry the target's internal URL in an env var like WIKI_URL.
export const serviceRefEnvVar = (target: string) =>
  `${target.toUpperCase().replace(/[^A-Z0-9]/g, '_')}_URL`

export const ENV_VAR_RE = /^[A-Za-z_][A-Za-z0-9_]*$/
export const HOSTNAME_RE =
  /^(?=.{1,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$/

export interface CanvasDeployState {
  // Running attempt id, for the stage strip.
  runningId?: string
  failed: boolean
  // When the newest finished attempt failed, so logs open around that time.
  failedAt?: string
  // Newest succeeded attempt before the failure, the rollback target.
  rollbackTo?: string
  // A deploy held for approval, so the strip says so instead of looking idle.
  awaitingApproval: boolean
  // When the newest succeeded attempt finished.
  lastDeployAt?: string
  // One line cause of the failed attempt, so the card says why without opening logs.
  cause?: string
}

// Attempts come newest first; lifecycle rows (restart, stop) are not deploys.
const LIFECYCLE = new Set(['restart', 'start', 'stop'])

const firstLine = (text: string | undefined) =>
  text
    ?.split('\n')
    .find((l) => l.trim() !== '')
    ?.trim() || undefined

export function deployState(
  attempts: readonly DeployAttempt[] | undefined,
): CanvasDeployState | undefined {
  const rows = (attempts ?? []).filter(
    (a) => !(a.source && LIFECYCLE.has(a.source)),
  )
  if (rows.length === 0) return undefined
  const running = rows.find((a) => a.status === 'running')
  const newest = rows.find(
    (a) => a.status !== 'queued' && a.status !== 'running',
  )
  const failed = newest?.status === 'failed'
  const good = failed
    ? rows.find((a) => a.status === 'succeeded' && a.id !== newest.id)
    : undefined
  const lastOk = rows.find((a) => a.status === 'succeeded')
  return {
    runningId: running?.id,
    awaitingApproval:
      !running && rows.some((a) => a.status === 'awaiting_approval'),
    lastDeployAt: lastOk
      ? (lastOk.finished_at ?? lastOk.started_at)
      : undefined,
    failed,
    failedAt: failed ? (newest.finished_at ?? newest.started_at) : undefined,
    cause: failed
      ? firstLine(newest.failure?.cause ?? newest.error)
      : undefined,
    rollbackTo: good?.id,
  }
}

export type StageKey = 'build' | 'health' | 'live'
export type StageStatus = 'pending' | 'running' | 'done' | 'failed' | 'skipped'
export const STAGES: readonly StageKey[] = ['build', 'health', 'live']

const STAGE_OF: Record<DeployPhases['phases'][number]['phase'], StageKey> = {
  upload: 'build',
  install: 'build',
  build: 'build',
  export_image: 'build',
  health_check: 'health',
  cutover: 'live',
}

// Folds the six server phases into the three steps a node card has room for.
export function foldStages(
  phases: DeployPhases | undefined,
): Record<StageKey, StageStatus> {
  const out: Record<StageKey, StageStatus> = {
    build: 'pending',
    health: 'pending',
    live: 'pending',
  }
  if (!phases) return out
  for (const key of STAGES) {
    const rows = phases.phases.filter((p) => STAGE_OF[p.phase] === key)
    if (rows.length === 0) continue
    if (rows.some((p) => p.status === 'failed')) out[key] = 'failed'
    else if (rows.some((p) => p.status === 'running')) out[key] = 'running'
    else if (rows.every((p) => p.status === 'skipped')) out[key] = 'skipped'
    else if (rows.every((p) => p.status === 'done' || p.status === 'skipped'))
      out[key] = 'done'
  }
  return out
}

// A failing node plus the domains that route to it; their rails turn red.
export function failingPath(
  nodes: readonly ProjectTopologyNode[],
  edges: readonly ProjectTopologyEdge[],
  isFailing: (n: ProjectTopologyNode) => boolean,
): ReadonlySet<string> {
  const out = new Set<string>()
  for (const n of nodes) {
    if (!n.draft && !n.removed && isFailing(n)) out.add(n.id)
  }
  if (out.size === 0) return out
  for (const e of edges) {
    if (e.kind === 'routing' && out.has(e.to)) out.add(e.from)
  }
  return out
}

const WINDOW_MIN = Number(
  import.meta.env.VITE_CANVAS_FAILURE_LOG_WINDOW_MIN ?? 5,
)

// Log search window around a failure: a few minutes before, one after.
export function failureWindow(
  at: string | undefined,
  now = Date.now(),
): { from: string; to: string } {
  const t = at ? Date.parse(at) : NaN
  const center = Number.isFinite(t) ? t : now
  return {
    from: new Date(center - WINDOW_MIN * 60_000).toISOString(),
    to: new Date(center + 60_000).toISOString(),
  }
}

// Default host for a new domain: the app name under the suffix the project already uses.
export function suggestHost(
  app: string,
  domainLabels: readonly string[],
): string {
  const slug = app.toLowerCase().replace(/[^a-z0-9-]/g, '-')
  const suffix = domainLabels
    .map((d) => d.split('.').slice(1).join('.'))
    .find((s) => s.includes('.'))
  return suffix ? `${slug}.${suffix}` : `${slug}.example.com`
}

// ref: ad195945d673
