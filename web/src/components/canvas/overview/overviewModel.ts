import type { CoverageRow } from '../../../types/backupCoverage'
import type { NodeAllocation } from '../../../types/placementDecision'
import type { ProjectTopologyNode } from '../../../types/projectTopology'
import {
  capacityOf,
  type CapacityKind,
  type RegionZone,
  type ZoneRisk,
  type ZoneWorkload,
} from '../zones/zoneModel'

export type BackupBucket = 'verified' | 'unverified' | 'failing' | 'missing'

export const BACKUP_BUCKETS: readonly BackupBucket[] = [
  'verified',
  'unverified',
  'failing',
  'missing',
]

// Coverage rows that belong to this project; scratch volumes are not worth a warning.
export function projectCoverage(
  rows: readonly CoverageRow[],
  workloads: readonly ZoneWorkload[],
): CoverageRow[] {
  const apps = new Set(
    workloads.filter((w) => w.kind === 'app').map((w) => w.name),
  )
  const dbs = new Set(
    workloads.filter((w) => w.kind === 'database').map((w) => w.name),
  )
  return rows.filter(
    (r) =>
      !r.scratch &&
      (r.kind === 'database' ? dbs.has(r.name) : apps.has(r.app_name ?? '')),
  )
}

export function backupBucket(row: CoverageRow): BackupBucket {
  if (row.state === 'verified') return 'verified'
  if (row.state === 'failing') return 'failing'
  return row.state === 'unverified' ? 'unverified' : 'missing'
}

export function backupCounts(rows: readonly CoverageRow[]) {
  const out: Record<BackupBucket, number> = {
    verified: 0,
    unverified: 0,
    failing: 0,
    missing: 0,
  }
  for (const r of rows) out[backupBucket(r)] += 1
  return out
}

// Adds what the servers view does not flag: volume backups, failed deploys and broken domains.
export function overviewRisks(
  base: readonly ZoneRisk[],
  rows: readonly CoverageRow[],
  failedApps: readonly string[],
  nodes: readonly ProjectTopologyNode[],
): ZoneRisk[] {
  const failed = new Set(failedApps)
  const out: ZoneRisk[] = base.filter(
    (r) => !(r.id === 'workload' && failed.has(r.name)),
  )
  for (const name of failed)
    out.push({
      key: `deploy:${name}`,
      id: 'deployFailed',
      name,
      workload: 'app',
    })
  for (const r of rows) {
    if (r.kind !== 'volume') continue
    if (r.state !== 'failing' && r.state !== 'unprotected') continue
    out.push({
      key: `volume:${r.app_name ?? ''}:${r.name}`,
      id: r.state === 'failing' ? 'volumeBackupFailing' : 'volumeNoBackups',
      name: r.name,
    })
  }
  for (const n of nodes) {
    if (n.kind !== 'domain' || n.status?.variant !== 'destructive') continue
    out.push({ key: n.id, id: 'domain', name: n.label })
  }
  return out
}

export interface RegionCapacity {
  kind: CapacityKind
  percent: number
}

// The fullest server per measure, so one hot machine is never averaged away.
export function regionCapacity(
  region: RegionZone,
  allocations: readonly NodeAllocation[],
): RegionCapacity[] {
  const worst = new Map<CapacityKind, number>()
  for (const s of region.servers) {
    const allocation = allocations.find((a) => a.node_id === s.id)
    for (const c of capacityOf(s, allocation))
      worst.set(c.kind, Math.max(worst.get(c.kind) ?? 0, c.percent))
  }
  return [...worst.entries()].map(([kind, percent]) => ({ kind, percent }))
}

// ref: 87302661559a
