import type { FleetAuditResource } from './useFleetAudit'

export type FindingKind =
  | 'port_conflict'
  | 'no_memory_limit'
  | 'no_health_check'
  | 'floating_image_tag'
  | 'single_replica'

export type Severity = 'high' | 'medium' | 'low'

export interface Finding {
  key: string
  app: string
  kind: FindingKind
  severity: Severity
  detail: string
}

const SEVERITY_RANK: Record<Severity, number> = { high: 0, medium: 1, low: 2 }

// The API returns lists per check; one flat, severity sorted list reads faster.
export function toFindings(a: FleetAuditResource): Finding[] {
  const out: Finding[] = []
  for (const p of a.host_ports) {
    if (!p.conflict) continue
    const where = p.node ? `${p.node} ` : ''
    out.push({
      key: `port:${p.app}:${where}${String(p.host_port)}/${p.protocol}`,
      app: p.app,
      kind: 'port_conflict',
      severity: 'high',
      detail: `${where}${String(p.host_port)}/${p.protocol}`,
    })
  }
  const lists: [FindingKind, Severity, string[]][] = [
    ['no_memory_limit', 'medium', a.no_memory_limit],
    ['no_health_check', 'medium', a.no_health_check],
    ['floating_image_tag', 'medium', a.floating_image_tag],
    ['single_replica', 'low', a.single_replica],
  ]
  for (const [kind, severity, apps] of lists) {
    for (const app of apps) {
      out.push({ key: `${kind}:${app}`, app, kind, severity, detail: '' })
    }
  }
  return out.sort(
    (x, y) =>
      SEVERITY_RANK[x.severity] - SEVERITY_RANK[y.severity] ||
      x.app.localeCompare(y.app),
  )
}

// Stage entries are "app:name" or "database:name".
export function parseRef(ref: string): { kind: string; name: string } {
  const i = ref.indexOf(':')
  return i < 0
    ? { kind: 'app', name: ref }
    : { kind: ref.slice(0, i), name: ref.slice(i + 1) }
}

// ref: 9c8820544575
