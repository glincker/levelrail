import type { NasHealth } from '../../queries/nas'
import type { NetworkDevice } from '../../queries/networkDevices'
import type { NodeResource } from '../../types/nodeDetail'
import { overallLevel, type NasLevel } from '../nas/nasModel'

export interface NasUnit {
  host: string
  monitored: boolean
  health?: NasHealth
  failed: boolean
}

export function nasUnitLevel(unit: NasUnit): NasLevel {
  return unit.monitored ? overallLevel(unit.health, unit.failed) : 'unknown'
}

export function deviceLevel(device: NetworkDevice): NasLevel {
  if (device.cert_status === 'expired') return 'critical'
  if (device.status === 'offline' || device.cert_status) return 'warning'
  return device.status === 'online' ? 'ok' : 'unknown'
}

export function nodeLevel(node: NodeResource): NasLevel {
  if (node.status === 'offline') return 'critical'
  if (node.status === 'pending') return 'unknown'
  // Cordon lives in schedulable; the status value is never set.
  return node.status === 'cordoned' || !node.schedulable ? 'warning' : 'ok'
}

export type Fix =
  | { kind: 'nas'; host: string }
  | { kind: 'backupTarget' }
  | { kind: 'server'; id: string }
  | { kind: 'device'; url: string }

export interface Problem {
  id: string
  severity: 'critical' | 'warning'
  subject: string
  key:
    | 'systemPartition'
    | 'disk'
    | 'volume'
    | 'volumeState'
    | 'noRedundancy'
    | 'nasReported'
    | 'unreachable'
    | 'notMonitored'
    | 'serverOffline'
    | 'serverCordoned'
    | 'serverPending'
    | 'deviceOffline'
    | 'deviceCertExpired'
    | 'deviceCertExpiring'
  values?: Record<string, string | number>
  fix: Fix
}

export function nasProblems(unit: NasUnit): Problem[] {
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
    // A broken volume must not read as merely full.
    const key = v.status === 'normal' ? 'volume' : 'volumeState'
    out.push(
      make(
        key,
        v.level,
        { volume: v.name, percent: v.used_percent, status: v.status },
        `:${v.name}`,
      ),
    )
  }
  if (
    out.length === 0 &&
    (health.status === 'critical' || health.status === 'warning')
  ) {
    out.push(make('nasReported', health.status))
  }
  if (health.disks.length === 1) {
    out.push({
      ...make('noRedundancy', 'warning'),
      fix: { kind: 'backupTarget' },
    })
  }
  return out
}

export function nodeProblems(node: NodeResource): Problem[] {
  const level = nodeLevel(node)
  if (level === 'ok') return []
  return [
    {
      id: `server:${node.id}`,
      severity: level === 'critical' ? 'critical' : 'warning',
      subject: node.name,
      key:
        level === 'critical'
          ? 'serverOffline'
          : level === 'warning'
            ? 'serverCordoned'
            : 'serverPending',
      fix: { kind: 'server', id: node.id },
    },
  ]
}

export function deviceProblems(device: NetworkDevice): Problem[] {
  const fix: Fix = { kind: 'device', url: device.admin_url ?? '' }
  const out: Problem[] = []
  if (device.status === 'offline') {
    out.push({
      id: `device:${device.id}`,
      severity: 'warning',
      subject: device.name,
      key: 'deviceOffline',
      fix,
    })
  }
  if (device.cert_status) {
    const expired = device.cert_status === 'expired'
    out.push({
      id: `device:${device.id}:cert`,
      severity: expired ? 'critical' : 'warning',
      subject: device.name,
      key: expired ? 'deviceCertExpired' : 'deviceCertExpiring',
      values: { date: device.cert_expires_at?.slice(0, 10) ?? '' },
      fix,
    })
  }
  return out
}

const LEVEL_RANK: Record<NasLevel, number> = {
  critical: 0,
  warning: 1,
  unknown: 2,
  ok: 3,
}

/** Trouble first, so a capped shelf never hides it. */
export function byTrouble<T>(items: T[], level: (item: T) => NasLevel): T[] {
  return [...items].sort((a, z) => LEVEL_RANK[level(a)] - LEVEL_RANK[level(z)])
}

// ref: 94fbdd1ed0a3
