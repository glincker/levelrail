import type { AppKind, AppListEntry } from '../types/appDetail'
import type { AppMetricsSummary } from '../types/appsMetrics'
import type { DatabaseListEntry } from '../types/databaseDetail'
import type { DeployAttempt, DeployAttemptSource } from '../types/deployAttempt'
import type { Tone } from '@/components/kit/tone'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
  ProjectTopologyNodeFacts,
  ProjectTopologyNodeKind,
} from '../types/projectTopology'

// Everything a node card shows beyond its label, read from existing list endpoints only.
export interface CanvasNodeFacts {
  appKind?: AppKind
  replicas?: number
  buildSeconds?: number
  ratePerSec?: number
  errorRate?: number
  engine?: string
  version?: string
  // Null means the database has no backup schedule.
  backupSchedule?: string | null
  volumeLabel?: string
  routesTo?: string
}

export type CanvasFactsMap = ReadonlyMap<string, CanvasNodeFacts>

const NO_BUILD: ReadonlySet<DeployAttemptSource> = new Set([
  'image',
  'restart',
  'start',
  'stop',
  'auto_rollback',
  'promote',
  'clone',
])

// Newest finished build (attempts come newest first); image and lifecycle rows have no build step.
export function buildSeconds(
  attempts: readonly DeployAttempt[] | undefined,
): number | undefined {
  const a = attempts?.find(
    (x) => x.finished_at && !(x.source && NO_BUILD.has(x.source)),
  )
  if (!a?.finished_at) return undefined
  const ms = Date.parse(a.finished_at) - Date.parse(a.started_at)
  return Number.isFinite(ms) && ms >= 0 ? Math.round(ms / 1000) : undefined
}

export function formatDuration(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  const m = Math.floor(seconds / 60)
  const s = seconds % 60
  return s === 0 ? `${m}m` : `${m}m ${s}s`
}

export function formatRate(perSec: number): string {
  if (perSec >= 100) return Math.round(perSec).toString()
  if (perSec >= 10) return perSec.toFixed(0)
  return perSec.toFixed(1)
}

export function nodeFacts({
  nodes,
  edges,
  apps,
  databases,
  metrics,
  attempts,
}: {
  nodes: readonly ProjectTopologyNode[]
  edges: readonly ProjectTopologyEdge[]
  apps: readonly AppListEntry[]
  databases: readonly DatabaseListEntry[]
  metrics: readonly AppMetricsSummary[]
  attempts: Readonly<Record<string, DeployAttempt[] | undefined>>
}): Map<string, CanvasNodeFacts> {
  const appBy = new Map(apps.map((a) => [a.name, a]))
  const dbBy = new Map(databases.map((d) => [d.name, d]))
  const metricBy = new Map(metrics.map((m) => [m.name, m]))
  const labelBy = new Map(nodes.map((n) => [n.id, n]))
  const out = new Map<string, CanvasNodeFacts>()
  for (const n of nodes) {
    if (n.kind === 'app') {
      const a = appBy.get(n.label)
      const m = metricBy.get(n.label)
      out.set(n.id, {
        appKind: a?.app_kind,
        replicas: a?.summary?.replicas ?? a?.replicas,
        buildSeconds: buildSeconds(attempts[n.label]),
        ratePerSec: m?.has_traffic ? m.rate_per_sec : undefined,
        errorRate: m?.has_traffic ? m.error_rate_5xx : undefined,
      })
    } else if (n.kind === 'database') {
      const d = dbBy.get(n.label)
      const vol = edges.find(
        (e) =>
          e.kind === 'volume_attachment' &&
          e.from === n.id &&
          labelBy.get(e.to)?.kind === 'volume',
      )
      out.set(n.id, {
        engine: d?.engine ?? n.engine,
        version: d?.version,
        backupSchedule: d ? (d.backup_schedule ?? null) : undefined,
        volumeLabel: vol ? labelBy.get(vol.to)?.label : undefined,
      })
    } else if (n.kind === 'domain') {
      const route = edges.find((e) => e.kind === 'routing' && e.from === n.id)
      out.set(n.id, {
        routesTo: route ? labelBy.get(route.to)?.label : undefined,
      })
    }
  }
  return out
}

// Rails carry the traffic of the app they lead into; no metrics means a static rail.
export function railTraffic(
  edge: ProjectTopologyEdge,
  facts: CanvasFactsMap,
): { rate: number; errorRate: number } | null {
  if (
    edge.kind !== 'routing' &&
    edge.kind !== 'depends_on' &&
    edge.kind !== 'egress_allow' &&
    edge.kind !== 'load_balances'
  ) {
    return null
  }
  const f = facts.get(edge.to)
  if (f?.ratePerSec === undefined || f.ratePerSec <= 0) return null
  return { rate: f.ratePerSec, errorRate: f.errorRate ?? 0 }
}
export interface TopologyStatus {
  tone: Tone
  text: string
}

const OK_RESULT = /^(success|succeeded|ok|passed|healthy)$/i
const BAD_RESULT = /(fail|error|expired)/i

// Status line for kinds without a reconciler health: certificate or last run state.
export function topologyStatus(
  kind: ProjectTopologyNodeKind,
  f: ProjectTopologyNodeFacts | undefined,
  t: (key: string, opts?: Record<string, unknown>) => string,
): TopologyStatus | null {
  if (!f) return null
  if (kind === 'ingress' || kind === 'domain') {
    const state = kind === 'ingress' ? f.state : f.cert_status
    if (!state) return null
    const tone: Tone =
      state === 'healthy'
        ? 'success'
        : state === 'expired'
          ? 'danger'
          : 'warning'
    return { tone, text: t(`status.cert.${state}`) }
  }
  if ((kind === 'cron' || kind === 'pipeline') && f.last_result) {
    const tone: Tone = OK_RESULT.test(f.last_result)
      ? 'success'
      : BAD_RESULT.test(f.last_result)
        ? 'danger'
        : 'neutral'
    return { tone, text: t('status.lastRun', { result: f.last_result }) }
  }
  return null
}

// ref: a6d49a18b62c
