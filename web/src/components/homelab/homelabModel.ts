import type { BackupsSummary } from '../../queries/fleetSummaries'
import type { NasHealth } from '../../queries/nas'
import type { NodeResource } from '../../types/nodeDetail'
import { overallLevel, type NasLevel } from '../nas/nasModel'

export type DeviceKind = 'router' | 'switch' | 'accessPoint' | 'iot'

export interface NetworkDevice {
  id: string
  name: string
  kind: DeviceKind
  ip: string
  online: boolean
}

export interface NasUnit {
  host: string
  monitored: boolean
  health?: NasHealth
  failed: boolean
}

export function nasUnitLevel(unit: NasUnit): NasLevel {
  return unit.monitored ? overallLevel(unit.health, unit.failed) : 'unknown'
}

export function nodeLevel(node: NodeResource): NasLevel {
  if (node.status === 'online') return 'ok'
  if (node.status === 'offline') return 'critical'
  return node.status === 'cordoned' ? 'warning' : 'unknown'
}

export type Fix =
  | { kind: 'nas'; host: string }
  | { kind: 'backupTarget' }
  | { kind: 'backups' }
  | { kind: 'server'; id: string }
  | { kind: 'device'; ip: string }

export interface Problem {
  id: string
  severity: 'critical' | 'warning'
  subject: string
  key:
    | 'systemPartition'
    | 'disk'
    | 'volume'
    | 'noRedundancy'
    | 'nasReported'
    | 'unreachable'
    | 'notMonitored'
    | 'serverOffline'
    | 'serverCordoned'
    | 'serverPending'
    | 'deviceOffline'
    | 'backupFailing'
    | 'backupNever'
    | 'backupUnprotected'
  values?: Record<string, string | number>
  fix: Fix
}

function nasProblems(unit: NasUnit): Problem[] {
  const { host, health } = unit
  const fix: Fix = { kind: 'nas', host }
  const make = (
    key: Problem['key'],
    severity: Problem['severity'],
    values?: Problem['values'],
    suffix = '',
  ): Problem => ({
    id: `nas:${host}:${key}${suffix}`,
    severity,
    subject: host,
    key,
    values,
    fix,
  })
  if (!unit.monitored) return [make('notMonitored', 'warning')]
  if (unit.failed || (health && !health.reachable)) {
    return [make('unreachable', 'warning')]
  }
  if (!health) return []
  const out: Problem[] = []
  for (const d of health.disks) {
    if (d.level !== 'critical' && d.level !== 'warning') continue
    const key =
      d.status === 'system_partition_failed' ? 'systemPartition' : 'disk'
    out.push(
      make(key, d.level, { disk: d.name, status: d.status }, `:${d.name}`),
    )
  }
  for (const v of health.volumes) {
    if (v.level !== 'critical' && v.level !== 'warning') continue
    out.push(
      make(
        'volume',
        v.level,
        { volume: v.name, percent: v.used_percent },
        `:${v.name}`,
      ),
    )
  }
  if (
    out.length === 0 &&
    (health.status === 'critical' || health.status === 'warning')
  ) {
    out.push(
      make('nasReported', health.status, {
        detail: health.problems[0] ?? health.status,
      }),
    )
  }
  if (health.disks.length === 1) {
    out.push({
      ...make('noRedundancy', 'warning'),
      fix: { kind: 'backupTarget' },
    })
  }
  return out
}

export function findProblems(input: {
  nas: NasUnit[]
  nodes: NodeResource[]
  devices: NetworkDevice[]
  backups?: BackupsSummary
}): Problem[] {
  const out = input.nas.flatMap(nasProblems)
  for (const node of input.nodes) {
    if (node.status === 'online') continue
    const key =
      node.status === 'offline'
        ? 'serverOffline'
        : node.status === 'cordoned'
          ? 'serverCordoned'
          : 'serverPending'
    out.push({
      id: `server:${node.id}`,
      severity: node.status === 'offline' ? 'critical' : 'warning',
      subject: node.name,
      key,
      fix: { kind: 'server', id: node.id },
    })
  }
  for (const d of input.devices.filter((x) => !x.online)) {
    out.push({
      id: `device:${d.id}`,
      severity: 'warning',
      subject: d.name,
      key: 'deviceOffline',
      fix: { kind: 'device', ip: d.ip },
    })
  }
  const b = input.backups
  const backup = (
    key: Problem['key'],
    severity: Problem['severity'],
    count: number,
  ) => {
    if (count > 0) {
      out.push({
        id: key,
        severity,
        subject: '',
        key,
        values: { count },
        fix: { kind: 'backups' },
      })
    }
  }
  if (b) {
    backup('backupFailing', 'critical', b.failing)
    backup('backupNever', 'warning', b.never_ran)
    backup('backupUnprotected', 'warning', b.unprotected)
  }
  return out.sort(
    (a, z) =>
      Number(z.severity === 'critical') - Number(a.severity === 'critical'),
  )
}

// ref: 94fbdd1ed0a3
