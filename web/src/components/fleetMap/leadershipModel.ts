import type { CoverageRow } from '../../types/backupCoverage'
import type { Deployment } from '../../types/deployment'
import type { NodeMove } from '../../types/nodeMoves'
import type { UsageNodeInfo } from '../../types/usage'
import {
  serverHealth,
  zoneRisks,
  type ZoneRisk,
  type ZoneServer,
} from '../canvas/zones/zoneModel'
import type { FleetEntry } from './fleetMapModel'

const ADDRESS = /^(\d{1,3}([.-]\d{1,3}){3}|[0-9a-f]*:[0-9a-f:]+)$|^ip-\d/i

// Leadership readers get no addresses, even when a server was named after one.
export function plainServers(
  servers: readonly ZoneServer[],
  fallback: (index: number) => string,
): ZoneServer[] {
  return servers.map((s, i) =>
    ADDRESS.test(s.name) ? { ...s, name: fallback(i + 1) } : s,
  )
}

export function leadershipRisks(
  servers: readonly ZoneServer[],
  shown: readonly FleetEntry[],
  coverage: readonly CoverageRow[],
  placement: readonly ZoneRisk[],
): ZoneRisk[] {
  const apps = new Set(shown.filter((w) => w.kind === 'app').map((w) => w.name))
  const volumes = new Map<string, ZoneRisk>()
  // Named after the app: a volume name means nothing to this reader.
  for (const r of coverage) {
    const app = r.app_name ?? ''
    if (r.kind !== 'volume' || r.scratch || !apps.has(app)) continue
    if (r.state !== 'failing' && r.state !== 'unprotected') continue
    const id = r.state === 'failing' ? 'volumeBackupFailing' : 'volumeNoBackups'
    volumes.set(`${id}:${app}`, { key: `${id}:${app}`, id, name: app })
  }
  return [...zoneRisks(servers, coverage), ...volumes.values(), ...placement]
}

export function serversOnline(servers: readonly ZoneServer[]): number {
  return servers.filter((s) =>
    ['healthy', 'attention', 'cordoned'].includes(serverHealth(s)),
  ).length
}

// Amount is null when no server has a price, never zero.
export function monthlyCost(nodes: readonly UsageNodeInfo[]) {
  const priced = nodes.filter((n) => n.priced)
  return {
    amount: priced.length
      ? priced.reduce((sum, n) => sum + n.monthly_price, 0)
      : null,
    unpriced: nodes.length - priced.length,
  }
}

export type ChangeKind =
  'updated' | 'updateFailed' | 'rolledBack' | 'moved' | 'moving' | 'moveFailed'

export interface FleetChange {
  key: string
  kind: ChangeKind
  name: string
  workload: 'app' | 'database'
  at: string
}

const DEPLOY_KIND: Partial<Record<Deployment['status'], ChangeKind>> = {
  ready: 'updated',
  superseded: 'updated',
  failed: 'updateFailed',
  refused: 'updateFailed',
  rolled_back: 'rolledBack',
}

const MOVE_KIND: Record<NodeMove['status'], ChangeKind> = {
  running: 'moving',
  succeeded: 'moved',
  failed: 'moveFailed',
  rolled_back: 'moveFailed',
}

// Newest first, one line per resource and outcome.
export function fleetChanges(
  deployments: readonly Deployment[],
  moves: readonly NodeMove[],
  shown: readonly FleetEntry[],
  since: number,
): FleetChange[] {
  const visible = new Set(shown.map((w) => `${w.kind}:${w.name}`))
  const all: FleetChange[] = []
  const add = (
    workload: FleetChange['workload'],
    name: string,
    kind: ChangeKind | undefined,
    at: string,
  ) => {
    if (!kind || !visible.has(`${workload}:${name}`)) return
    if (new Date(at).getTime() < since) return
    all.push({ key: `${kind}:${workload}:${name}`, kind, name, workload, at })
  }
  for (const d of deployments)
    add('app', d.app, DEPLOY_KIND[d.status], d.started_at)
  for (const m of moves)
    add(m.kind, m.resource, MOVE_KIND[m.status], m.started_at)
  all.sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime())
  const seen = new Set<string>()
  return all.filter((c) => !seen.has(c.key) && seen.add(c.key))
}

// ref: 8d12174cd3a0
