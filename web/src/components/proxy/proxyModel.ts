// Pure helpers behind the proxy page: one row per hostname, the map targets
// and the matching used by "trace a request".
import type { NetworkProxyDomain } from '../../queries/networkProxy'
import type { ProxyDomain } from '../../queries/proxyIntegration'
import type { StandaloneDomain } from '../../queries/standaloneDomains'
import type { PreviewResult } from '../../queries/domainPolicyTypes'

export type RouteHealth = 'ok' | 'problem' | 'unknown'
export type RouteType = 'app' | 'standalone' | 'dashboard'

export interface RouteRow {
  domain: string
  type: RouteType
  app: string
  target: string
  external: boolean
  health: RouteHealth
  reason: string
  app_row: NetworkProxyDomain | null
}

function appHealth(
  net: NetworkProxyDomain,
  routed: ProxyDomain | undefined,
): RouteHealth {
  if (!net.reachable || net.tls_status === 'expired') return 'problem'
  if (routed && (routed.state === 'error' || !routed.reachable))
    return 'problem'
  return 'ok'
}

export function buildRoutes(
  network: NetworkProxyDomain[],
  routed: ProxyDomain[],
  standalone: StandaloneDomain[],
): RouteRow[] {
  const byName = new Map(routed.map((d) => [d.domain, d]))
  const rows = new Map<string, RouteRow>()
  for (const d of network) {
    rows.set(d.domain, {
      domain: d.domain,
      type: 'app',
      app: d.app,
      target: d.app,
      external: false,
      health: appHealth(d, byName.get(d.domain)),
      reason: d.reason ?? byName.get(d.domain)?.last_error ?? '',
      app_row: d,
    })
  }
  for (const d of standalone) {
    if (rows.has(d.domain)) continue
    const external = d.target_kind === 'url' || d.target_kind === 'address'
    rows.set(d.domain, {
      domain: d.domain,
      type: 'standalone',
      app: d.target_kind === 'app' ? d.target : '',
      target: d.target_url || d.target,
      external,
      health: 'unknown',
      reason: '',
      app_row: null,
    })
  }
  for (const d of routed) {
    if (rows.has(d.domain) || d.target !== 'dashboard') continue
    rows.set(d.domain, {
      domain: d.domain,
      type: 'dashboard',
      app: '',
      target: 'dashboard',
      external: false,
      health: d.reachable ? 'ok' : 'problem',
      reason: d.last_error,
      app_row: null,
    })
  }
  return [...rows.values()].sort((a, b) => a.domain.localeCompare(b.domain))
}

// Expiring counts too: it is the one problem that can still be fixed in time.
export function needsAttention(row: RouteRow): boolean {
  return row.health === 'problem' || row.app_row?.tls_status === 'expiring_soon'
}

export function certProblem(row: RouteRow): boolean {
  const tls = row.app_row?.tls_status
  return tls === 'expired' || tls === 'expiring_soon'
}

export interface MapTarget {
  id: string
  label: string
  external: boolean
  health: RouteHealth
  domains: number
}

export function targetId(row: RouteRow): string {
  if (row.type === 'dashboard') return 'dashboard'
  if (row.external) return `url:${row.target}`
  return row.app ? `app:${row.app}` : `to:${row.target}`
}

const rank: Record<RouteHealth, number> = { problem: 2, ok: 1, unknown: 0 }

// One node per destination; problems sort first so they are never hidden.
export function buildTargets(rows: RouteRow[]): MapTarget[] {
  const out = new Map<string, MapTarget>()
  for (const row of rows) {
    const id = targetId(row)
    const found = out.get(id)
    if (!found) {
      out.set(id, {
        id,
        label: row.external ? hostOf(row.target) : row.app || row.target,
        external: row.external,
        health: row.health,
        domains: 1,
      })
      continue
    }
    found.domains += 1
    if (rank[row.health] > rank[found.health]) found.health = row.health
  }
  return [...out.values()].sort((a, b) => rank[b.health] - rank[a.health])
}

export function hostOf(url: string): string {
  try {
    return new URL(url.includes('://') ? url : `http://${url}`).host || url
  } catch {
    return url
  }
}

export interface TraceRequest {
  host: string
  path: string
}

// Accepts "host", "host/path" or a full URL. Null means it is not a hostname.
export function parseTraceInput(input: string): TraceRequest | null {
  const text = input.trim()
  if (!text || /\s/.test(text)) return null
  try {
    const url = new URL(text.includes('://') ? text : `https://${text}`)
    if (!url.hostname.includes('.')) return null
    return { host: url.hostname.toLowerCase(), path: url.pathname }
  } catch {
    return null
  }
}

// Exact hostname first, then a single label wildcard.
export function matchRoute(rows: RouteRow[], host: string): RouteRow | null {
  const exact = rows.find((r) => r.domain.toLowerCase() === host)
  if (exact) return exact
  const wildcard = `*${host.slice(host.indexOf('.'))}`
  return rows.find((r) => r.domain.toLowerCase() === wildcard) ?? null
}

export interface TraceDestination {
  kind: 'target' | 'redirect' | 'stopped'
  id: string
  label: string
}

// Reads where the server's last step sends the request.
export function traceDestination(
  steps: PreviewResult['steps'],
  row: RouteRow,
): TraceDestination {
  const last = [...steps].reverse().find((s) => s.final)
  const outcome = last?.outcome ?? ''
  const redirect = /\d{3} redirect to (\S+)/.exec(outcome)
  if (redirect?.[1]) {
    return { kind: 'redirect', id: '', label: redirect[1] }
  }
  if (last && last.stage !== 'forwarders') {
    return { kind: 'stopped', id: '', label: outcome }
  }
  const app = /proxied to app (\S+)/.exec(outcome)
  if (app?.[1]) {
    return { kind: 'target', id: `app:${app[1]}`, label: app[1] }
  }
  const url = /proxied to (https?:\/\/\S+)/.exec(outcome)
  if (url?.[1]) {
    return { kind: 'target', id: `url:${url[1]}`, label: hostOf(url[1]) }
  }
  return { kind: 'target', id: targetId(row), label: row.app || row.target }
}

// ref: b2379643a8e8
