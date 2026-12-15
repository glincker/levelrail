import type {
  CheckId,
  CheckStatus,
  DomainCheck,
  DomainDetail,
} from '../types/domainDetail'

export type ItemState = CheckStatus | 'checking'
export type ItemKey =
  'dns' | 'https' | 'cert' | 'reachable' | 'tunnel' | 'drift' | 'proxy'

export interface HealthItem {
  key: ItemKey
  state: ItemState
  // Latency in ms for the reachable item, days left for the certificate.
  value?: number
  check?: DomainCheck
}

// Where each check sends the one-click fix. Renew is handled in place.
export type FixTarget =
  { kind: 'renew' } | { kind: 'hub'; tab: string } | { kind: 'app' }

export const FIX_TARGETS: Readonly<Record<CheckId, FixTarget>> = {
  cert_expired: { kind: 'renew' },
  cert_expiring: { kind: 'renew' },
  dns_drift: { kind: 'hub', tab: 'dns' },
  dns_not_proxied: { kind: 'hub', tab: 'dns' },
  tunnel_unhealthy: { kind: 'hub', tab: 'tunnels' },
  no_always_https: { kind: 'hub', tab: 'security' },
  dns_not_resolving: { kind: 'hub', tab: 'dns' },
  unreachable: { kind: 'app' },
}

const ITEM_CHECKS: Readonly<Record<ItemKey, readonly CheckId[]>> = {
  dns: ['dns_not_resolving'],
  https: ['no_always_https'],
  cert: ['cert_expired', 'cert_expiring'],
  reachable: ['unreachable'],
  tunnel: ['tunnel_unhealthy'],
  drift: ['dns_drift'],
  proxy: ['dns_not_proxied'],
}

const RANK: Record<ItemState, number> = { ok: 0, checking: 1, warn: 2, fail: 3 }

function failing(checks: DomainCheck[], key: ItemKey): DomainCheck | undefined {
  return checks.find(
    (c) => ITEM_CHECKS[key].includes(c.id) && c.status !== 'ok',
  )
}

function probeState(ok: boolean | undefined): ItemState {
  if (ok === undefined) return 'checking'
  return ok ? 'ok' : 'fail'
}

// A failing check wins over a probe so the dot and its fix button never disagree.
function resolve(
  key: ItemKey,
  base: ItemState,
  checks: DomainCheck[],
  value?: number,
): HealthItem {
  const check = failing(checks, key)
  return { key, state: check ? check.status : base, value, check }
}

export function healthItems(d: DomainDetail): HealthItem[] {
  const { health, checks } = d
  const items: HealthItem[] = [
    resolve('dns', probeState(health?.dns_resolves?.ok), checks),
    resolve('https', probeState(health?.https?.ok), checks),
  ]
  if (d.certificate) {
    items.push(resolve('cert', 'ok', checks, d.certificate.days_left))
  }
  items.push(
    resolve(
      'reachable',
      probeState(health?.reachable?.ok),
      checks,
      health?.reachable?.latency_ms,
    ),
  )
  if (d.tunnel) {
    items.push(resolve('tunnel', d.tunnel.healthy ? 'ok' : 'fail', checks))
  }
  for (const key of ['drift', 'proxy'] as const) {
    const c = failing(checks, key)
    if (c) items.push({ key, state: c.status, check: c })
  }
  return items
}

export function overallState(items: HealthItem[]): ItemState {
  return items.reduce<ItemState>(
    (worst, i) => (RANK[i.state] > RANK[worst] ? i.state : worst),
    'ok',
  )
}

// Cloudflare sections show only when the API sent a non-null object for them.
export function present<T>(value: T | null | undefined): value is T {
  return value !== null && value !== undefined
}

// ref: 790fa94c8d70
