import type { BrandIconName } from '@/components/BrandIcon'
import type { CoverageRow } from '../../../types/backupCoverage'
import type { FleetResourceUsage } from '../../../types/fleetResourceUsage'
import type { NodeResource } from '../../../types/nodeDetail'
import type { ProjectTopologyStatus } from '../../../types/projectTopology'
import type { NodeAllocation } from '../../../types/placementDecision'

export type WorkloadKind = 'app' | 'database'

export interface ZoneWorkload {
  kind: WorkloadKind
  name: string
  status?: ProjectTopologyStatus
  brand?: BrandIconName | null
  // Empty or "local" means the control plane server.
  nodeId: string
}

export type ServerHealth =
  'healthy' | 'attention' | 'cordoned' | 'offline' | 'pending' | 'unknown'

export interface ZoneServer {
  id: string
  name: string
  isLocal: boolean
  // Absent when the node list cannot describe this server.
  node?: NodeResource
  workloads: ZoneWorkload[]
  usage?: FleetResourceUsage['nodes'][number]
  // Workloads placed here by other projects.
  otherCount: number
}

export interface RegionZone {
  region: string
  servers: ZoneServer[]
}

export interface ProviderZone {
  provider: string
  regions: RegionZone[]
}

export function serverHealth(server: ZoneServer): ServerHealth {
  const n = server.node
  // The control plane host has no node row until mesh is on; it answered us, so it is up.
  if (!n) return server.isLocal ? 'healthy' : 'unknown'
  if (n.status === 'offline') return 'offline'
  if (n.status === 'pending') return 'pending'
  if (n.failure || n.provider_warning) return 'attention'
  if (!n.schedulable) return 'cordoned'
  return 'healthy'
}

// A move button is only worth showing when some other server can take work.
export function hasMoveTarget(
  servers: readonly ZoneServer[],
  sourceId: string,
): boolean {
  return servers.some(
    (s) =>
      s.id !== sourceId &&
      s.node?.status === 'online' &&
      s.node.schedulable === true,
  )
}

export function buildServers(
  nodes: readonly NodeResource[],
  workloads: readonly ZoneWorkload[],
  usage: FleetResourceUsage['nodes'] = [],
  // Apps and databases of every project on the control plane host.
  localTotal = 0,
): ZoneServer[] {
  const servers: ZoneServer[] = nodes.map((node) => ({
    id: node.id,
    name: node.name,
    isLocal: node.is_local,
    node,
    workloads: [],
    otherCount: 0,
  }))
  const byId = new Map(servers.map((s) => [s.id, s]))
  let local = servers.find((s) => s.isLocal)
  const host = usage.find((u) => u.is_local)
  if (!local && host) {
    local = {
      id: host.node_id,
      name: host.name,
      isLocal: true,
      workloads: [],
      otherCount: 0,
    }
    byId.set(local.id, local)
    servers.push(local)
  }
  for (const w of workloads) {
    const isLocal = w.nodeId === '' || w.nodeId === 'local'
    let server = byId.get(w.nodeId) ?? (isLocal ? local : undefined)
    if (!server) {
      server = {
        id: isLocal ? '' : w.nodeId,
        name: isLocal ? '' : w.nodeId,
        isLocal,
        workloads: [],
        otherCount: 0,
      }
      byId.set(server.id, server)
      servers.push(server)
      if (isLocal) local = server
    }
    server.workloads.push(w)
  }
  for (const s of servers) {
    s.workloads.sort((a, b) => a.name.localeCompare(b.name))
    s.usage = usage.find((u) => (s.isLocal ? u.is_local : u.node_id === s.id))
    const total = s.node?.resource_count ?? (s.isLocal ? localTotal : 0)
    s.otherCount = Math.max(0, total - s.workloads.length)
  }
  return servers
}

// Provider then region, unlabeled ones last so named clouds lead.
export function groupByCloud(servers: readonly ZoneServer[]): ProviderZone[] {
  const providers = new Map<string, Map<string, ZoneServer[]>>()
  for (const s of servers) {
    const provider = (s.node?.provider ?? '').toLowerCase()
    const region = s.node?.region ?? ''
    const regions = providers.get(provider) ?? new Map<string, ZoneServer[]>()
    providers.set(provider, regions)
    regions.set(region, [...(regions.get(region) ?? []), s])
  }
  const order = (a: string, b: string) =>
    a === b ? 0 : a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)
  return [...providers.entries()]
    .sort(([a], [b]) => order(a, b))
    .map(([provider, regions]) => ({
      provider,
      regions: [...regions.entries()]
        .sort(([a], [b]) => order(a, b))
        .map(([region, list]) => ({
          region,
          servers: [...list].sort((a, b) => a.name.localeCompare(b.name)),
        })),
    }))
}

// Percent of allocatable already requested; null when the node never reported it.
export function usedPercent(
  allocation: NodeAllocation | undefined,
  dimension: 'cpu' | 'memory',
): number | null {
  const d = allocation?.dimensions.find((x) => x.name === dimension)
  if (!d || d.allocatable === null || d.allocatable <= 0) return null
  return Math.round((d.requested / d.allocatable) * 100)
}

export type CapacityKind = 'cpu' | 'memory' | 'disk'

export interface Capacity {
  kind: CapacityKind
  percent: number
  // Bytes, only for measured usage.
  used?: number
  total?: number
}

// Measured memory and disk, else what placement has reserved. Never guessed.
export function capacityOf(
  server: ZoneServer,
  allocation: NodeAllocation | undefined,
): Capacity[] {
  const out: Capacity[] = []
  const cpu = usedPercent(allocation, 'cpu')
  if (cpu !== null) out.push({ kind: 'cpu', percent: cpu })
  const u = server.usage
  const memTotal = u?.memory_total_bytes
  if (memTotal && u?.memory_available_bytes !== undefined) {
    const used = memTotal - u.memory_available_bytes
    const percent = Math.round((used / memTotal) * 100)
    out.push({ kind: 'memory', percent, used, total: memTotal })
  } else {
    const mem = usedPercent(allocation, 'memory')
    if (mem !== null) out.push({ kind: 'memory', percent: mem })
  }
  const diskTotal = u?.disk_total_bytes
  if (diskTotal && u?.disk_used_bytes !== undefined) {
    const used = u.disk_used_bytes
    const percent = Math.round((used / diskTotal) * 100)
    out.push({ kind: 'disk', percent, used, total: diskTotal })
  }
  return out
}

const WARN_PERCENT = Number(import.meta.env.VITE_CAPACITY_WARN_PERCENT) || 80
const DANGER_PERCENT =
  Number(import.meta.env.VITE_CAPACITY_DANGER_PERCENT) || 90

export function capacityTone(percent: number) {
  if (percent >= DANGER_PERCENT) return 'danger'
  return percent >= WARN_PERCENT ? 'warning' : 'neutral'
}

export interface ZoneRisk {
  key: string
  // Translation key under zones.risk.
  id: string
  name: string
  percent?: number
  replicas?: number
  workload?: WorkloadKind
  serverId?: string
  // On the control plane host, where disk cleanup applies.
  local?: boolean
}

export function zoneRisks(
  servers: readonly ZoneServer[],
  coverage: readonly CoverageRow[],
): ZoneRisk[] {
  const out: ZoneRisk[] = []
  for (const s of servers) {
    const serverId = s.node?.id
    if (['offline', 'attention'].includes(serverHealth(s)))
      out.push({
        key: `server:${s.id}`,
        id: 'server',
        name: s.name,
        serverId,
      })
    for (const c of capacityOf(s, undefined)) {
      if (c.percent < WARN_PERCENT) continue
      out.push({
        key: `${c.kind}:${s.id}`,
        id: c.kind,
        name: s.name,
        percent: c.percent,
        serverId,
        ...(c.kind === 'disk' && s.isLocal ? { local: true } : {}),
      })
    }
    for (const w of s.workloads) {
      const base = { name: w.name, workload: w.kind }
      if (w.status?.variant === 'destructive')
        out.push({ ...base, key: `down:${w.kind}:${w.name}`, id: 'workload' })
      if (w.kind !== 'database') continue
      const row = coverage.find(
        (c) => c.kind === 'database' && c.name === w.name,
      )
      if (row?.state === 'unprotected' || row?.state === 'failing')
        out.push({
          ...base,
          key: `backup:${w.name}`,
          id: row.state === 'failing' ? 'backupFailing' : 'noBackups',
        })
    }
  }
  return out
}

// ref: 75cff5233efa
